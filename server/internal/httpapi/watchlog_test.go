package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"cozycast/internal/anilist"
	"cozycast/internal/auth"
	"cozycast/internal/httpapi"
	"cozycast/internal/hub"
	"cozycast/internal/neko"
	"cozycast/internal/store"
)

func newWatchlogTest(t *testing.T) *apiTest {
	t.Helper()
	ani := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		switch {
		case strings.Contains(req.Query, "Page"):
			w.Write([]byte(`{"data":{"Page":{"media":[{"id":154587,"title":{"romaji":"Sousou no Frieren","english":"Frieren"},"episodes":28,"seasonYear":2023,"coverImage":{"medium":"f.jpg"}}]}}}`))
		case req.Variables["id"] == float64(154587):
			w.Write([]byte(`{"data":{"Media":{"id":154587,"title":{"romaji":"Sousou no Frieren","english":"Frieren"},"episodes":28,"coverImage":{"medium":"f.jpg"}}}}`))
		default:
			w.Write([]byte(`{"errors":[{"message":"Not Found.","status":404}]}`))
		}
	}))
	t.Cleanup(ani.Close)
	client := anilist.New()
	client.URL = ani.URL

	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	wl, err := store.OpenWatchlog(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { wl.Close() })
	nc, err := neko.NewClient("http://127.0.0.1:1", "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := hub.New(st, t.TempDir(), []hub.RoomConfig{{Name: "default", Neko: nc}})
	h.Watchlog = wl
	srv := httptest.NewServer(httpapi.New(httpapi.Deps{Store: st, Auth: auth.New(st, false), Hub: h, AniList: client, Watchlog: wl}).Handler())
	t.Cleanup(srv.Close)
	return &apiTest{t: t, st: st, srv: srv, h: h}
}

