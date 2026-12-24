package hub

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"cozycast/internal/auth"
	"cozycast/internal/neko"
	"cozycast/internal/rights"
	"cozycast/internal/store"
)

// joinDuring starts a join, holds it once it has read what the person may
// do (it has then taken a use of the invite), runs change and lets it go on.
func (f *fixture) joinDuring(id auth.Identity, change func()) (*store.Invite, *recording, error) {
	f.t.Helper()
	max := 1
	inv := &store.Invite{Room: f.r.Name, Temporary: true, MaxUses: &max}
	requireOK(f.t, f.s.CreateInvite(f.ctx, inv))
	rec := newRecording()
	done := make(chan error, 1)
	f.r.chatMu.Lock()
	go func() {
		c, err := f.r.Join(f.ctx, JoinRequest{Identity: id, AccessCode: inv.Code, Send: rec.send, Kill: rec.kill})
		if err == nil {
			f.t.Cleanup(func() { f.r.Leave(context.Background(), c) })
		}
		done <- err
	}()
	deadline := time.Now().Add(testTimeout)
	for {
		got, err := f.s.Invite(f.ctx, inv.Code)
		if err == nil && got.Uses == 1 {
			break
		}
		if err != nil || time.Now().After(deadline) {
			f.r.chatMu.Unlock()
			f.t.Fatalf("the join did not take the invite: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
	change()
	f.r.chatMu.Unlock()
	err := <-done
	got, invErr := f.s.Invite(f.ctx, inv.Code)
	requireOK(f.t, invErr)
	return got, rec, err
}

func TestRevokedWhileJoining(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		anonymous    bool
		revoke       func(t *testing.T, f *fixture, id auth.Identity)
	}{
		{"logout", "session", false, func(t *testing.T, f *fixture, id auth.Identity) {
			requireOK(t, f.s.DeleteSession(f.ctx, id.SessionHash))
			f.h.EndSessions(0, id.SessionHash)
		}},
		{"account ban", "banned", false, func(t *testing.T, f *fixture, id auth.Identity) {
			f.permission(id, store.Permission{Banned: true})
			f.h.PermissionsChanged(f.ctx, f.r.Name, id.User.ID)
		}},
		{"account deleted", "session", false, func(t *testing.T, f *fixture, id auth.Identity) {
			requireOK(t, f.s.DeleteUser(f.ctx, id.User.ID))
			f.h.UserChanged(f.ctx, id.User.ID)
		}},
		{"anonymous ban by IP", "banned", true, func(t *testing.T, f *fixture, id auth.Identity) {
			requireOK(t, f.r.Ban(f.ctx, "a:neighbour", nil))
		}},
		{"room removed", "not_found", true, func(t *testing.T, f *fixture, id auth.Identity) {
			f.r.removeCancel()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, store.RoomSettings{})
			id := auth.Identity{AnonID: "joining", IP: "203.0.113.7"}
			if tc.anonymous {
				f.join(auth.Identity{AnonID: "neighbour", IP: id.IP})
			} else {
				id = f.user("alice")
				id.SessionHash = []byte("session")
				requireOK(t, f.s.CreateSession(f.ctx, id.SessionHash, id.User.ID))
			}
			inv, rec, err := f.joinDuring(id, func() { tc.revoke(t, f, id) })
			var denied *DeniedError
			if !errors.As(err, &denied) {
				t.Fatalf("Join: %v, want DeniedError", err)
			}
			requireEqual(t, denied.Denial.Reason, tc.reason)
			requireEqual(t, len(rec.snapshot()), 0)
			requireEqual(t, inv.Uses, 0)
		})
	}
}

func TestRightTakenWhileJoining(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	f.permission(id, store.Permission{Remote: true, Upload: true})
	inv, rec, err := f.joinDuring(id, func() {
		f.permission(id, store.Permission{Upload: true})
		f.h.PermissionsChanged(f.ctx, f.r.Name, id.User.ID)
	})
	requireOK(t, err)
	requireEqual(t, rec.wait(t, "welcome").(welcomeMsg).Rights, rights.Rights{Upload: true})
	requireEqual(t, inv.Uses, 1) // read twice, used once
}

// Changes made at once end with what the database says.
func TestConcurrentPermissionChanges(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	c, _ := f.join(id)
	for range 50 {
		var wg sync.WaitGroup
		for i := range 4 {
			wg.Go(func() {
				p := store.Permission{Room: f.r.Name, UserID: id.User.ID, Remote: i%2 == 0}
				if err := f.s.SavePermission(f.ctx, p); err != nil {
					t.Error(err)
				}
				f.h.PermissionsChanged(f.ctx, f.r.Name, id.User.ID)
			})
		}
		wg.Wait()
		p, err := f.s.Permission(f.ctx, f.r.Name, id.User.ID)
		requireOK(t, err)
		f.r.mu.Lock()
		got := c.m.rights.Remote
		f.r.mu.Unlock()
		requireEqual(t, got, p.Remote)
	}
}

// A database that fails for a moment does not leave someone what was taken
// from them.
func TestChangeIsReadAgain(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := store.Open(ctx, path)
	requireOK(t, err)
	defer s.Close()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	requireOK(t, err)
	defer db.Close()
	nc, err := neko.NewClient("http://127.0.0.1:1", "secret", nil)
	requireOK(t, err)
	h := New(s, t.TempDir(), []RoomConfig{{Name: "main", Neko: nc}})
	r := h.Room("main")
	f := &fixture{t: t, ctx: ctx, s: s, h: h, r: r}
	id := f.user("alice")
	f.permission(id, store.Permission{Remote: true})
	rec := newRecording()
	c, err := r.Join(ctx, JoinRequest{Identity: id, Send: rec.send, Kill: rec.kill})
	requireOK(t, err)
	requireEqual(t, c.m.rights.Remote, true)

	f.permission(id, store.Permission{})
	_, err = db.Exec("ALTER TABLE room_permissions RENAME TO away")
	requireOK(t, err)
	if _, err := s.Permission(ctx, "main", id.User.ID); err == nil {
		t.Fatal("the database does not fail")
	}
	back := make(chan error, 1)
	time.AfterFunc(readRetry/2, func() {
		_, err := db.Exec("ALTER TABLE away RENAME TO room_permissions")
		back <- err
	})
	h.PermissionsChanged(ctx, "main", id.User.ID)
	requireOK(t, <-back)
	requireEqual(t, c.m.rights.Remote, false)
}

func TestChangeAppliesAfterHangup(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	id := f.user("alice")
	f.permission(id, store.Permission{Remote: true})
	c, _ := f.join(id)
	f.permission(id, store.Permission{})
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	f.h.PermissionsChanged(ctx, f.r.Name, id.User.ID)
	f.r.mu.Lock()
	defer f.r.mu.Unlock()
	requireEqual(t, c.m.rights.Remote, false)
}
