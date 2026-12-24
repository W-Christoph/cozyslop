package hub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"cozycast/internal/neko"
	"cozycast/internal/neko/nekotest"
	"cozycast/internal/store"
)

// linked adds the room "home", whose neko is reached through wrap: it passes
// requests on to next, or does what a bad connection would.
func (f *fixture) linked(wrap func(next http.Handler, w http.ResponseWriter, r *http.Request)) (*Room, *nekotest.Server) {
	f.t.Helper()
	fake := nekotest.New(f.t, "secret")
	target, err := url.Parse(fake.URL())
	requireOK(f.t, err)
	next := httputil.NewSingleHostReverseProxy(target)
	link := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wrap(next, w, r) }))
	f.t.Cleanup(link.CloseClientConnections)
	nc, err := neko.NewClient(link.URL, "secret", nil)
	requireOK(f.t, err)
	requireOK(f.t, f.h.Add(f.ctx, RoomConfig{Name: "home", Neko: nc}))
	r := f.h.Room("home")
	f.t.Cleanup(func() { f.h.Remove("home", "not_found") })
	deadline := time.Now().Add(testTimeout)
	for r.Streams() == nil || r.OfflineSince() != (time.Time{}) {
		if time.Now().After(deadline) {
			f.t.Fatal("the room never connected")
		}
		time.Sleep(time.Millisecond)
	}
	return r, fake
}

// neko made the tab's member, but its answer was lost: the next request
// must not try to make the member a second time.
func TestLostAnswerToNewMember(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	var lose atomic.Bool
	r, _ := f.linked(func(next http.Handler, w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPost && q.URL.Path == "/api/members" && lose.CompareAndSwap(true, false) {
			next.ServeHTTP(httptest.NewRecorder(), q)
			panic(http.ErrAbortHandler)
		}
		next.ServeHTTP(w, q)
	})
	rec := newRecording()
	c, err := r.Join(f.ctx, JoinRequest{Identity: anon("guest"), Send: rec.send, Kill: rec.kill})
	requireOK(t, err)
	lose.Store(true)
	if _, err := r.NekoToken(f.ctx, c); err == nil {
		t.Fatal("a token without an answer")
	}
	_, err = r.NekoToken(f.ctx, c)
	requireOK(t, err)
}

// A setting that takes long to reach neko does not land on a newer one.
func TestNekoEndsWithNewestSettings(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	var hold atomic.Bool
	held, release := make(chan struct{}), make(chan struct{})
	_, fake := f.linked(func(next http.Handler, w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/api/room/settings" && hold.CompareAndSwap(true, false) {
			close(held)
			<-release
		}
		next.ServeHTTP(w, q)
	})
	f.h.Room("home").reapplyNekoSettings(f.ctx) // after the one on connecting
	save := func(ownership bool) {
		requireOK(t, f.s.SaveRoomSettings(f.ctx, store.RoomSettings{Name: "home", Access: "public", RemoteOwnership: ownership}))
		f.h.RoomSettingsChanged(f.ctx, "home")
	}
	save(true)
	hold.Store(true)
	first, second := make(chan struct{}), make(chan struct{})
	go func() { defer close(first); save(false) }()
	<-held
	go func() { defer close(second); save(true) }()
	select { // it has to wait for the first
	case <-second:
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-first
	<-second
	requireEqual(t, f.h.Room("home").Settings().RemoteOwnership, true)
	requireEqual(t, fake.ImplicitHosting(), false)
}

