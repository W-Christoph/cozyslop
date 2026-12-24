package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"cozycast/internal/anilist"
	"cozycast/internal/diag"
	"cozycast/internal/episode"
	"cozycast/internal/store"
)

// The watchlog: which episodes of which anime each account has watched
// (docs/architecture.md, "Watchlog"). Every endpoint needs an account that
// takes part in it and the watchlog setting on. One that left it is not
// there for the others either.

const maxEpisode = 9999

// watchlogUser returns the logged-in account if the watchlog is on and it
// takes part, or answers 401/403/404 and returns nil.
func (s *Server) watchlogUser(w http.ResponseWriter, r *http.Request) *store.User {
	u := s.requireUser(w, r)
	if u == nil {
		return nil
	}
	set, err := s.store.Settings(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return nil
	}
	if !set.Watchlog || s.watchlog == nil {
		writeError(w, http.StatusNotFound, "The watchlog is off.")
		return nil
	}
	if u.WatchlogOff {
		writeError(w, http.StatusForbidden, "You left the watchlog. Take part again in the settings.")
		return nil
	}
	return u
}

// watchlogTarget is the account of the path's username for an admin's
// change, or answers 404: one that left the watchlog is not on it.
func (s *Server) watchlogTarget(w http.ResponseWriter, r *http.Request) *store.User {
	u := s.userByPath(w, r)
	if u != nil && u.WatchlogOff {
		writeError(w, http.StatusNotFound, "Unknown user.")
		return nil
	}
	return u
}

// watchlogAdmin reports whether an admin who takes part is asking, or
// answers, with refusal if it is somebody else.
func (s *Server) watchlogAdmin(w http.ResponseWriter, r *http.Request, refusal string) bool {
	u := s.watchlogUser(w, r)
	if u != nil && !u.Admin {
		writeError(w, http.StatusForbidden, refusal)
	}
	return u != nil && u.Admin
}

// watchlogNames are the usernames of those shown on the watchlog, by id.
func watchlogNames(users []*store.User) map[int64]string {
	names := map[int64]string{}
	for _, u := range users {
		if !u.Disabled && !u.WatchlogOff {
			names[u.ID] = u.Username
		}
	}
	return names
}

// allowAniList limits how often an account makes the server ask AniList
// (searches and added shows together), or answers 429.
func (s *Server) allowAniList(w http.ResponseWriter, u *store.User) bool {
	if s.searchLimit.Allow(strconv.FormatInt(u.ID, 10)) {
		return true
	}
	writeError(w, http.StatusTooManyRequests, "Asking AniList too fast. Wait a moment.")
	return false
}

