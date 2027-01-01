package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"cozycast/internal/anilist"
	"cozycast/internal/auth"
	"cozycast/internal/config"
	"cozycast/internal/diag"
	"cozycast/internal/docker"
	"cozycast/internal/egress"
	"cozycast/internal/fwd"
	"cozycast/internal/httpapi"
	"cozycast/internal/hub"
	"cozycast/internal/legacy"
	"cozycast/internal/neko"
	mediarelay "cozycast/internal/relay"
	"cozycast/internal/store"
	"cozycast/internal/transfer"
	"cozycast/internal/tunnel"
	"cozycast/internal/vpn"
	"cozycast/webui"

	"golang.org/x/crypto/acme/autocert"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if len(os.Args) > 1 {
			fmt.Fprintln(os.Stderr, err)
		} else {
			slog.Error("fatal", "err", err)
		}
		os.Exit(1)
	}
}

// stdin is where "cozycast import" reads the archive; a variable for tests.
var stdin io.Reader = os.Stdin

const usage = "Usage: cozycast [reset-admin | export | import]"

func run(args []string, out io.Writer) (err error) {
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "", "reset-admin", "export", "import":
	default:
		return fmt.Errorf("unknown subcommand %q\n%s", command, usage)
	}
	if len(args) > 1 {
		return errors.New(usage)
	}
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	var adminHash string
	if command == "reset-admin" {
		if err := auth.ValidatePassword(cfg.InitAdminPass); err != nil {
			return fmt.Errorf("COZYCAST_INIT_ADMIN_PASSWORD: %w", err)
		}
		adminHash, err = auth.HashPassword(cfg.InitAdminPass)
		if err != nil {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return err
	}
	var diagnostics *diag.Store
	stderr := slog.NewTextHandler(os.Stderr, nil)
	if command == "" && cfg.Diagnostics {
		// First: every logger made from here on scrubs what it logs.
		diagnostics, err = diag.Open(ctx, filepath.Join(cfg.DataDir, transfer.DiagnosticsDatabase))
		if err != nil {
			slog.Warn("diagnostics unavailable", "err", err)
		}
	}
	if command == "" {
		slog.SetDefault(slog.New(diag.NewHandler(stderr, diagnostics)))
		diagnostics.Boot(ctx)
		defer func() {
			if err != nil {
				// Only kept here: main says it on stderr, when diagnostics
				// are closed already.
				slog.New(diag.NewHandler(slog.DiscardHandler, diagnostics)).Error("fatal", "err", err)
			}
			diagnostics.Shutdown()
			diagnostics.Close()
		}()
	}
	if command == "import" {
		// Before the database is opened: it is about to be replaced.
		exported, err := transfer.Import(ctx, cfg.DataDir, stdin)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Imported the server's data as exported on %s.\n", exported.Format("2006-01-02 15:04 MST"))
		return err
	}
	db, err := store.Open(ctx, filepath.Join(cfg.DataDir, transfer.Database))
	if err != nil {
		return err
	}
	defer db.Close()
	if command == "export" {
		// The archive is all that goes to out.
		watchlog, err := store.OpenWatchlog(ctx, filepath.Join(cfg.DataDir, transfer.WatchlogDatabase))
		if err != nil {
			return fmt.Errorf("the watchlog's database: %w", err)
		}
		defer watchlog.Close()
		return transfer.Export(ctx, db, watchlog, cfg.DataDir, out)
	}
	if command == "reset-admin" {
		created, err := db.ResetAdmin(ctx, adminHash)
		if err != nil {
			return err
		}
		action := "Reset admin password"
		if created {
			action = "Created admin account"
		}
		_, err = fmt.Fprintln(out, action+"; enabled admin rights and cleared sessions.")
		return err
	}
	mediaDir := filepath.Join(cfg.DataDir, "media")
	for _, dir := range []string{"chat", "avatars"} {
		if err := os.MkdirAll(filepath.Join(mediaDir, dir), 0o750); err != nil {
			return err
		}
	}
	if cfg.ImportPath != "" {
		if _, err := os.Stat(cfg.ImportPath); err == nil {
			summary, err := legacy.Import(ctx, db, cfg.ImportPath, filepath.Join(mediaDir, "avatars"))
			switch {
			case errors.Is(err, legacy.ErrNotEmpty):
				slog.Info("legacy import skipped because the database is not empty")
			case err != nil:
				return err
			default:
				slog.Info("legacy import complete", "users", summary.Users, "rooms", summary.Rooms,
					"permissions", summary.Permissions, "invites", summary.Invites,
					"logins", summary.Logins, "avatars", summary.Avatars, "skipped", summary.Skipped)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := ensureAdmin(ctx, db, cfg.InitAdminPass); err != nil {
		return err
	}
	go sweepExpired(ctx, db)

	var dc *docker.Client
	var project string
	if cfg.Docker {
		dc = docker.New(cfg.DockerSocket)
		project, err = dc.OwnProject(ctx)
		if err != nil {
			project = cfg.DockerProject
			if project == "" {
				slog.Warn("Docker compose project unavailable; matching containers by service name only", "err", err)
			}
		}
		slog.Info("room container control enabled", "socket", cfg.DockerSocket, "project", project)
	} else {
		slog.Info("room container control disabled")
	}

	tun, err := openTunnel(ctx, db, cfg)
	if err != nil {
		return err
	}
	var media *fwd.Ports
	var mediaRelay *mediarelay.Relay
	if tun != nil {
		defer tun.Close()
		go rememberEndpoints(ctx, db, tun)
		if cfg.RelayPort != 0 {
			mediaRelay, err = mediarelay.New(mediarelay.Config{Port: cfg.RelayPort, PublicIP: cfg.PublicIP})
			if err != nil {
				return fmt.Errorf("media relay: %w", err)
			}
			defer mediaRelay.Close()
			slog.Info("media relay listening", "port", cfg.RelayPort)
		}
		if media, err = openMedia(ctx, db, cfg, tun); err != nil {
			return err
		}
	}
	roomMedia := openRoomMedia("", cfg.RoomMedia)
	defer func() {
		for _, target := range cfg.RoomMedia {
			roomMedia.Close(target)
		}
	}()
	buildRoom := roomBuilder(cfg, tun)
	rooms, err := loadRooms(ctx, db, cfg, buildRoom)
	if err != nil {
		return err
	}
	for i := range rooms {
		room := &rooms[i]
		if dc != nil && room.Source == "configured" {
			service := room.Neko.BaseURL().Hostname()
			room.Restart = func(ctx context.Context) error {
				container, err := dc.ServiceContainer(ctx, project, service)
				if err != nil {
					return err
				}
				return dc.Restart(ctx, container.ID, 10*time.Second)
			}
			room.Start = func(ctx context.Context) error {
				container, err := dc.ServiceContainer(ctx, project, service)
				if err != nil {
					return err
				}
				return dc.Start(ctx, container.ID)
			}
			room.Stop = func(ctx context.Context) error {
				container, err := dc.ServiceContainer(ctx, project, service)
				if err != nil {
					return err
				}
				return dc.Stop(ctx, container.ID, 10*time.Second)
			}
			room.Running = func(ctx context.Context) (bool, error) {
				container, err := dc.ServiceContainer(ctx, project, service)
				return container.Running, err
			}
		}
	}
	h := hub.New(db, filepath.Join(mediaDir, "chat"), rooms)
	h.HibernateAfter = cfg.HibernateAfter
	h.RoomRestart = cfg.RoomRestart
	h.AniList = anilist.New()
	h.AniList.HTTP.Transport = diag.Transport{Store: diagnostics, Target: "anilist"}
	h.Diagnostics = diagnostics
	watchlog, err := store.OpenWatchlog(ctx, filepath.Join(cfg.DataDir, transfer.WatchlogDatabase))
	if err != nil {
		return fmt.Errorf("the watchlog's database: %w", err)
	}
	defer watchlog.Close()
	h.Watchlog = watchlog
	settings, err := db.Settings(ctx)
	if err != nil {
		return err
	}
	h.SetWatchlog(settings.Watchlog)
	vpns, err := vpn.NewManager(ctx, db)
	if err != nil {
		return fmt.Errorf("load VPNs: %w", err)
	}
	h.VPNs = vpns
	if err := h.Start(ctx); err != nil {
		return err
	}
	go vpns.Run(ctx)

	var web fs.FS = webui.FS()
	if cfg.WebDir != "" {
		web = os.DirFS(cfg.WebDir)
	}

	api := httpapi.New(httpapi.Deps{
		BuildRoom:   buildRoom,
		Store:       db,
		Tunnel:      tun,
		Media:       media,
		Relay:       mediaRelay,
		PublicIP:    cfg.PublicIP,
		MediaPorts:  cfg.MediaPorts,
		Auth:        auth.New(db, cfg.TrustProxy),
		Hub:         h,
		Web:         web,
		MediaDir:    mediaDir,
		MaxUploadMB: cfg.MaxUploadMB,
		SourceURL:   cfg.SourceURL,
		AniList:     h.AniList,
		Watchlog:    watchlog,
		Diagnostics: diagnostics,
		VPNs:        vpns,
	})
	handler := api.Handler()

	watchdog := &diag.Watchdog{
		Store:    diagnostics,
		Log:      slog.New(diag.NewHandler(stderr, nil)),
		Locks:    h.Locks,
		Requests: api.Requests,
		Gauges:   api.Gauges,
		Probes: []*diag.Probe{
			{Name: "db_main", Try: db.ProbeWrite},
			{Name: "db_watchlog", Try: watchlog.ProbeWrite},
		},
	}
	go watchdog.Run(ctx)
	dumpOnSignal(ctx, watchdog)

	// The rooms' proxies apart: see shutdown.
	var servers, proxies []*http.Server
	errc := make(chan error, 5)
	serve := func(srv *http.Server, tls bool) {
		go func() {
			slog.Info("listening", "addr", srv.Addr, "tls", tls, "rooms", len(rooms))
			if tls {
				errc <- srv.ListenAndServeTLS("", "")
			} else {
				errc <- srv.ListenAndServe()
			}
		}()
	}

	egressProxy := egress.New()
	egressProxy.Log = slog.Default()
	egressProxy.Own = cfg.PublicIP.Unmap()
	egressProxy.Exit = newExits(h, vpns).of
	if cfg.RoomProxy != "" {
		srv := newServer(cfg.RoomProxy, egressProxy)
		proxies = append(proxies, srv)
		serve(srv, false)
	}
	if tun != nil {
		// Inside the tunnel only: paired computers fetch their room's
		// settings, and their rooms reach the internet through the proxy.
		for port, h := range map[int]http.Handler{80: api.NodeHandler(), egress.Port: egressProxy} {
			l, err := tun.Listen(port)
			if err != nil {
				return err
			}
			srv := newServer("", h)
			if port == egress.Port {
				proxies = append(proxies, srv)
			} else {
				servers = append(servers, srv)
			}
			go func() {
				if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
					errc <- err
				}
			}()
		}
	}
	if len(cfg.Domains) == 0 {
		srv := newServer(cfg.Listen, handler)
		servers = append(servers, srv)
		serve(srv, false)
	} else {
		// Automatic HTTPS: certificates from Let's Encrypt, cached in the
		// data dir. Plain HTTP only answers ACME challenges and redirects.
		m := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(cfg.Domains...),
			Cache:      autocert.DirCache(filepath.Join(cfg.DataDir, "certs")),
			Email:      cfg.ACMEEmail,
		}
		tlsSrv := newServer(cfg.TLSListen, hsts(handler))
		tlsSrv.TLSConfig = m.TLSConfig()
		httpSrv := newServer(cfg.Listen, m.HTTPHandler(nil))
		servers = append(servers, tlsSrv, httpSrv)
		serve(tlsSrv, true)
		serve(httpSrv, false)
	}

	var serveErr error
	select {
	case serveErr = <-errc:
		stop()
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return errors.Join(serveErr, shutdown(shutdownCtx, servers, proxies, api))
}

// shutdown lets the servers finish what they are answering, all at once, and
// then everyone leave their room. The rooms' proxies end at once: a download
// in a room does not finish in time anyway, and would use up the others'.
func shutdown(ctx context.Context, servers, proxies []*http.Server, api *httpapi.Server) error {
	for _, srv := range proxies {
		srv.Close()
	}
	errs := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, srv := range servers {
		wg.Go(func() {
			if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs[i] = errors.Join(err, srv.Close())
			}
		})
	}
	wg.Wait()
	return errors.Join(errors.Join(errs...), api.Shutdown(ctx))
}

func newServer(addr string, h http.Handler) *http.Server {
	// Request bodies get their deadline per route (httpapi); WebSockets and
	// uploads must not be cut off by a server-wide one.
	return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		ErrorLog: diag.ServerErrorLog(slog.Default()), ConnState: diag.ConnState}
}