// A room whose neko does not answer must not leave someone their rights in
// the other rooms.
func TestHungRoomDoesNotDelayRevocation(t *testing.T) {
	f := newFixture(t, store.RoomSettings{Name: "main"})
	var hang atomic.Bool
	release := make(chan struct{})
	r, _ := f.linked(func(next http.Handler, w http.ResponseWriter, q *http.Request) {
		if hang.Load() {
			io.Copy(io.Discard, q.Body)
			<-release
		}
		next.ServeHTTP(w, q)
	})
	admin := f.flags(f.user("admin"), true, true)
	rec := newRecording()
	c, err := r.Join(f.ctx, JoinRequest{Identity: admin, Send: rec.send, Kill: rec.kill})
	requireOK(t, err)
	_, err = r.NekoToken(f.ctx, c)
	requireOK(t, err)
	main, _ := f.join(admin)
	_, err = f.r.NekoToken(f.ctx, main)
	requireOK(t, err)

	hang.Store(true)
	requireOK(t, f.s.UpdateFlags(f.ctx, admin.User.ID, false, true, false))
	done := make(chan struct{})
	go func() { defer close(done); f.h.UserChanged(f.ctx, admin.User.ID) }()
	deadline := time.Now().Add(testTimeout)
	for {
		p, _ := f.fake.Member(main.ID)
		if !f.r.isAdmin(main) && !p.CanHost {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still an admin in the other room")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-done
}

// An offline neko is not asked, and gets the rights as they are when it is
// back.
func TestOfflineNekoCatchesUp(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	f.permission(id, store.Permission{Remote: true})
	c, _ := f.join(id)
	_, err := f.r.NekoToken(f.ctx, c)
	requireOK(t, err)
	f.r.mu.Lock()
	f.r.offline = true
	f.r.mu.Unlock()
	f.permission(id, store.Permission{})
	before := len(f.fake.Calls())
	f.h.PermissionsChanged(f.ctx, f.r.Name, id.User.ID)
	requireEqual(t, len(f.fake.Calls()), before)

	f.r.neko.Reconnect()
	deadline := time.Now().Add(testTimeout)
	for {
		if p, _ := f.fake.Member(c.ID); !p.CanHost {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("neko still lets them take the remote")
		}
		time.Sleep(time.Millisecond)
	}
}

// The others see someone with a second tab as they are.
func TestSecondTabUpdatesPresence(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	_, others := f.join(anon("guest"))
	c, _ := f.join(id)
	f.r.Handle(f.ctx, c, ClientMsg{Type: "muted", Muted: true, Paused: true})
	f.r.Handle(f.ctx, c, ClientMsg{Type: "activity", Active: false})
	f.join(id)
	u := others.lastUser(id.Key())
	requireEqual(t, u.Active, true)
	requireEqual(t, u.Muted, false)
	requireEqual(t, u.Paused, false)
}

// A tab that joins between a change to its account and UserChanged brings
// the change with it.
func TestProfileChangedWhileJoining(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	_, others := f.join(anon("guest"))
	c, _ := f.join(id)
	_, err := f.r.NekoToken(f.ctx, c)
	requireOK(t, err)
	requireOK(t, f.s.UpdateProfile(f.ctx, id.User.ID, "New Name", "#abcdef"))
	f.join(id)
	f.h.UserChanged(f.ctx, id.User.ID)
	requireEqual(t, others.lastUser(id.Key()).Nickname, "New Name")
	p, _ := f.fake.Member(c.ID)
	requireEqual(t, p.Name, "New Name")
}

// lastUser is the person as the tab was last told.
func (r *recording) lastUser(key string) (u User) {
	for _, m := range r.snapshot() {
		if m, ok := m.(userMsg); ok && m.User.Key == key {
			u = m.User
		}
	}
	return u
}

// A tab that hangs up while it joins leaves nothing of its invite behind.
func TestHangupWhileJoiningKeepsNoGrant(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	first, _ := f.join(id)
	max := 1
	inv := &store.Invite{Room: f.r.Name, Temporary: true, Remote: true, MaxUses: &max}
	requireOK(t, f.s.CreateInvite(f.ctx, inv))
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.r.chatMu.Lock()
	done := make(chan error, 1)
	go func() {
		rec := newRecording()
		_, err := f.r.Join(ctx, JoinRequest{Identity: id, AccessCode: inv.Code, Send: rec.send, Kill: rec.kill})
		done <- err
	}()
	deadline := time.Now().Add(testTimeout)
	for {
		if got, err := f.s.Invite(f.ctx, inv.Code); err == nil && got.Uses == 1 {
			break
		}
		if time.Now().After(deadline) {
			f.r.chatMu.Unlock()
			t.Fatal("the join did not take the invite")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	f.r.chatMu.Unlock()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Join: %v", err)
	}
	got, err := f.s.Invite(f.ctx, inv.Code)
	requireOK(t, err)
	requireEqual(t, got.Uses, 0)
	f.r.mu.Lock()
	defer f.r.mu.Unlock()
	requireEqual(t, first.m.rights.Remote, false)
	requireEqual(t, first.m.grant == nil, true)
}
