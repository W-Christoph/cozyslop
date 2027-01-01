package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cozycast/internal/auth"
	"cozycast/internal/httpapi"
	"cozycast/internal/hub"
	"cozycast/internal/vpn"
)

const (
	vpnKey    = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	vpnConfig = "[Interface]\nPrivateKey = " + vpnKey + "\nAddress = 10.2.0.2/32\n" +
		"[Peer]\nPublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=\nAllowedIPs = 0.0.0.0/0\nEndpoint = 127.0.0.1:9\n"
)

func newVPNTest(t *testing.T) (*apiTest, *vpn.Manager) {
	a := newAPITest(t)
	m, err := vpn.NewManager(context.Background(), a.st)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	a.srv.Close()
	a.h = hub.New(a.st, t.TempDir(), []hub.RoomConfig{{Name: "default", Neko: a.h.Room("default").Neko(), Proxied: true}})
	a.h.VPNs = m
	a.srv = httptest.NewServer(httpapi.New(httpapi.Deps{Store: a.st, Auth: auth.New(a.st, false), Hub: a.h, VPNs: m}).Handler())
	t.Cleanup(a.srv.Close)
	return a, m
}

func TestAdminVPNs(t *testing.T) {
	a, m := newVPNTest(t)
	a.user("admin", true)
	a.user("user", false)
	admin, user := a.login("admin"), a.login("user")
	const path = "/api/admin/vpns"

	// Managing them is for admins only.
	for _, call := range []struct{ method, path string }{
		{"GET", path}, {"POST", path}, {"POST", path + "/zip"}, {"PATCH", path + "/1"}, {"DELETE", path + "/1"}, {"POST", path + "/test"}, {"POST", path + "/ping"}, {"GET", path + "/1/servers"},
	} {
		a.call(user, call.method, call.path, map[string]any{}, 403, nil)
		a.call(a.client(), call.method, call.path, map[string]any{}, 401, nil)
	}

	var made vpn.Info
	body := a.call(admin, "POST", path, map[string]any{"name": " Sweden ", "config": vpnConfig}, 201, &made)
	if made.Name != "Sweden" || made.Server != "127.0.0.1:9" || strings.Contains(string(body), vpnKey) {
		t.Fatalf("added: %s", body)
	}
	a.error(admin, "POST", path, map[string]any{"name": "Again", "config": vpnConfig}, 400, "This config is saved already, as Sweden.")
	a.error(admin, "POST", path, map[string]any{"name": "x", "config": "hello"}, 400, "This is not a WireGuard config.")
	a.error(admin, "PATCH", path+"/99", map[string]any{"name": "x"}, 404, "That VPN was removed.")
	a.error(admin, "POST", path+"/test", map[string]any{"server": "99"}, 404, "That VPN was removed.")
	a.call(admin, "PATCH", path+"/1", map[string]any{"name": "Stockholm"}, 200, &made)
	if made.Name != "Stockholm" {
		t.Fatalf("renamed: %+v", made)
	}

	if err := m.Use(context.Background(), "default", "1"); err != nil {
		t.Fatal(err)
	}
	a.error(admin, "DELETE", path+"/1", nil, 409, "In use by default. Switch the room to another VPN, or to none, first.")
	// The key never comes out again.
	if body = a.call(admin, "GET", path, nil, 200, nil); strings.Contains(string(body), vpnKey) || !strings.Contains(string(body), `"room":"default"`) {
		t.Fatalf("list: %s", body)
	}
	if err := m.Use(context.Background(), "default", ""); err != nil {
		t.Fatal(err)
	}
	a.call(admin, "DELETE", path+"/1", nil, 204, nil)
	a.error(admin, "DELETE", path+"/1", nil, 404, "That VPN was removed.")
}

func TestAdminReadVPNZip(t *testing.T) {
	a, _ := newVPNTest(t)
	a.user("admin", true)
	admin := a.login("admin")
	send := func(files map[string]string) (int, string) {
		t.Helper()
		var data bytes.Buffer
		z := zip.NewWriter(&data)
		for name, text := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			io.WriteString(w, text)
		}
		z.Close()
		res, err := admin.Post(a.srv.URL+"/api/admin/vpns/zip", "application/zip", &data)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	status, body := send(map[string]string{"mullvad/se-sto-wg-001.conf": "a", "readme.txt": "b", "__MACOSX/._se-sto-wg-001.conf": "c"})
	if status != http.StatusOK || strings.TrimSpace(body) != `[{"name":"se-sto-wg-001","config":"a"}]` {
		t.Errorf("%d %s", status, body)
	}
	// Mullvad's all have one key, and so one of them stands for all.
	config := strings.Replace(vpnConfig, "10.2.0.2/32", "10.66.0.2/32\nDNS = 10.64.0.1", 1)
	status, body = send(map[string]string{"a.conf": config, "b.conf": strings.Replace(config, "127.0.0.1", "127.0.0.2", 1)})
	if status != 200 || strings.Count(body, `"name"`) != 1 {
		t.Errorf("Mullvad's: %d %s", status, body)
	}
	if status, body = send(map[string]string{"readme.txt": "b"}); status != 400 || !strings.Contains(body, "no .conf files") {
		t.Errorf("without configs: %d %s", status, body)
	}
	if status, body = send(map[string]string{"bomb.conf": strings.Repeat("0", 1<<20)}); status != 400 || !strings.Contains(body, "bomb.conf") {
		t.Errorf("a huge config: %d %s", status, body)
	}
}
