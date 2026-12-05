-- Sites, and whether anime are watched on them. A page in a room's Firefox
-- is matched to a show only on an anime site, or on a subdomain of one:
-- other videos have episode numbers too. On a site that is not one it is
-- left alone; on one nobody said anything about, the room asks. A site is
-- an anime site when someone says so, says a page on it is a show's, or
-- sets a show's address there; admins change the list. Hosts are in lower
-- case, without "www." (episode.Site); the most specific one counts.
CREATE TABLE watch_sites (
    host     TEXT PRIMARY KEY,
    anime    INTEGER NOT NULL DEFAULT 1,
    added_at INTEGER NOT NULL -- when it was said
) WITHOUT ROWID;

-- It starts with the sites of the addresses the watchlog knows.
WITH addresses(rest) AS (
    SELECT lower(substr(watch_url, instr(watch_url, '://') + 3)) FROM anime WHERE watch_url LIKE 'http%://%'
    UNION SELECT lower(substr(page_url, instr(page_url, '://') + 3)) FROM anime WHERE page_url LIKE 'http%://%'
), path(h) AS (
    SELECT CASE instr(rest, '/') WHEN 0 THEN rest ELSE substr(rest, 1, instr(rest, '/') - 1) END FROM addresses
), query(h) AS (
    SELECT CASE instr(h, '?') WHEN 0 THEN h ELSE substr(h, 1, instr(h, '?') - 1) END FROM path
), fragment(h) AS (
    SELECT CASE instr(h, '#') WHEN 0 THEN h ELSE substr(h, 1, instr(h, '#') - 1) END FROM query
), port(h) AS (
    SELECT CASE instr(h, ':') WHEN 0 THEN h ELSE substr(h, 1, instr(h, ':') - 1) END FROM fragment
), hosts(h) AS (
    SELECT CASE WHEN h LIKE 'www.%' THEN substr(h, 5) ELSE h END FROM port
)
INSERT OR IGNORE INTO watch_sites (host, added_at)
SELECT DISTINCT h, CAST(strftime('%s', 'now') AS INTEGER) FROM hosts
WHERE h LIKE '%.%' AND h NOT LIKE '%{%' AND h NOT LIKE '% %';