func TestWatchlog(t *testing.T) {
	a := newWatchlogTest(t)
	a.user("admin", true)
	a.user("alice", false)
	a.user("bob", false)
	admin, alice := a.login("admin"), a.login("alice")

	a.error(a.client(), "GET", "/api/watchlog", nil, 401, "Please log in.")
	a.error(alice, "GET", "/api/watchlog", nil, 404, "The watchlog is off.")
	a.call(admin, "PUT", "/api/admin/settings", map[string]any{"message": "", "registration": "invite", "watchlog": true}, 200, nil)
	var settings struct{ Watchlog bool }
	a.call(alice, "GET", "/api/settings", nil, 200, &settings)
	if !settings.Watchlog {
		t.Fatal("setting not on")
	}

	var found []struct {
		ID       int64
		Title    string
		Episodes int
		Year     int
	}
	a.call(alice, "GET", "/api/watchlog/search?q=frieren", nil, 200, &found)
	if len(found) != 1 || found[0].ID != 154587 || found[0].Episodes != 28 || found[0].Year != 2023 {
		t.Fatalf("search: %+v", found)
	}
	a.error(alice, "GET", "/api/watchlog/search?q=f", nil, 400, "Search for 2 to 100 characters.")
	a.error(alice, "POST", "/api/watchlog/anime", map[string]any{"id": 1}, 404, "AniList has no such anime.")
	a.call(alice, "POST", "/api/watchlog/anime", map[string]any{"id": 154587}, 200, nil)

	// Where it is watched: an address with {ep}, or any episode's page.
	var addressed store.Anime
	for given, want := range map[string]string{
		"https://site.example/watch?id=7&ep={ep}":   "https://site.example/watch?id=7&ep={ep}",
		" https://site.example/frieren-episode-12 ": "https://site.example/frieren-episode-{ep}",
		"": "",
	} {
		a.call(alice, "PUT", "/api/watchlog/anime/154587/address", map[string]any{"url": given}, 200, &addressed)
		if addressed.WatchURL != want {
			t.Fatalf("address %q: %+v", given, addressed)
		}
	}
	for _, bad := range []string{"https://site.example/watch/AbC123", "javascript:alert({ep})", "frieren-episode-5"} {
		a.error(alice, "PUT", "/api/watchlog/anime/154587/address", map[string]any{"url": bad}, 400, "Give the address of an episode's page, with {ep} where its number goes.")
	}
	a.error(alice, "PUT", "/api/watchlog/anime/1/address", map[string]any{"url": ""}, 404, "That show is not on the watchlog.")

	// Alice watched 1 to 5 but not 3.
	var changed store.Progress
	a.call(alice, "PUT", "/api/watchlog/progress/154587/alice", map[string]any{"from": 1, "to": 5, "watched": true}, 200, nil)
	a.call(alice, "PUT", "/api/watchlog/progress/154587/alice", map[string]any{"from": 3, "watched": false}, 200, &changed)
	if changed.Username != "alice" || changed.AnimeID != 154587 || !reflect.DeepEqual(changed.Watched, [][2]int{{1, 2}, {4, 5}}) {
		t.Fatalf("changed: %+v", changed)
	}
	for _, bad := range []map[string]any{{"from": 29, "watched": true}, {"from": 0, "watched": true}, {"from": 5, "to": 4, "watched": true}, {"from": 1, "to": 10000, "watched": false}} {
		a.error(alice, "PUT", "/api/watchlog/progress/154587/alice", bad, 400, "The show has no such episode.")
	}
	a.error(alice, "PUT", "/api/watchlog/progress/154587/bob", map[string]any{"from": 1, "watched": true}, 403, "You can only change your own progress.")
	a.error(alice, "PUT", "/api/watchlog/progress/1/alice", map[string]any{"from": 1, "watched": true}, 404, "That show is not on the watchlog.")
	a.call(admin, "PUT", "/api/watchlog/progress/154587/bob", map[string]any{"from": 2, "watched": true}, 200, nil)
	a.error(admin, "PUT", "/api/watchlog/progress/154587/nobody", map[string]any{"from": 2, "watched": true}, 404, "Unknown user.")

	var log struct {
		Anime    []store.Anime
		People   []struct{ Username, AvatarURL string }
		Progress []store.Progress
	}
	a.call(alice, "GET", "/api/watchlog", nil, 200, &log)
	if len(log.Anime) != 1 || log.Anime[0].Title != "Sousou no Frieren" || len(log.People) != 2 ||
		log.People[0].Username != "alice" || len(log.Progress) != 2 || log.Progress[1].Username != "bob" ||
		!reflect.DeepEqual(log.Progress[1].Watched, [][2]int{{2, 2}}) {
		t.Fatalf("watchlog: %+v", log)
	}

	// Bob leaves the watchlog: he is not on it for anyone, and cannot use
	// it, until he takes part again. What he watched is kept.
	bob := a.login("bob")
	var me struct{ User struct{ WatchlogOff bool } }
	a.call(bob, "PUT", "/api/me/watchlog", map[string]any{"off": true}, 200, &me)
	if !me.User.WatchlogOff {
		t.Fatalf("me: %+v", me)
	}
	a.error(bob, "GET", "/api/watchlog", nil, 403, "You left the watchlog. Take part again in the settings.")
	a.error(admin, "PUT", "/api/watchlog/progress/154587/bob", map[string]any{"from": 3, "watched": true}, 404, "Unknown user.")
	a.call(alice, "GET", "/api/watchlog", nil, 200, &log)
	if len(log.People) != 1 || len(log.Progress) != 1 || log.Progress[0].Username != "alice" {
		t.Fatalf("without bob: %+v", log)
	}
	a.call(bob, "PUT", "/api/me/watchlog", map[string]any{"off": false}, 200, nil)
	a.call(alice, "GET", "/api/watchlog", nil, 200, &log)
	if len(log.People) != 2 || len(log.Progress) != 2 {
		t.Fatalf("bob back: %+v", log)
	}

	// Bob stopped following it: alice may not say so, bob and admins may.
	a.error(alice, "PUT", "/api/watchlog/follow/154587/bob", map[string]any{"mode": "dropped"}, 403, "You can only change your own progress.")
	a.error(admin, "PUT", "/api/watchlog/follow/1/bob", map[string]any{"mode": "dropped"}, 404, "That show is not on the watchlog.")
	for _, mode := range []string{"sometimes", "hold"} {
		a.error(admin, "PUT", "/api/watchlog/follow/154587/bob", map[string]any{"mode": mode}, 400, "The mode is planned, following, casual or dropped.")
	}
	var following struct {
		Follows  []store.Follow
		Progress []store.Progress
	}
	// Then he watches along casually, and then follows it again.
	for _, mode := range []string{"dropped", "casual"} {
		a.call(admin, "PUT", "/api/watchlog/follow/154587/bob", map[string]any{"mode": mode}, 204, nil)
		a.call(alice, "GET", "/api/watchlog", nil, 200, &following)
		if len(following.Follows) != 2 || following.Follows[1].Username != "bob" || following.Follows[1].AnimeID != 154587 ||
			following.Follows[1].Mode != mode || following.Follows[0].Mode != "following" || following.Progress[0].WatchedAt == 0 {
			t.Fatalf("%s: %+v", mode, following)
		}
	}
	a.call(admin, "PUT", "/api/watchlog/follow/154587/bob", map[string]any{"mode": "following"}, 204, nil)
	// Names linked to a show are listed; an admin unlinks one.
	if err := a.h.Watchlog.SaveAlias(context.Background(), "some frieren", 154587); err != nil {
		t.Fatal(err)
	}
	var linked struct{ Aliases []store.Alias }
	a.call(alice, "GET", "/api/watchlog", nil, 200, &linked)
	if len(linked.Aliases) != 1 || linked.Aliases[0] != (store.Alias{Alias: "some frieren", AnimeID: 154587}) {
		t.Fatalf("aliases: %+v", linked)
	}
	a.error(alice, "DELETE", "/api/watchlog/aliases/some%20frieren", nil, 403, "Only admins can unlink a name.")
	a.call(admin, "DELETE", "/api/watchlog/aliases/some%20frieren", nil, 204, nil)
	a.error(admin, "DELETE", "/api/watchlog/aliases/some%20frieren", nil, 404, "That name is not linked to a show.")
	a.call(alice, "GET", "/api/watchlog", nil, 200, &following)
	if len(following.Follows) != 2 || following.Follows[1].Mode != "following" {
		t.Fatalf("follows still: %+v", following)
	}

	// Alice picks who she watches it with; that is hers alone.
	a.error(alice, "PUT", "/api/watchlog/with/154587/alice", map[string]any{"with": true}, 400, "That is you.")
	a.error(alice, "PUT", "/api/watchlog/with/154587/nobody", map[string]any{"with": true}, 404, "Unknown user.")
	a.error(alice, "PUT", "/api/watchlog/with/1/bob", map[string]any{"with": true}, 404, "That show is not on the watchlog.")
	a.call(alice, "PUT", "/api/watchlog/with/154587/bob", map[string]any{"with": true}, 204, nil)
	for who, want := range map[*http.Client]int{alice: 1, bob: 0} {
		var with struct{ With []store.With }
		a.call(who, "GET", "/api/watchlog", nil, 200, &with)
		if len(with.With) != want || want == 1 && with.With[0] != (store.With{Username: "bob", AnimeID: 154587, Mode: "yes"}) {
			t.Fatalf("with: %+v", with)
		}
	}
	// She fixes that; it shows on her list only.
	a.error(alice, "PUT", "/api/watchlog/lock/1", map[string]any{"locked": true}, 404, "That show is not on your list.")
	a.call(alice, "PUT", "/api/watchlog/lock/154587", map[string]any{"locked": true}, 204, nil)
	for who, want := range map[*http.Client]bool{alice: true, bob: false} {
		a.call(who, "GET", "/api/watchlog", nil, 200, &following)
		if following.Follows[0].Username != "alice" || following.Follows[0].Locked != want || following.Follows[1].Locked {
			t.Fatalf("locked: %+v", following.Follows)
		}
	}
	// What she watched, and not what Bob did.
	var history struct {
		Entries []store.Entry
		More    bool
	}
	a.call(alice, "GET", "/api/watchlog/history", nil, 200, &history)
	if len(history.Entries) == 0 || history.More || history.Entries[0].AnimeID != 154587 || history.Entries[0].InRoom || history.Entries[0].With == nil {
		t.Fatalf("history: %+v", history)
	}
	a.call(alice, "GET", "/api/watchlog/history?before=1", nil, 200, &history)
	if len(history.Entries) != 0 {
		t.Fatalf("history before: %+v", history)
	}
	a.error(a.client(), "GET", "/api/watchlog/history", nil, 401, "Please log in.")

	// Unticking past the show's end is fine.
	a.call(alice, "PUT", "/api/watchlog/progress/154587/alice", map[string]any{"from": 1, "to": 9999, "watched": false}, 200, &changed)
	if len(changed.Watched) != 0 {
		t.Fatalf("cleared: %+v", changed)
	}
	// Off her list, it is still on Bob's; only an admin removes it for all.
	a.call(alice, "DELETE", "/api/watchlog/list/154587", nil, 204, nil)
	a.call(alice, "GET", "/api/watchlog", nil, 200, &following)
	if len(following.Follows) != 1 || following.Follows[0].Username != "bob" {
		t.Fatalf("off the list: %+v", following)
	}
	a.error(alice, "DELETE", "/api/watchlog/anime/154587", nil, 403, "Only admins can remove a show for everyone.")
	a.call(admin, "DELETE", "/api/watchlog/anime/154587", nil, 204, nil)
	a.call(alice, "GET", "/api/watchlog", nil, 200, &log)
	if len(log.Anime) != 0 || len(log.Progress) != 0 {
		t.Fatalf("after delete: %+v", log)
	}
}

