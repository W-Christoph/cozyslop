package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestUsersAndSessions(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	u := &User{Username: "Alice", PasswordHash: "x", Nickname: "Alice"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if u.Username != "alice" || u.ID == 0 {
		t.Fatalf("got %+v", u)
	}
	if err := s.CreateUser(ctx, &User{Username: "ALICE", PasswordHash: "x", Nickname: "a"}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate: %v", err)
	}

	token := []byte("hash")
	if err := s.CreateSession(ctx, token, u.ID); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.SessionUser(ctx, token)
	if err != nil || got.ID != u.ID {
		t.Fatalf("session user: %v %+v", err, got)
	}

	// Disabled accounts lose their sessions' validity.
	if err := s.UpdateFlags(ctx, u.ID, false, false, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionUser(ctx, token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled user session: %v", err)
	}
	s.UpdateFlags(ctx, u.ID, false, false, false)

	// Expiry.
	s.now = func() time.Time { return time.Now().Add(SessionTTL + time.Minute) }
	if _, _, err := s.SessionUser(ctx, token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session: %v", err)
	}
}

func TestSettingsDefaultsAndSave(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	set, err := s.Settings(ctx)
	if err != nil || set.Registration != "invite" || set.Message != "" {
		t.Fatalf("defaults: %v %+v", err, set)
	}
	if err := s.SaveSettings(ctx, Settings{Message: "hi", Registration: "open"}); err != nil {
		t.Fatal(err)
	}
	if set, _ := s.Settings(ctx); set.Message != "hi" || set.Registration != "open" || set.Watchlog {
		t.Fatalf("saved: %+v", set)
	}
}

func TestWatchlogSetting(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.SaveSettings(ctx, Settings{Registration: "invite", Watchlog: true}); err != nil {
		t.Fatal(err)
	}
	if set, _ := s.Settings(ctx); !set.Watchlog {
		t.Fatalf("saved: %+v", set)
	}
}

// A login that was checked against a password, or an account, that has
// changed meanwhile starts no session.
func TestCreateLoginSession(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	u := &User{Username: "alice", PasswordHash: "old", Nickname: "Alice"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLoginSession(ctx, []byte("first"), u); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.SessionUser(ctx, []byte("first")); err != nil || got.ID != u.ID {
		t.Fatalf("session user: %v %+v", err, got)
	}
	if err := s.UpdatePassword(ctx, u.ID, "new", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLoginSession(ctx, []byte("late"), u); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old password: %v", err)
	}
	u.PasswordHash = "new"
	if err := s.UpdateFlags(ctx, u.ID, false, false, true); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLoginSession(ctx, []byte("late"), u); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled: %v", err)
	}
}

// The password changes together with the end of the other sessions, or not.
func TestUpdatePasswordEndsSessions(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	u := &User{Username: "alice", PasswordHash: "old", Nickname: "Alice"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"mine", "other"} {
		if err := s.CreateSession(ctx, []byte(token), u.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER keep_sessions BEFORE DELETE ON sessions
	 BEGIN SELECT RAISE(ABORT, 'test session failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePassword(ctx, u.ID, "new", []byte("mine")); err == nil {
		t.Fatal("expected failure")
	}
	if got, err := s.UserByID(ctx, u.ID); err != nil || got.PasswordHash != "old" {
		t.Fatalf("password changed without ending sessions: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "DROP TRIGGER keep_sessions"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePassword(ctx, u.ID, "new", []byte("mine")); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.SessionUser(ctx, []byte("mine")); err != nil || got.PasswordHash != "new" {
		t.Fatalf("own session: %v", err)
	}
	if _, _, err := s.SessionUser(ctx, []byte("other")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other session: %v", err)
	}
}