// hsts tells browsers to use HTTPS for this site from now on.
func hsts(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}

// ensureAdmin creates the "admin" account on first start (CozyCast did the
// same). An existing account is left alone, including its password.
func ensureAdmin(ctx context.Context, db *store.Store, password string) error {
	if password == "" {
		return nil
	}
	_, err := db.UserByUsername(ctx, "admin")
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	slog.Info("creating admin account")
	return db.CreateUser(ctx, &store.User{Username: "admin", PasswordHash: hash, Nickname: "admin", Admin: true, Verified: true})
}

func sweepExpired(ctx context.Context, db *store.Store) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		deleteExpired(ctx, db)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func deleteExpired(ctx context.Context, db *store.Store) {
	if err := db.DeleteExpiredSessions(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("delete expired sessions", "err", err)
	}
	if err := db.DeleteExpiredAnonBans(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("delete expired anonymous bans", "err", err)
	}
}

// loadRooms gives configured rooms precedence without deleting registrations.
func loadRooms(ctx context.Context, db *store.Store, cfg config.Config, build httpapi.RoomBuilder) ([]hub.RoomConfig, error) {
	rooms := []hub.RoomConfig{}
	configured := make(map[string]bool)
	for _, rc := range cfg.Rooms {
		room, err := build(rc.Name, rc.NekoURL, cfg.NekoToken(rc.Name))
		if err != nil {
			return nil, err
		}
		room.Source = "configured"
		rooms = append(rooms, room)
		configured[rc.Name] = true
	}
	registered, err := db.RegisteredRooms(ctx)
	if err != nil {
		return nil, err
	}
	for _, rc := range registered {
		if configured[rc.Name] {
			slog.Warn("configured room overrides registered room", "room", rc.Name)
			continue
		}
		room, err := build(rc.Name, rc.NekoURL, rc.NekoToken)
		if err != nil {
			return nil, err
		}
		room.Source = "registered"
		if rc.Paired() {
			room.Source = "paired"
		}
		rooms = append(rooms, room)
	}
	return rooms, nil
}