func (s *Server) getWatchlog(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	ctx := r.Context()
	anime, err := s.watchlog.ListAnime(ctx)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	progress, err := s.watchlog.ListProgress(ctx)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	follows, err := s.watchlog.ListFollows(ctx)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	with, err := s.watchlog.ListWith(ctx, u.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	aliases, err := s.watchlog.ListAliases(ctx)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// The watchlog knows accounts by id only. Those it has anything from
	// are listed, by username; disabled (and deleted) ones and those that
	// left the watchlog are left out.
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	names := watchlogNames(users)
	type person struct {
		Username  string `json:"username"`
		Nickname  string `json:"nickname"`
		NameColor string `json:"nameColor"`
		AvatarURL string `json:"avatarUrl"`
	}
	listed := map[int64]bool{}
	keptProgress := progress[:0]
	for _, p := range progress {
		if p.Username = names[p.UserID]; p.Username != "" {
			listed[p.UserID] = true
			keptProgress = append(keptProgress, p)
		}
	}
	sort.SliceStable(keptProgress, func(i, j int) bool {
		a, b := keptProgress[i], keptProgress[j]
		return a.AnimeID < b.AnimeID || a.AnimeID == b.AnimeID && a.Username < b.Username
	})
	keptFollows := follows[:0]
	for _, f := range follows {
		if f.Username = names[f.UserID]; f.Username != "" {
			listed[f.UserID] = true
			f.Locked = f.Locked && f.UserID == u.ID // the others' own business
			keptFollows = append(keptFollows, f)
		}
	}
	sort.SliceStable(keptFollows, func(i, j int) bool {
		a, b := keptFollows[i], keptFollows[j]
		return a.AnimeID < b.AnimeID || a.AnimeID == b.AnimeID && a.Username < b.Username
	})
	keptWith := with[:0]
	for _, o := range with {
		if o.Username = names[o.OtherID]; o.Username != "" {
			keptWith = append(keptWith, o)
		}
	}
	people := []person{}
	for _, u := range users {
		if listed[u.ID] && names[u.ID] != "" {
			people = append(people, person{u.Username, u.Nickname, u.NameColor, avatarURL(u)})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"anime": anime, "people": people, "progress": keptProgress, "follows": keptFollows, "with": keptWith, "aliases": aliases})
}

// searchAnime asks AniList for shows to add.
func (s *Server) searchAnime(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(q); n < 2 || n > 100 {
		writeError(w, http.StatusBadRequest, "Search for 2 to 100 characters.")
		return
	}
	if s.anilist == nil {
		writeError(w, http.StatusServiceUnavailable, "AniList is not available.")
		return
	}
	if !s.allowAniList(w, u) {
		return
	}
	ctx, cancel := context.WithTimeout(diag.WithCaller(r.Context(), "http_search", ""), 10*time.Second)
	defer cancel()
	found, err := s.anilist.Search(ctx, q)
	if err != nil {
		s.log.Warn("anilist search", "err", err)
		writeError(w, http.StatusBadGateway, "AniList did not answer. Try again.")
		return
	}
	out := make([]searchResult, len(found))
	for i, m := range found {
		out[i] = searchResult{m.Anime(), m.SeasonYear}
	}
	writeJSON(w, http.StatusOK, out)
}

// searchResult is a show AniList found, with the year it aired.
type searchResult struct {
	*store.Anime
	Year *int `json:"year"`
}

// readLink reads the address of an episode's page that was pasted, for
// adding its show (?url=): the show and episode it says, and the shows it
// may be. The one its name was linked to comes first; then AniList's, for
// the name, or else for a few of its words: an address leaves out the signs
// between a title's letters, and AniList may find nothing for the whole.
// Episode is 0 where the address does not say it.
func (s *Server) readLink(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	address := strings.TrimSpace(r.URL.Query().Get("url"))
	n, ok := episode.ParseLink(address)
	if len(address) > 1000 || episode.Site(address) == "" {
		writeError(w, http.StatusBadRequest, "Paste the address of an episode's page.")
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "The address does not say the show. Search for it by name, and set the address in its window.")
		return
	}
	if s.anilist == nil {
		writeError(w, http.StatusServiceUnavailable, "AniList is not available.")
		return
	}
	if !s.allowAniList(w, u) {
		return
	}
	out := []searchResult{}
	linked, err := s.watchlog.AnimeByAlias(r.Context(), n.Alias())
	if err == nil {
		out = append(out, searchResult{Anime: linked})
	} else if !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(diag.WithCaller(r.Context(), "http_link", ""), 10*time.Second)
	defer cancel()
	queries := []string{n.Query()}
	if words := strings.Fields(n.Title); len(words) >= 3 {
		queries = append(queries, strings.Join(words[:2], " "), strings.Join(words[len(words)-2:], " "))
	}
	for _, q := range queries {
		found, err := s.anilist.Search(ctx, q)
		if err != nil {
			s.log.Warn("anilist search", "err", err)
			writeError(w, http.StatusBadGateway, "AniList did not answer. Try again.")
			return
		}
		for _, m := range found {
			if linked == nil || m.ID != linked.ID {
				out = append(out, searchResult{m.Anime(), m.SeasonYear})
			}
		}
		if len(found) > 0 {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"title": n.Title, "episode": n.Episode, "results": out})
}

// addAnime puts an AniList show on the watchlog, or refreshes it.
func (s *Server) addAnime(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.anilist == nil {
		writeError(w, http.StatusServiceUnavailable, "AniList is not available.")
		return
	}
	if !s.allowAniList(w, u) {
		return
	}
	ctx, cancel := context.WithTimeout(diag.WithCaller(r.Context(), "http_add", ""), 10*time.Second)
	defer cancel()
	m, err := s.anilist.Get(ctx, req.ID)
	if errors.Is(err, anilist.ErrNotFound) {
		writeError(w, http.StatusNotFound, "AniList has no such anime.")
		return
	}
	if err != nil {
		s.log.Warn("anilist get", "err", err)
		writeError(w, http.StatusBadGateway, "AniList did not answer. Try again.")
		return
	}
	a := m.Anime()
	if err := s.watchlog.SaveAnime(r.Context(), a); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.hub.ShowSaved(a)
	writeJSON(w, http.StatusOK, a)
}

