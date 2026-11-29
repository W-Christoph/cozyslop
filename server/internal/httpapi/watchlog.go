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
	names := map[int64]string{}
	for _, u := range users {
		if !u.Disabled && !u.WatchlogOff {
			names[u.ID] = u.Username
		}
	}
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
	type result struct {
		*store.Anime
		Year *int `json:"year"`
	}
	out := make([]result, len(found))
	for i, m := range found {
		out[i] = result{m.Anime(), m.SeasonYear}
	}
	writeJSON(w, http.StatusOK, out)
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
	writeJSON(w, http.StatusOK, a)
}

// setAnimeAddress says where a show is watched, for opening its episodes in
// a room: an episode's page with "{ep}" where its number goes ("{ep+1}"
// where the site counts one more), or the page
// of any episode where the address says which (".../show-episode-5",
// "?ep=5"); "" for nowhere. Anyone on the watchlog, as rooms learn it
// from whoever watches there.
func (s *Server) setAnimeAddress(w http.ResponseWriter, r *http.Request) {
	if s.watchlogUser(w, r) == nil {
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	address := strings.TrimSpace(req.URL)
	if !episode.IsTemplate(address) {
		address = episode.TemplateOf(address)
	} else if u, err := url.Parse(episode.Fill(address, 1)); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		address = ""
	}
	if strings.TrimSpace(req.URL) != "" && (address == "" || len(address) > 1000) {
		writeError(w, http.StatusBadRequest, "Give the address of an episode's page, with {ep} where its number goes.")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := s.watchlog.SetWatchURL(r.Context(), id, address)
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
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if !u.Admin {
		writeError(w, http.StatusForbidden, "Only admins can remove a show for everyone.")
		return
	}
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

// deleteAlias forgets which show a name means, for one linked by mistake:
// what plays under that name is matched anew. Admins only.
func (s *Server) deleteAlias(w http.ResponseWriter, r *http.Request) {
	u := s.watchlogUser(w, r)
	if u == nil {
		return
	}
	if !u.Admin {
		writeError(w, http.StatusForbidden, "Only admins can unlink a name.")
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
// casually, has paused or has dropped it. What they watched stays.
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
	case store.FollowPlanned, store.FollowFollowing, store.FollowCasual, store.FollowHold, store.FollowDropped:
	default:
		writeError(w, http.StatusBadRequest, "The mode is planned, following, casual, hold or dropped.")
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

const historyPage = 100 // entries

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
	names := map[int64]string{}
	for _, u := range users {
		if !u.Disabled && !u.WatchlogOff {
			names[u.ID] = u.Username
		}
	}
	for i := range entries {
		entries[i].With = []string{}
		for _, id := range entries[i].WithIDs {
			if names[id] != "" {
				entries[i].With = append(entries[i].With, names[id])
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "more": len(entries) == historyPage})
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
