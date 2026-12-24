package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Session lifetime: expires this long after last use.
const (
	SessionTTL = 30 * 24 * time.Hour
	// Sliding the expiry is a write; do it at most this often per session.
	sessionTouchInterval = time.Hour
)

func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID int64) error {
	now := s.unix()
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at) VALUES (?, ?, ?, ?, ?)",
		tokenHash, userID, now, now+int64(SessionTTL.Seconds()), now)
	return err
}

// CreateLoginSession is CreateSession for an account as it was read when its
// login was checked. ErrNotFound if it was disabled or got a new password
// since: that ended its sessions, and this one must not come after.
func (s *Store) CreateLoginSession(ctx context.Context, tokenHash []byte, u *User) error {
	now := s.unix()
	return s.execOne(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at)
		 SELECT ?, id, ?, ?, ? FROM users WHERE id = ? AND password_hash = ? AND disabled = 0`,
		tokenHash, now, now+int64(SessionTTL.Seconds()), now, u.ID, u.PasswordHash)
}

// SessionUser returns the enabled user owning a valid session and slides
// the session's expiry, reporting whether it was extended.
func (s *Store) SessionUser(ctx context.Context, tokenHash []byte) (*User, bool, error) {
	u, lastSeen, err := s.sessionUser(ctx, tokenHash)
	if err != nil {
		return nil, false, err
	}
	now := s.unix()
	var extended bool
	if now-lastSeen >= int64(sessionTouchInterval.Seconds()) {
		res, err := s.db.ExecContext(ctx,
			"UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ? AND last_seen_at <= ? AND expires_at > ?",
			now, now+int64(SessionTTL.Seconds()), tokenHash, now-int64(sessionTouchInterval.Seconds()), now)
		if err != nil {
			return nil, false, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, false, err
		}
		extended = n > 0
	}
	return u, extended, nil
}

// SessionUserReadOnly is SessionUser without sliding the expiry: it only
// reads, so it answers while another connection holds the write lock.
func (s *Store) SessionUserReadOnly(ctx context.Context, tokenHash []byte) (*User, error) {
	u, _, err := s.sessionUser(ctx, tokenHash)
	return u, err
}

func (s *Store) sessionUser(ctx context.Context, tokenHash []byte) (*User, int64, error) {
	now := s.unix()
	var lastSeen int64
	row := s.db.QueryRowContext(ctx,
		`SELECT s.last_seen_at, `+prefixed("u.", userColumns)+`
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.expires_at > ? AND u.disabled = 0`, tokenHash, now)
	var u User
	err := row.Scan(&lastSeen, &u.ID, &u.Username, &u.PasswordHash, &u.Nickname, &u.NameColor,
		&u.Avatar, &u.Admin, &u.Verified, &u.Disabled, &u.CreatedAt, &u.WatchlogOff)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return &u, lastSeen, nil
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

// DeleteUserSessions logs a user out everywhere, optionally keeping one
// session (the one changing its password). Logins carried over from the old
// CozyCast go too.
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, keep []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return deleteUserSessions(ctx, tx, userID, keep)
	})
}

func deleteUserSessions(ctx context.Context, tx *sql.Tx, userID int64, keep []byte) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token_hash IS NOT ?", userID, keep); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM legacy_logins WHERE user_id = ?", userID)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", s.unix())
	return err
}

// prefixed qualifies a column list with a table alias: "a, b" -> "u.a, u.b".
func prefixed(prefix, columns string) string {
	cols := strings.Split(columns, ", ")
	for i, c := range cols {
		cols[i] = prefix + c
	}
	return strings.Join(cols, ", ")
}
