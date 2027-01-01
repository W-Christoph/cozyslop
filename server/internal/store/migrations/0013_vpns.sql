-- VPNs (WireGuard configs) a room's way to the internet can lead through
-- (docs/architecture.md, "VPN"). The config holds the private key.
CREATE TABLE vpns (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE,
    config TEXT NOT NULL,
    country TEXT NOT NULL DEFAULT '', -- where its last test came out, like SE
    created_at INTEGER NOT NULL
);
-- The VPN a room is switched to; a room without a row goes out directly. By
-- name, as the room's other settings.
CREATE TABLE room_vpns (
    room TEXT PRIMARY KEY,
    vpn_id INTEGER NOT NULL REFERENCES vpns(id)
);
