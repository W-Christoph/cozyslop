-- Everyone has a list of their own. A row here is a show on someone's list,
-- and how: planned, they want to watch it; new, they saw one episode of it
-- in a room and have not said whether they keep it; following; casual, they
-- watch along when they are there and nobody waits; hold; dropped. Until now
-- following was not stored: whoever has watched some of a show follows it.
-- changed_at is when the mode was set, for telling a list's stale shows.
CREATE TABLE watch_list (
    user_id    INTEGER NOT NULL,
    anime_id   INTEGER NOT NULL REFERENCES anime(id) ON DELETE CASCADE,
    mode       TEXT NOT NULL CHECK (mode IN ('planned', 'new', 'following', 'casual', 'hold', 'dropped')),
    changed_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, anime_id)
) WITHOUT ROWID;
CREATE INDEX watch_list_anime ON watch_list(anime_id);

INSERT INTO watch_list (user_id, anime_id, mode, changed_at)
SELECT w.user_id, w.anime_id, COALESCE(f.mode, 'following'), MAX(w.watched_at)
FROM watched_episodes w LEFT JOIN watch_follow f ON f.user_id = w.user_id AND f.anime_id = w.anime_id
GROUP BY w.user_id, w.anime_id;
INSERT INTO watch_list (user_id, anime_id, mode, changed_at)
SELECT f.user_id, f.anime_id, f.mode, a.added_at FROM watch_follow f JOIN anime a ON a.id = f.anime_id WHERE true
ON CONFLICT DO NOTHING;
DROP TABLE watch_follow;

-- Who someone watches a show with, and so waits for. auto: they watched it
-- together in a room, hits times; once is joining in, and twice in a row
-- watching it with them. missed counts the episodes since that they watched
-- without them. yes and no are picked by hand, and stay.
CREATE TABLE watch_with (
    user_id  INTEGER NOT NULL,
    anime_id INTEGER NOT NULL REFERENCES anime(id) ON DELETE CASCADE,
    other_id INTEGER NOT NULL,
    mode     TEXT NOT NULL CHECK (mode IN ('auto', 'yes', 'no')),
    hits     INTEGER NOT NULL DEFAULT 0,
    missed   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, anime_id, other_id)
) WITHOUT ROWID;
CREATE INDEX watch_with_anime ON watch_with(anime_id);

-- Filled from who was waited for until now: who follows a show, has watched
-- some of it and has not finished it.
WITH going AS (
    SELECT l.user_id, l.anime_id FROM watch_list l JOIN anime a ON a.id = l.anime_id
    WHERE l.mode = 'following' AND (SELECT MAX(episode) FROM watched_episodes w WHERE w.user_id = l.user_id AND w.anime_id = l.anime_id) < COALESCE(a.episodes, 100000)
)
INSERT INTO watch_with (user_id, anime_id, other_id, mode, hits)
SELECT me.user_id, me.anime_id, other.user_id, 'auto', 2 FROM going me JOIN going other ON other.anime_id = me.anime_id AND other.user_id != me.user_id;
