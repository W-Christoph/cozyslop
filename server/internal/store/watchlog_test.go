package store

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestWatchlog(t *testing.T) {
	ctx := context.Background()
	s, err := OpenWatchlog(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	// Accounts are the main database's: ids only here.
	alice, bob := &User{ID: 1}, &User{ID: 2}

	if err := s.SetWatched(ctx, alice.ID, 1, 1, 3, true, "manual"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("progress for an unknown show: %v", err)
	}
	twelve := 12
	a := &Anime{ID: 1, Title: "Frieren", Episodes: &twelve}
	if err := s.SaveAnime(ctx, a); err != nil || a.AddedAt == 0 {
		t.Fatalf("save: %v %+v", err, a)
	}
	// Saving again updates what AniList says and keeps when it was added.
	added := a.AddedAt
	if err := s.SaveAnime(ctx, &Anime{ID: 1, Title: "Sousou no Frieren"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Anime(ctx, 1); err != nil || got.Title != "Sousou no Frieren" || got.Episodes != nil || got.AddedAt != added {
		t.Fatalf("updated: %v %+v", err, got)
	}
	// Where it is watched is the watchlog's own: AniList's news keep it.
	if err := s.SetWatchURL(ctx, 1, "https://site.example/frieren-episode-{ep}"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWatchURL(ctx, 9, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("address of an unknown show: %v", err)
	}
	if err := s.SetPage(ctx, 1, "https://site.example/watch/abc", 7); err != nil {
		t.Fatal(err)
	}
	eight, at := 8, int64(1700000000)
	if ids, err := s.AiringAnime(ctx); err != nil || len(ids) != 1 {
		t.Fatalf("airing, length unknown: %v %v", ids, err)
	}
	b := &Anime{ID: 1, Title: "Sousou no Frieren", Episodes: &twelve, NextEpisode: &eight, NextAiringAt: &at}
	if err := s.SaveAnime(ctx, b); err != nil || b.WatchURL != "https://site.example/frieren-episode-{ep}" ||
		b.PageURL != "https://site.example/watch/abc" || b.PageEpisode != 7 {
		t.Fatalf("save keeps the address: %v %+v", err, b)
	}
	if got, err := s.Anime(ctx, 1); err != nil || *got.NextEpisode != 8 || *got.NextAiringAt != at || got.WatchURL != b.WatchURL {
		t.Fatalf("airing: %v %+v", err, got)
	}
	if err := s.SaveAnime(ctx, &Anime{ID: 1, Title: "Sousou no Frieren", Episodes: &twelve}); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.AiringAnime(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("finished airing: %v %v", ids, err)
	}

	// Alice watched 1 to 5 and unticks 2; a room then saw 4 (which she has)
	// and 7, with Bob.
	if err := s.SetWatched(ctx, alice.ID, 1, 1, 5, true, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWatched(ctx, alice.ID, 1, 2, 2, false, "manual"); err != nil {
		t.Fatal(err)
	}
	for _, episode := range []int{4, 7} {
		if err := s.MarkWatched(ctx, []int64{alice.ID, bob.ID}, 1, episode); err != nil {
			t.Fatal(err)
		}
	}
	// Seeing 4 again is when Alice watched the show last.
	later := s.now().Add(time.Hour)
	s.now = func() time.Time { return later }
	if err := s.MarkWatched(ctx, []int64{alice.ID}, 1, 4); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkWatched(ctx, []int64{alice.ID}, 2, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an episode of an unknown show: %v", err)
	}
	list, err := s.ListProgress(ctx)
	if err != nil || len(list) != 2 || list[0].UserID != alice.ID || !reflect.DeepEqual(list[0].Watched, [][2]int{{1, 1}, {3, 5}, {7, 7}}) || list[0].WatchedAt != later.Unix() ||
		list[1].UserID != bob.ID || !reflect.DeepEqual(list[1].Watched, [][2]int{{4, 4}, {7, 7}}) {
		t.Fatalf("progress: %v %+v", err, list)
	}
	if got, err := s.Watched(ctx, bob.ID, 1); err != nil || !reflect.DeepEqual(got, [][2]int{{4, 4}, {7, 7}}) {
		t.Fatalf("watched: %v %+v", err, got)
	}

	// A deleted account leaves nothing.
	if err := s.SetFollow(ctx, 3, 99, FollowDropped); !errors.Is(err, ErrNotFound) {
		t.Fatalf("following a show that is not listed: %v", err)
	}
	// The mode is replaced, and following takes it back.
	for _, mode := range []string{FollowDropped, FollowCasual} {
		if err := s.SetFollow(ctx, 3, 1, mode); err != nil {
			t.Fatal(err)
		}
		if got := listOf(t, s, 3); got[1] != mode {
			t.Fatalf("list: %+v", got)
		}
	}
	if err := s.SetFollow(ctx, bob.ID, 1, FollowCasual); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFollow(ctx, bob.ID, 1, FollowFollowing); err != nil {
		t.Fatal(err)
	}
	if got := listOf(t, s, bob.ID); got[1] != FollowFollowing {
		t.Fatalf("list: %+v", got)
	}
	if err := s.SetWatched(ctx, 3, 1, 1, 2, true, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, 3); err != nil {
		t.Fatal(err)
	}
	follows, err := s.ListFollows(ctx)
	if list, _ := s.ListProgress(ctx); err != nil || len(follows) != 2 || len(list) != 2 {
		t.Fatalf("after deleting an account: %v %+v %+v", err, follows, list)
	}

	if err := s.SetWatched(ctx, bob.ID, 1, 1, 9999, false, "manual"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListProgress(ctx); len(list) != 1 {
		t.Fatalf("after clearing: %+v", list)
	}
	if got, err := s.Watched(ctx, bob.ID, 1); err != nil || len(got) != 0 {
		t.Fatalf("cleared: %v %+v", err, got)
	}

	if err := s.SaveAlias(ctx, "sousou no frieren", 1); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AnimeByAlias(ctx, "sousou no frieren"); err != nil || got.ID != 1 {
		t.Fatalf("alias: %v %+v", err, got)
	}
	if _, err := s.AnimeByAlias(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown alias: %v", err)
	}

	// Removing the show takes its progress and aliases along.
	if err := s.DeleteAnime(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListProgress(ctx); len(list) != 0 {
		t.Fatalf("progress left: %+v", list)
	}
	if _, err := s.AnimeByAlias(ctx, "sousou no frieren"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("alias left: %v", err)
	}
	if err := s.DeleteAnime(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

// listOf is the shows on an account's list, with their modes.
func listOf(t *testing.T, s *Watchlog, user int64) map[int64]string {
	t.Helper()
	list, err := s.ListFollows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]string{}
	for _, f := range list {
		if f.UserID == user {
			out[f.AnimeID] = f.Mode
		}
	}
	return out
}

// withOf is who an account watches a show with, with their modes.
func withOf(t *testing.T, s *Watchlog, user, anime int64) map[int64]string {
	t.Helper()
	list, err := s.ListWith(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]string{}
	for _, w := range list {
		if w.AnimeID == anime {
			out[w.OtherID] = w.Mode
		}
	}
	return out
}

func newWatchlogWithShow(t *testing.T) *Watchlog {
	t.Helper()
	s, err := OpenWatchlog(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { now = now.Add(time.Hour); return now }
	if err := s.SaveAnime(context.Background(), &Anime{ID: 1, Title: "Show"}); err != nil {
		t.Fatal(err)
	}
	return s
}

// Two start a show and watch 1 to 4, and a third joins for 5.
func TestWatchlogCompanions(t *testing.T) {
	ctx := context.Background()
	const me, mika, tobi = 1, 2, 3
	s := newWatchlogWithShow(t)
	mark := func(episode int, users ...int64) {
		t.Helper()
		if err := s.MarkWatched(ctx, users, 1, episode); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, user int64, want map[int64]string) {
		t.Helper()
		if got := withOf(t, s, user, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %+v, want %+v", when, got, want)
		}
	}
	mark(1, me, mika)
	want("started together", me, map[int64]string{mika: WithAuto})
	want("started together", mika, map[int64]string{me: WithAuto})
	mark(2, me, mika)
	mark(3, me, mika)
	mark(4, me, mika)
	mark(5, me, mika, tobi)
	want("tobi joins", me, map[int64]string{mika: WithAuto, tobi: WithJoined})
	want("tobi", tobi, map[int64]string{me: WithJoined, mika: WithJoined})
	if got := listOf(t, s, tobi); got[1] != FollowNew {
		t.Fatalf("tobi's list: %+v", got)
	}
	// Without Tobi, that was all.
	mark(6, me, mika)
	want("without tobi", me, map[int64]string{mika: WithAuto})
	// Twice in a row, it is with Tobi too.
	mark(7, me, mika, tobi)
	mark(8, me, mika, tobi)
	want("tobi stays", me, map[int64]string{mika: WithAuto, tobi: WithAuto})
	if got := listOf(t, s, tobi); got[1] != FollowFollowing {
		t.Fatalf("tobi's list: %+v", got)
	}
	// Who is ahead is not missed, and who is missing is, three times over.
	if err := s.SetWatched(ctx, tobi, 1, 9, 20, true, "manual"); err != nil {
		t.Fatal(err)
	}
	mark(9, me)
	mark(10, me)
	want("twice alone", me, map[int64]string{mika: WithAuto, tobi: WithAuto})
	mark(11, me)
	want("three times", me, map[int64]string{tobi: WithAuto})
	// By hand it stays, either way.
	for other, with := range map[int64]bool{mika: true, tobi: false} {
		if err := s.SetWith(ctx, me, 1, other, with); err != nil {
			t.Fatal(err)
		}
	}
	for episode := 12; episode < 17; episode++ {
		mark(episode, me)
	}
	mark(21, me, tobi)
	mark(22, me, tobi)
	want("by hand", me, map[int64]string{mika: WithYes, tobi: WithNo})
	// Seeing an old episode along with someone is not getting on with it.
	mark(3, me, 4)
	want("seen again", me, map[int64]string{mika: WithYes, tobi: WithNo})
	want("the new one", 4, map[int64]string{me: WithJoined})
	if err := s.SetWith(ctx, me, 99, mika, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown show: %v", err)
	}
}

func TestWatchlogLists(t *testing.T) {
	ctx := context.Background()
	s := newWatchlogWithShow(t)
	check := func(when, want string) {
		t.Helper()
		if got := listOf(t, s, 1)[1]; got != want {
			t.Fatalf("%s: %q, want %q", when, got, want)
		}
	}
	set := func(mode string) {
		t.Helper()
		if err := s.SetFollow(ctx, 1, 1, mode); err != nil {
			t.Fatal(err)
		}
	}
	mark := func(episode int) {
		t.Helper()
		if err := s.MarkWatched(ctx, []int64{1, 2}, 1, episode); err != nil {
			t.Fatal(err)
		}
	}
	check("at first", "")
	mark(1)
	check("one episode", FollowNew)
	mark(1)
	check("the same again", FollowNew)
	mark(2)
	check("two", FollowFollowing)
	for _, c := range []struct{ set, want string }{{FollowPlanned, FollowFollowing}, {FollowHold, FollowFollowing}, {FollowCasual, FollowCasual}, {FollowDropped, FollowDropped}} {
		set(c.set)
		mark(3)
		check(c.set, c.want)
	}

	entries, err := s.History(ctx, 1, 1<<60, 100)
	if err != nil || len(entries) != 3 || entries[0].From != 3 || !entries[0].InRoom || !reflect.DeepEqual(entries[0].WithIDs, []int64{2}) || entries[2].From != 1 {
		t.Fatalf("history: %v %+v", err, entries)
	}
	if err := s.SetWatched(ctx, 1, 1, 10, 12, true, "manual"); err != nil {
		t.Fatal(err)
	}
	entries, err = s.History(ctx, 1, 1<<60, 1)
	if err != nil || len(entries) != 1 || entries[0].From != 10 || entries[0].To != 12 || entries[0].Count != 3 || entries[0].InRoom || entries[0].WithIDs != nil {
		t.Fatalf("ticked: %v %+v", err, entries)
	}
	if older, err := s.History(ctx, 1, entries[0].WatchedAt, 100); err != nil || len(older) != 3 {
		t.Fatalf("older: %v %+v", err, older)
	}

	// Removed, nothing of it is left; the other keeps theirs.
	if err := s.RemoveFromList(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	check("removed", "")
	if entries, _ := s.History(ctx, 1, 1<<60, 100); len(entries) != 0 || len(withOf(t, s, 1, 1)) != 0 {
		t.Fatalf("left: %+v", entries)
	}
	if watched, _ := s.Watched(ctx, 2, 1); len(watched) != 1 || listOf(t, s, 2)[1] == "" {
		t.Fatalf("the other's: %+v", watched)
	}
	// Ticked by hand, it is on the list at once.
	if err := s.SetWatched(ctx, 1, 1, 1, 1, true, "manual"); err != nil {
		t.Fatal(err)
	}
	check("ticked", FollowFollowing)
}

// Fixed, who a show is watched with changes by hand only.
func TestWatchlogCompanionsLocked(t *testing.T) {
	ctx := context.Background()
	const me, mika, tobi = 1, 2, 3
	s := newWatchlogWithShow(t)
	mark := func(episode int, users ...int64) {
		t.Helper()
		if err := s.MarkWatched(ctx, users, 1, episode); err != nil {
			t.Fatal(err)
		}
	}
	lock := func(locked bool) {
		t.Helper()
		if err := s.SetWithLocked(ctx, me, 1, locked); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, want map[int64]string) {
		t.Helper()
		if got := withOf(t, s, me, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %+v, want %+v", when, got, want)
		}
	}
	if err := s.SetWithLocked(ctx, me, 1, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("not on the list: %v", err)
	}
	mark(1, me, mika)
	mark(2, me, mika, tobi)
	want("tobi joins", map[int64]string{mika: WithAuto, tobi: WithJoined})
	lock(true)
	want("fixed", map[int64]string{mika: WithAuto})
	// Nobody comes along, and nobody goes; nor with another mode of it.
	for episode := 3; episode < 9; episode++ {
		mark(episode, me, tobi)
	}
	if err := s.SetWatched(ctx, me, 1, 9, 12, true, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFollow(ctx, me, 1, FollowHold); err != nil {
		t.Fatal(err)
	}
	mark(13, me, tobi)
	want("still", map[int64]string{mika: WithAuto})
	// It is fixed for me alone.
	if got := withOf(t, s, tobi, 1); got[me] != WithAuto {
		t.Fatalf("tobi's: %+v", got)
	}
	if err := s.SetWith(ctx, me, 1, mika, false); err != nil {
		t.Fatal(err)
	}
	mark(14, me, mika, tobi)
	want("alone", map[int64]string{mika: WithNo})
	lock(false)
	mark(15, me, tobi)
	mark(16, me, tobi)
	want("open again", map[int64]string{mika: WithNo, tobi: WithAuto})
}

// Sites: a subdomain is what its site is, unless something else was said
// of it; a parent is not.
func TestWatchlogSites(t *testing.T) {
	ctx := context.Background()
	s := newWatchlogWithShow(t)
	for host, anime := range map[string]bool{"site.example": true, "stream.example": true, "old.site.example": false, "history.example": false} {
		if err := s.SetSite(ctx, host, anime); err != nil {
			t.Fatal(err)
		}
	}
	// Said again, an anime site keeps its time; changed, it has a new one.
	before, err := s.ListSites(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSite(ctx, "site.example", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSite(ctx, "history.example", true); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string][2]bool{
		"site.example": {true, true}, "eu.cdn.site.example": {true, true}, "old.site.example": {false, true}, "a.old.site.example": {false, true},
		"history.example": {true, true}, "example": {false, false}, "other.example": {false, false}, "mysite.example": {false, false},
	} {
		if anime, known, err := s.SiteAnime(ctx, host); err != nil || anime != want[0] || known != want[1] {
			t.Errorf("%s: %v %v %v", host, anime, known, err)
		}
	}
	if err := s.DeleteSite(ctx, "stream.example"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSite(ctx, "stream.example"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
	got, err := s.ListSites(ctx)
	if err != nil || len(got) != 3 || got[0].Host != "history.example" || !got[0].Anime || got[0].AddedAt == before[0].AddedAt ||
		got[1].Host != "old.site.example" || got[1].Anime || got[2].Host != "site.example" || got[2].AddedAt != before[2].AddedAt {
		t.Fatalf("sites: %v %+v (before %+v)", err, got, before)
	}
}

// The next page is asked for by the time of the last entry: no page ends
// between two entries of one second.
func TestWatchlogHistoryPages(t *testing.T) {
	ctx := context.Background()
	s := newWatchlogWithShow(t)
	at := int64(1_800_000_000)
	s.now = func() time.Time { return time.Unix(at, 0) }
	// Two seconds with two entries each: a room marks the earlier episodes
	// along with the one that plays.
	for _, last := range []int{5, 10} {
		if err := s.SetWatched(ctx, 1, 1, last-4, last-1, true, "manual"); err != nil {
			t.Fatal(err)
		}
		if err := s.MarkWatched(ctx, []int64{1}, 1, last); err != nil {
			t.Fatal(err)
		}
		at++
	}
	before := int64(1 << 60)
	for page, want := range [][]int{{6, 10}, {1, 5}, {}} {
		entries, err := s.History(ctx, 1, before, 1)
		if err != nil {
			t.Fatal(err)
		}
		got := []int{}
		for _, e := range entries {
			got = append(got, e.From)
			before = e.WatchedAt
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("page %d starts with episodes %v, want %v", page, got, want)
		}
	}
}
