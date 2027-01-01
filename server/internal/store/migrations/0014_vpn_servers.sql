-- One Mullvad config leads to all of Mullvad's servers, so a room is switched
-- to a country or a server rather than to a config (docs/architecture.md, "VPN").
ALTER TABLE vpns ADD COLUMN provider TEXT NOT NULL DEFAULT ''; -- 'mullvad', or '' = the config's one server

-- A provider's public list of servers, as it was last loaded.
CREATE TABLE vpn_lists (
    provider TEXT PRIMARY KEY,
    servers TEXT NOT NULL, -- JSON
    fetched_at INTEGER NOT NULL
);
-- How servers did when last measured; 0 = not known.
CREATE TABLE vpn_measured (
    server TEXT PRIMARY KEY, -- as in room_vpns.choice
    ping INTEGER NOT NULL DEFAULT 0, -- ms
    speed INTEGER NOT NULL DEFAULT 0, -- bit/s
    measured_at INTEGER NOT NULL
);
-- choice: a country or city of a VPN service ("mullvad:SE",
-- "mullvad:SE/Gothenburg"), where a server is picked, or a server: the VPN's id
-- ("3"), with a provider the server's name too ("4/se-sto-wg-001").
CREATE TABLE room_vpns_new (
    room TEXT PRIMARY KEY,
    choice TEXT NOT NULL
);
INSERT INTO room_vpns_new (room, choice) SELECT room, CAST(vpn_id AS TEXT) FROM room_vpns;
DROP TABLE room_vpns;
ALTER TABLE room_vpns_new RENAME TO room_vpns;
