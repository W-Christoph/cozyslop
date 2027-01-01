package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
)

// VPN is a WireGuard config whose server, or servers, rooms can be switched to
// (internal/vpn).
type VPN struct {
	ID        int64
	Name      string
	Config    string // as imported, with the private key: never sent to anyone
	Country   string // where its last test came out, like "SE"; "" if unknown
	Provider  string // "mullvad": it leads to all servers on the provider's list
	CreatedAt int64
}

var ErrVPNExists = errors.New("a VPN of that name exists")

// VPNs lists all, by name.
func (s *Store) VPNs(ctx context.Context) ([]VPN, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, config, country, provider, created_at FROM vpns ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []VPN
	for rows.Next() {
		var v VPN
		if err := rows.Scan(&v.ID, &v.Name, &v.Config, &v.Country, &v.Provider, &v.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

func (s *Store) CreateVPN(ctx context.Context, v *VPN) error {
	v.CreatedAt = s.unix()
	res, err := s.db.ExecContext(ctx, "INSERT INTO vpns (name, config, country, provider, created_at) VALUES (?, ?, ?, ?, ?)", v.Name, v.Config, v.Country, v.Provider, v.CreatedAt)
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

// DeleteVPN deletes a VPN. Rooms still switched to one of its servers go out
// directly from then on: the caller makes sure that no room in use is.
func (s *Store) DeleteVPN(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		server := strconv.FormatInt(id, 10)
		for _, query := range []string{
			"DELETE FROM room_vpns WHERE choice = ?1 OR choice LIKE ?1 || '/%'",
			"DELETE FROM vpn_measured WHERE server = ?1 OR server LIKE ?1 || '/%'",
			"DELETE FROM vpns WHERE id = ?1",
		} {
			if _, err := tx.ExecContext(ctx, query, server); err != nil {
				return err
			}
		}
		return nil
	})
}

// RoomVPNs is the country or server each room is switched to; rooms without a
// VPN are not in it.
func (s *Store) RoomVPNs(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT room, choice FROM room_vpns")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := map[string]string{}
	for rows.Next() {
		var room, choice string
		if err := rows.Scan(&room, &choice); err != nil {
			return nil, err
		}
		list[room] = choice
	}
	return list, rows.Err()
}

// SetRoomVPN remembers what a room is switched to; "" = no VPN.
func (s *Store) SetRoomVPN(ctx context.Context, room, choice string) error {
	query, args := "DELETE FROM room_vpns WHERE room = ?", []any{room}
	if choice != "" {
		query = "INSERT INTO room_vpns (room, choice) VALUES (?, ?) ON CONFLICT (room) DO UPDATE SET choice = excluded.choice"
		args = append(args, choice)
	}
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}

// VPNList is a provider's list of servers as it was saved, and when (unix
// seconds); "" if it never was.
func (s *Store) VPNList(ctx context.Context, provider string) (servers string, at int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT servers, fetched_at FROM vpn_lists WHERE provider = ?", provider).Scan(&servers, &at)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return servers, at, err
}

func (s *Store) SaveVPNList(ctx context.Context, provider, servers string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO vpn_lists (provider, servers, fetched_at) VALUES (?, ?, ?)
		ON CONFLICT (provider) DO UPDATE SET servers = excluded.servers, fetched_at = excluded.fetched_at`, provider, servers, s.unix())
	return err
}

// VPNMeasured is how a VPN's server did when it was last measured; 0 = not
// known.
type VPNMeasured struct {
	Ping  int   // ms
	Speed int64 // bit/s
	At    int64 // unix seconds
}

// VPNMeasured lists them by server.
func (s *Store) VPNMeasured(ctx context.Context) (map[string]VPNMeasured, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT server, ping, speed, measured_at FROM vpn_measured")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := map[string]VPNMeasured{}
	for rows.Next() {
		var server string
		var m VPNMeasured
		if err := rows.Scan(&server, &m.Ping, &m.Speed, &m.At); err != nil {
			return nil, err
		}
		list[server] = m
	}
	return list, rows.Err()
}

func (s *Store) SaveVPNMeasured(ctx context.Context, list map[string]VPNMeasured) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for server, m := range list {
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO vpn_measured (server, ping, speed, measured_at) VALUES (?, ?, ?, ?)",
				server, m.Ping, m.Speed, m.At); err != nil {
				return err
			}
		}
		return nil
	})
}