// setAnimeAddress says where a show is watched, for opening its episodes in
// a room: an episode's page with "{ep}" where its number goes ("{ep+1}"
// where the site counts one more), or the page
// of any episode where the address says which (".../show-episode-5",
// "?ep=5"); "" for nowhere. With episode, the page of that episode: also
// one whose address does not say it, which is then the only one known.
// Anyone on the watchlog, as rooms learn it from whoever watches there. The
// address's site goes on the list of anime sites.
func (s *Server) setAnimeAddress(w http.ResponseWriter, r *http.Request) {
	if s.watchlogUser(w, r) == nil {
		return
	}
	var req struct {
		URL     string `json:"url"`
		Episode int    `json:"episode"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	given := strings.TrimSpace(req.URL)
	address := given
	if !episode.IsTemplate(address) {
		address = episode.TemplateOf(address)
	} else if u, err := url.Parse(episode.Fill(address, 1)); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		address = ""
	}
	// A page of one episode, whose address need not say which.
	page := ""
	if req.Episode != 0 {
		if req.Episode < 1 || req.Episode > maxEpisode {
			writeError(w, http.StatusBadRequest, "The show has no such episode.")
			return
		}
		if u, err := url.Parse(given); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !episode.IsTemplate(given) {
			page = given
		}
	}
	if given != "" && (address == "" && page == "" || len(given) > 1000) {
		writeError(w, http.StatusBadRequest, "Give the address of an episode's page, with {ep} where its number goes.")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var err error
	if address != "" || page == "" {
		err = s.watchlog.SetWatchURL(r.Context(), id, address)
	}
	if err == nil && page != "" {
		err = s.watchlog.SetPage(r.Context(), id, page, req.Episode)
	}
	if site := episode.Site(given); err == nil && site != "" {
		err = s.watchlog.SetSite(r.Context(), site, true)
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on the watchlog.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	a, err := s.watchlog.Anime(r.Context(), id)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// deleteAnime takes a show off the watchlog, and off everyone's lists with
// their progress. Admins only; everyone else takes it off their own list.
func (s *Server) deleteAnime(w http.ResponseWriter, r *http.Request) {
	if !s.watchlogAdmin(w, r, "Only admins can remove a show for everyone.") {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := s.watchlog.DeleteAnime(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on the watchlog.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getSites lists the sites said to be anime sites, or not: pages of a room's
// Firefox are matched to shows only on those that are, and the room asks
// about those not listed. Admins only, who change the list.
func (s *Server) getSites(w http.ResponseWriter, r *http.Request) {
	if !s.watchlogAdmin(w, r, "Only admins can change the anime sites.") {
		return
	}
	sites, err := s.watchlog.ListSites(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sites)
}

// addSite makes a site an anime site, also one said not to be: a host, or
// an address on it. Admins only; rooms add what someone says of a site.
func (s *Server) addSite(w http.ResponseWriter, r *http.Request) {
	if !s.watchlogAdmin(w, r, "Only admins can change the anime sites.") {
		return
	}
	var req struct {
		Host string `json:"host"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	site := episode.Site(req.Host)
	if site == "" || len(site) > 253 {
		writeError(w, http.StatusBadRequest, "Give a site, such as site.example, or the address of a page on it.")
		return
	}
	if err := s.watchlog.SetSite(r.Context(), site, true); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.getSites(w, r)
}

// deleteSite forgets what was said of a site: a room asks again whether it
// is an anime site, and meanwhile matches its pages to no show. Admins only.
func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request) {
	if !s.watchlogAdmin(w, r, "Only admins can change the anime sites.") {
		return
	}
	err := s.watchlog.DeleteSite(r.Context(), r.PathValue("host"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That site is not on the list.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteAlias forgets which show a name means, for one linked by mistake:
// what plays under that name is matched anew. Admins only.
func (s *Server) deleteAlias(w http.ResponseWriter, r *http.Request) {
	if !s.watchlogAdmin(w, r, "Only admins can unlink a name.") {
		return
	}
	err := s.watchlog.DeleteAlias(r.Context(), r.PathValue("alias"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That name is not linked to a show.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setProgress marks episodes of a show as watched, or as not: your own, or
// anyone's as an admin. The episodes from "from" to "to"; "to" may be left
// out for one episode.
func (s *Server) setProgress(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	var req struct {
		From    int  `json:"from"`
		To      int  `json:"to"`
		Watched bool `json:"watched"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.To == 0 {
		req.To = req.From
	}
	target := u
	if name := strings.ToLower(r.PathValue("username")); name != u.Username {
		if !u.Admin {
			writeError(w, http.StatusForbidden, "You can only change your own progress.")
			return
		}
		if target = s.watchlogTarget(w, r); target == nil {
			return
		}
	}
	id, _ := strconv.ParseInt(r.PathValue("anime"), 10, 64)
	a, err := s.watchlog.Anime(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on the watchlog.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// Unticking may reach past the show's end: its length can have changed.
	last := maxEpisode
	if req.Watched && a.Episodes != nil {
		last = *a.Episodes
	}
	if req.From < 1 || req.To < req.From || req.To > last {
		writeError(w, http.StatusBadRequest, "The show has no such episode.")
		return
	}
	err = s.watchlog.SetWatched(r.Context(), target.ID, a.ID, req.From, req.To, req.Watched, "manual")
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on the watchlog.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	watched, err := s.watchlog.Watched(r.Context(), target.ID, a.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, store.Progress{Username: target.Username, AnimeID: a.ID, Watched: watched})
}

// setFollow says how a show is on someone's list: your own, or anyone's as
// an admin. The others wait for who is following; not for who watches along
// casually or has dropped it. What they watched stays.
func (s *Server) setFollow(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	switch req.Mode {
	case store.FollowPlanned, store.FollowFollowing, store.FollowCasual, store.FollowDropped:
	default:
		writeError(w, http.StatusBadRequest, "The mode is planned, following, casual or dropped.")
		return
	}
	target := u
	if name := strings.ToLower(r.PathValue("username")); name != u.Username {
		if !u.Admin {
			writeError(w, http.StatusForbidden, "You can only change your own progress.")
			return
		}
		if target = s.watchlogTarget(w, r); target == nil {
			return
		}
	}
	id, _ := strconv.ParseInt(r.PathValue("anime"), 10, 64)
	err := s.watchlog.SetFollow(r.Context(), target.ID, id, req.Mode)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on the watchlog.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeFromList takes a show off your own list, with what you watched of it.
func (s *Server) removeFromList(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("anime"), 10, 64)
	if err := s.watchlog.RemoveFromList(r.Context(), u.ID, id); err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setWith says whether you watch a show with someone, and so wait for them.
// It changes nothing for them.
func (s *Server) setWith(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	var req struct {
		With bool `json:"with"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	other := s.watchlogTarget(w, r)
	if other == nil {
		return
	}
	if other.ID == u.ID {
		writeError(w, http.StatusBadRequest, "That is you.")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("anime"), 10, 64)
	err := s.watchlog.SetWith(r.Context(), u.ID, id, other.ID, req.With)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on the watchlog.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const historyPage = 100 // entries, or a few more (see store.Watchlog.History)

// getHistory is what you watched, latest first; with ?before=<unix s>, what
// you watched before that.
func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	before, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	if err != nil {
		before = 1 << 60
	}
	entries, err := s.watchlog.History(r.Context(), u.ID, before, historyPage)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	names := watchlogNames(users)
	for i := range entries {
		entries[i].With = []string{}
		for _, id := range entries[i].WithIDs {
			if names[id] != "" {
				entries[i].With = append(entries[i].With, names[id])
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "more": len(entries) >= historyPage})
}

// setWithLocked fixes who you watch a show with: nobody is added or taken
// out by itself. With nobody picked, you watch it alone.
func (s *Server) setWithLocked(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	var req struct {
		Locked bool `json:"locked"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("anime"), 10, 64)
	err := s.watchlog.SetWithLocked(r.Context(), u.ID, id, req.Locked)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That show is not on your list.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
