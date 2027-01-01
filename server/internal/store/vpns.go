package store

import (
	"context"
	"database/sql"
	"errors"
)

// VPN is a WireGuard config rooms can be switched to (internal/vpn).
type VPN struct {
	ID        int64
	Name      string
	Config    string // as imported, with the private key: never sent to anyone
	Country   string // where its last test came out, like "SE"; "" if unknown
	CreatedAt int64
}

var ErrVPNExists = errors.New("a VPN of that name exists")

// VPNs lists all, by name.
func (s *Store) VPNs(ctx context.Context) ([]VPN, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, config, country, created_at FROM vpns ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []VPN
	for rows.Next() {
		var v VPN
		if err := rows.Scan(&v.ID, &v.Name, &v.Config, &v.Country, &v.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

func (s *Store) CreateVPN(ctx context.Context, v *VPN) error {
	v.CreatedAt = s.unix()
	res, err := s.db.ExecContext(ctx, "INSERT INTO vpns (name, config, country, created_at) VALUES (?, ?, ?, ?)", v.Name, v.Config, v.Country, v.CreatedAt)
	if isUniqueViolation(err) {
		return ErrVPNExists
	}
	if err != nil {
		return err
	}
	v.ID, err = res.LastInsertId()
	return err
}

func (s *Store) RenameVPN(ctx context.Context, id int64, name string) error {
	err := s.execOne(ctx, "UPDATE vpns SET name = ? WHERE id = ?", name, id)
	if isUniqueViolation(err) {
		return ErrVPNExists
	}
	return err
}

func (s *Store) SetVPNCountry(ctx context.Context, id int64, country string) error {
	return s.execOne(ctx, "UPDATE vpns SET country = ? WHERE id = ?", country, id)
}

// DeleteVPN deletes a VPN. Rooms still switched to it go out directly from
// then on: the caller makes sure that no room in use is.
func (s *Store) DeleteVPN(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM room_vpns WHERE vpn_id = ?", id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM vpns WHERE id = ?", id)
		return err
	})
}

// RoomVPNs is the VPN each room is switched to; rooms without one are not in
// it.
func (s *Store) RoomVPNs(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT room, vpn_id FROM room_vpns")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := map[string]int64{}
	for rows.Next() {
		var room string
		var id int64
		if err := rows.Scan(&room, &id); err != nil {
			return nil, err
		}
		list[room] = id
	}
	return list, rows.Err()
}

// SetRoomVPN remembers the VPN a room is switched to; 0 = none.
func (s *Store) SetRoomVPN(ctx context.Context, room string, id int64) error {
	query, args := "DELETE FROM room_vpns WHERE room = ?", []any{room}
	if id != 0 {
		query = "INSERT INTO room_vpns (room, vpn_id) VALUES (?, ?) ON CONFLICT (room) DO UPDATE SET vpn_id = excluded.vpn_id"
		args = append(args, id)
	}
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}