// A pasted address of an episode's page: the show it may be, and where it
// is watched, with its site on the list of anime sites; which admins change.
func TestWatchlogLinksAndSites(t *testing.T) {
	a := newWatchlogTest(t)
	a.user("admin", true)
	a.user("alice", false)
	admin, alice := a.login("admin"), a.login("alice")
	a.call(admin, "PUT", "/api/admin/settings", map[string]any{"message": "", "registration": "invite", "watchlog": true}, 200, nil)

	type link struct {
		Title   string
		Episode int
		Results []struct{ ID, Year int64 }
	}
	var got link
	a.call(alice, "GET", "/api/watchlog/link?url="+url.QueryEscape("https://www.site.example/watch/sousou-no-frieren-episode-5"), nil, 200, &got)
	if got.Title != "sousou no frieren" || got.Episode != 5 || len(got.Results) != 1 || got.Results[0].ID != 154587 || got.Results[0].Year != 2023 {
		t.Fatalf("link: %+v", got)
	}
	a.call(alice, "GET", "/api/watchlog/link?url="+url.QueryEscape("https://stream.example/watch/G4VUQ1/the-journeys-end"), nil, 200, &got)
	if got.Title != "the journeys end" || got.Episode != 0 {
		t.Fatalf("link without episode: %+v", got)
	}
	a.error(alice, "GET", "/api/watchlog/link?url=frieren", nil, 400, "Paste the address of an episode's page.")
	a.error(alice, "GET", "/api/watchlog/link?url="+url.QueryEscape("https://stream.example/watch/G4VUQ1"), nil, 400,
		"The address does not say the show. Search for it by name, and set the address in its window.")

	// Saved for episode 1, where the address does not say which.
	a.call(alice, "POST", "/api/watchlog/anime", map[string]any{"id": 154587}, 200, nil)
	var addressed store.Anime
	a.call(alice, "PUT", "/api/watchlog/anime/154587/address", map[string]any{"url": "https://www.site.example/watch/sousou-no-frieren-episode-1"}, 200, &addressed)
	a.call(alice, "PUT", "/api/watchlog/anime/154587/address", map[string]any{"url": "https://eu.stream.example/watch/G4VUQ1/the-journeys-end", "episode": 1}, 200, &addressed)
	if addressed.WatchURL != "https://www.site.example/watch/sousou-no-frieren-episode-{ep}" || addressed.PageURL != "https://eu.stream.example/watch/G4VUQ1/the-journeys-end" || addressed.PageEpisode != 1 {
		t.Fatalf("addressed: %+v", addressed)
	}
	a.error(alice, "PUT", "/api/watchlog/anime/154587/address", map[string]any{"url": "https://stream.example/x", "episode": 10000}, 400, "The show has no such episode.")
	a.error(alice, "PUT", "/api/watchlog/anime/154587/address", map[string]any{"url": "frieren", "episode": 1}, 400, "Give the address of an episode's page, with {ep} where its number goes.")

	// Their sites are anime sites now.
	var sites []store.Site
	a.error(alice, "GET", "/api/watchlog/sites", nil, 403, "Only admins can change the anime sites.")
	a.error(alice, "POST", "/api/watchlog/sites", map[string]any{"host": "x.example"}, 403, "Only admins can change the anime sites.")
	a.call(admin, "GET", "/api/watchlog/sites", nil, 200, &sites)
	if len(sites) != 2 || sites[0].Host != "eu.stream.example" || sites[1].Host != "site.example" {
		t.Fatalf("sites: %+v", sites)
	}
	a.call(admin, "POST", "/api/watchlog/sites", map[string]any{"host": " https://WWW.Anime.example/home "}, 200, &sites)
	if len(sites) != 3 || sites[0].Host != "anime.example" {
		t.Fatalf("added: %+v", sites)
	}
	a.error(admin, "POST", "/api/watchlog/sites", map[string]any{"host": "localhost"}, 400, "Give a site, such as site.example, or the address of a page on it.")
	a.call(admin, "DELETE", "/api/watchlog/sites/anime.example", nil, 204, nil)
	a.error(admin, "DELETE", "/api/watchlog/sites/anime.example", nil, 404, "That site is not on the list.")
}