// roomBuilder builds rooms whose neko is reached through the tunnel when its
// address is inside it, and directly otherwise. A room behind the tunnel
// runs on someone else's computer, which sets its desktop size itself: the
// server's default is not applied there.
func roomBuilder(cfg config.Config, tun *tunnel.Tunnel) httpapi.RoomBuilder {
	return func(name, nekoURL, token string) (hub.RoomConfig, error) {
		var dial neko.DialFunc
		screen := cfg.DefaultScreen
		if tun.Owns(nekoURL) {
			dial = tun.DialContext
			screen = ""
		}
		rc, err := hub.BuildRoomConfig(name, nekoURL, token, screen, dial)
		if err == nil {
			rc.Proxied = proxied(cfg, tun, nekoURL, rc.Neko.BaseURL().Hostname())
		}
		return rc, err
	}
}

// openTunnel starts the server's end of the tunnels to paired rooms, with
// every paired room as a peer. nil when COZYCAST_TUNNEL_PORT is not set.
func openTunnel(ctx context.Context, db *store.Store, cfg config.Config) (*tunnel.Tunnel, error) {
	registered, err := db.RegisteredRooms(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.TunnelPort == 0 {
		for _, rc := range registered {
			if rc.Paired() {
				slog.Warn("paired room unreachable: set COZYCAST_TUNNEL_PORT", "room", rc.Name)
			}
		}
		return nil, nil
	}
	key, err := tunnel.LoadKey(filepath.Join(cfg.DataDir, "wireguard.key"))
	if err != nil {
		return nil, fmt.Errorf("tunnel key: %w", err)
	}
	tun, err := tunnel.Open(tunnel.Config{PrivateKey: key, Port: cfg.TunnelPort,
		Address: cfg.TunnelNet.Addr().Next(), Network: cfg.TunnelNet})
	if err != nil {
		return nil, err
	}
	for _, rc := range registered {
		if !rc.Paired() {
			continue
		}
		if err := tun.SetPeer(nodePeer(rc)); err != nil {
			// Its room stays offline; the others still work.
			slog.Error("paired room unusable", "room", rc.Name, "err", err)
		}
	}
	slog.Info("tunnel listening", "port", tun.Port(), "address", tun.Address(), "network", tun.Network())
	return tun, nil
}

// openRoomMedia forwards the media ports of the server's own rooms, whose
// network lets nothing in from outside, under their targets' names. A port
// that cannot be opened costs that room its picture, not the server.
func openRoomMedia(host string, targets []string) *fwd.Ports {
	media := &fwd.Ports{Host: host, Dial: (&net.Dialer{}).DialContext}
	for _, target := range targets {
		_, port, _ := net.SplitHostPort(target) // checked by config
		n, _ := strconv.Atoi(port)
		if err := media.Open(target, n, target); err != nil {
			slog.Error("forward media port", "target", target, "err", err)
		}
	}
	return media
}

// openMedia forwards every paired room's media port into the tunnel,
// giving rooms paired before media ports existed one. With the relay on,
// the ports are for the relay only.
func openMedia(ctx context.Context, db *store.Store, cfg config.Config, tun *tunnel.Tunnel) (*fwd.Ports, error) {
	if !cfg.PublicIP.IsValid() {
		slog.Warn("COZYCAST_PUBLIC_IP is not set: viewers get no picture from paired rooms")
	}
	media := &fwd.Ports{Dial: tun.DialContext}
	if cfg.RelayPort != 0 {
		media.Host = httpapi.RelayMediaHost
	}
	registered, err := db.RegisteredRooms(ctx)
	if err != nil {
		return nil, err
	}
	var used []int
	for _, rc := range registered {
		used = append(used, rc.MediaPort)
	}
	for _, rc := range registered {
		if !rc.Paired() {
			continue
		}
		if rc.MediaPort == 0 {
			port, ok := fwd.FreePort(cfg.MediaPorts[0], cfg.MediaPorts[1], used)
			if !ok {
				slog.Error("no media port free for paired room; see COZYCAST_MEDIA_PORTS", "room", rc.Name)
				continue
			}
			if err := db.SetMediaPort(ctx, rc.Name, port); err != nil {
				return nil, err
			}
			rc.MediaPort, used = port, append(used, port)
		}
		target := net.JoinHostPort(rc.TunnelAddress, strconv.Itoa(rc.MediaPort))
		if err := media.Open(rc.Name, rc.MediaPort, target); err != nil {
			slog.Error("forward media port", "room", rc.Name, "port", rc.MediaPort, "err", err)
		}
	}
	return media, nil
}

// nodePeer is a paired room's node as a tunnel peer. A node that was seen
// before is reachable at once, without waiting for it to reconnect.
func nodePeer(rc store.RegisteredRoom) tunnel.Peer {
	key, _ := tunnel.ParseKey(rc.NodeKey)
	addr, _ := netip.ParseAddr(rc.TunnelAddress)
	endpoint, _ := netip.ParseAddrPort(rc.NodeEndpoint)
	return tunnel.Peer{Key: key, Address: addr, Endpoint: endpoint}
}

// rememberEndpoints stores where each node was last seen, for nodePeer after
// a restart.
func rememberEndpoints(ctx context.Context, db *store.Store, tun *tunnel.Tunnel) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		saveEndpoints(ctx, db, tun)
	}
}

func saveEndpoints(ctx context.Context, db *store.Store, tun *tunnel.Tunnel) {
	registered, err := db.RegisteredRooms(ctx)
	if err != nil {
		return
	}
	for _, rc := range registered {
		key, err := tunnel.ParseKey(rc.NodeKey)
		if !rc.Paired() || err != nil {
			continue
		}
		if ep := tun.Endpoint(key); ep.IsValid() && ep.String() != rc.NodeEndpoint {
			if err := db.SetNodeEndpoint(ctx, rc.Name, ep.String()); err != nil && ctx.Err() == nil {
				slog.Warn("remember node endpoint", "room", rc.Name, "err", err)
			}
		}
	}
}
