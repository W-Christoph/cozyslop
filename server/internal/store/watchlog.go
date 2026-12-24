package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// Watchlog is the watchlog's database: its own file beside the main one, so
// that a server without the watchlog (an older version too) runs on the
// main one unchanged. Accounts are the main database's, known here by id
// only; what is left of a deleted one is removed with DeleteUser.
type Watchlog struct {
	db  *sql.DB
	now func() time.Time
}

// OpenWatchlog opens (creating if needed) the watchlog's database at path
// and applies pending migrations. Use ":memory:" for tests.
func OpenWatchlog(ctx context.Context, path string) (*Watchlog, error) {
	db, err := open(path)
	if err != nil {
		return nil, err
	}
	if err := migrate(ctx, db, watchlogMigrations, "migrations/watchlog/*.sql"); err != nil {
		db.Close()
		return nil, err
	}
	return &Watchlog{db: db, now: time.Now}, nil
}

func (s *Watchlog) Close() error { return s.db.Close() }

// ProbeWrite is Store.ProbeWrite for the watchlog's database.
func (s *Watchlog) ProbeWrite(ctx context.Context) error { return probeWrite(ctx, s.db) }

// Snapshot writes a copy of the database to path, as Store.Snapshot does.
func (s *Watchlog) Snapshot(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

func (s *Watchlog) unix() int64 { return s.now().Unix() }

// Anime is a show on the watchlog, as AniList describes it.
type Anime struct {
	ID           int64  `json:"id"` // AniList media id
	Title        string `json:"title"`
	TitleEnglish string `json:"titleEnglish"`
	Episodes     *int   `json:"episodes"` // nil while unknown (still airing)
	CoverURL     string `json:"coverUrl"`
	AddedAt      int64  `json:"addedAt"`
	// WatchURL is where the show is watched: an episode's page with "{ep}"
	// for its number (SetWatchURL); "" if nobody knows. SaveAnime leaves it.
	WatchURL string `json:"watchUrl"`
	// PageURL is the page the latest episode played on in a room's Firefox,
	// and PageEpisode which one (SetPage); "" and 0 if none has. Sites whose
	// addresses do not say the episode have only this. SaveAnime leaves it.
	PageURL     string `json:"pageUrl"`
	PageEpisode int    `json:"pageEpisode"`
	// The next episode to air and when (unix seconds); nil while AniList
	// announces none.
	NextEpisode  *int   `json:"nextEpisode"`
	NextAiringAt *int64 `json:"nextAiringAt"`
}

// Progress is the episodes of a show an account has watched.
type Progress struct {
	UserID   int64  `json:"-"`
	Username string `json:"username"` // filled in by who knows the accounts
	AnimeID  int64  `json:"animeId"`
	// Watched is the episodes as ranges, in order: 1 to 4 and 6 is
	// [[1,4],[6,6]].
	Watched [][2]int `json:"watched"`
	// WatchedAt is when they watched one last (unix seconds).
	WatchedAt int64 `json:"watchedAt"`
}

// How a show is on someone's list.
const (
	FollowPlanned   = "planned"   // they want to watch it
	FollowNew       = "new"       // they saw one episode in a room, and have not said whether they keep it
	FollowFollowing = "following" // they are watching it
	FollowCasual    = "casual"    // they watch along when they are there; nobody waits
	FollowHold      = "hold"      // they had paused it; no longer to be chosen
	FollowDropped   = "dropped"   // they have stopped
)

// Follow is a show on an account's list.
type Follow struct {
	UserID    int64  `json:"-"`
	Username  string `json:"username"` // as in Progress
	AnimeID   int64  `json:"animeId"`
	Mode      string `json:"mode"`      // one of the above
	ChangedAt int64  `json:"changedAt"` // when the mode was set (unix seconds)
	Locked    bool   `json:"locked"`    // who they watch it with is fixed (SetWithLocked)
}

// How someone came to watch a show with another.
const (
	WithJoined = "joined" // they were along for the last episode, not (yet) for more: not waited for
	WithAuto   = "auto"   // they started it or watched several together in a room
	WithYes    = "yes"    // picked by hand
	WithNo     = "no"     // taken out by hand: not added by itself again
)

// withHits is how many episodes in a row two watch together before they
// watch the show with each other, unless they started it together: one who
// joins for an episode later holds nobody up. withMisses is how many in a row someone watches without the other, who
// has not seen them either, before they no longer do.
const (
	withHits   = 2
	withMisses = 3
)

// With is another account someone watches a show with.
type With struct {
	OtherID  int64  `json:"-"`
	Username string `json:"username"` // the other's
	AnimeID  int64  `json:"animeId"`
	Mode     string `json:"mode"`
}

// Entry is what an account watched of a show at one time.
type Entry struct {
	AnimeID   int64    `json:"animeId"`
	From      int      `json:"from"`
	To        int      `json:"to"`
	Count     int      `json:"count"`     // fewer than From to To if some between are not part of it
	WatchedAt int64    `json:"watchedAt"` // unix seconds
	InRoom    bool     `json:"inRoom"`    // a room noticed it; else it was ticked by hand
	WithIDs   []int64  `json:"-"`
	With      []string `json:"with"` // who watched it along
}

const animeColumns = "id, title, title_english, episodes, cover_url, added_at, watch_url, page_url, page_episode, next_episode, next_airing_at"

func scanAnime(row interface{ Scan(...any) error }) (*Anime, error) {
	var a Anime
	var episodes, next, airing sql.NullInt64
	err := row.Scan(&a.ID, &a.Title, &a.TitleEnglish, &episodes, &a.CoverURL, &a.AddedAt, &a.WatchURL, &a.PageURL, &a.PageEpisode, &next, &airing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if episodes.Valid {
		n := int(episodes.Int64)
		a.Episodes = &n
	}
	if next.Valid && airing.Valid {
		n := int(next.Int64)
		a.NextEpisode, a.NextAiringAt = &n, &airing.Int64
	}
	return &a, err
}

// SaveAnime adds a show, or updates what AniList says about it. AddedAt,
// WatchURL and the page are filled in.
func (s *Watchlog) SaveAnime(ctx context.Context, a *Anime) error {
	return s.db.QueryRowContext(ctx,
		`INSERT INTO anime (id, title, title_english, episodes, cover_url, added_at, next_episode, next_airing_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET title = excluded.title, title_english = excluded.title_english,
		   episodes = excluded.episodes, cover_url = excluded.cover_url,
		   next_episode = excluded.next_episode, next_airing_at = excluded.next_airing_at
		 RETURNING added_at, watch_url, page_url, page_episode`,
		a.ID, a.Title, a.TitleEnglish, a.Episodes, a.CoverURL, s.unix(), a.NextEpisode, a.NextAiringAt).Scan(&a.AddedAt, &a.WatchURL, &a.PageURL, &a.PageEpisode)
}

// SetWatchURL says where a show is watched: an episode's page with "{ep}"
// for its number, or "" for nowhere known. ErrNotFound if the show is not
// on the watchlog.
func (s *Watchlog) SetWatchURL(ctx context.Context, id int64, url string) error {
	return execOne(ctx, s.db, "UPDATE anime SET watch_url = ? WHERE id = ?", url, id)
}

// SetPage says which page episode n of a show played on last. ErrNotFound
// if the show is not on the watchlog.
func (s *Watchlog) SetPage(ctx context.Context, id int64, url string, n int) error {
	return execOne(ctx, s.db, "UPDATE anime SET page_url = ?, page_episode = ? WHERE id = ?", url, n, id)
}

// Site is a site said to be one anime are watched on, or not: a page of a
// room's Firefox is matched to a show only on one that is
// (migrations/watchlog/0007_sites.sql).
type Site struct {
	Host    string `json:"host"` // as episode.Site writes it
	Anime   bool   `json:"anime"`
	AddedAt int64  `json:"addedAt"` // when it was said
}

// ListSites returns the sites said to be anime sites or not, by host.
func (s *Watchlog) ListSites(ctx context.Context) ([]Site, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT host, anime, added_at FROM watch_sites ORDER BY host")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Site{}
	for rows.Next() {
		var site Site
		if err := rows.Scan(&site.Host, &site.Anime, &site.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, site)
	}
	return out, rows.Err()
}

// SetSite says whether a site is an anime site. An anime site said to be
// one again stays as it was.
func (s *Watchlog) SetSite(ctx context.Context, host string, anime bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO watch_sites (host, anime, added_at) VALUES (?, ?, ?)
		ON CONFLICT (host) DO UPDATE SET anime = excluded.anime, added_at = excluded.added_at WHERE anime != excluded.anime`,
		host, anime, s.unix())
	return err
}

// DeleteSite takes a site off the list. ErrNotFound if it is not on it.
func (s *Watchlog) DeleteSite(ctx context.Context, host string) error {
	return execOne(ctx, s.db, "DELETE FROM watch_sites WHERE host = ?", host)
}

// SiteAnime says whether a host is an anime site (anime), as said of it or
// of the site it is a subdomain of, the most specific one: "eu.site.example"
// is one with "site.example". known is false if nothing was said of either.
func (s *Watchlog) SiteAnime(ctx context.Context, host string) (anime, known bool, err error) {
	hosts := []any{host}
	for rest := host; ; {
		_, after, ok := strings.Cut(rest, ".")
		if !ok || !strings.Contains(after, ".") {
			break
		}
		hosts = append(hosts, after)
		rest = after
	}
	err = s.db.QueryRowContext(ctx, "SELECT anime FROM watch_sites WHERE host IN (?"+strings.Repeat(", ?", len(hosts)-1)+") ORDER BY length(host) DESC LIMIT 1", hosts...).Scan(&anime)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return anime, err == nil, err
}

// AiringAnime returns the shows AniList may have news of: those whose
// length is not known, or that have an episode still to air.
func (s *Watchlog) AiringAnime(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM anime WHERE episodes IS NULL OR next_episode IS NOT NULL ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Watchlog) Anime(ctx context.Context, id int64) (*Anime, error) {
	return scanAnime(s.db.QueryRowContext(ctx, "SELECT "+animeColumns+" FROM anime WHERE id = ?", id))
}

// ListAnime returns the shows on the watchlog, by title.
func (s *Watchlog) ListAnime(ctx context.Context) ([]*Anime, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+animeColumns+" FROM anime ORDER BY title COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Anime{}
	for rows.Next() {
		a, err := scanAnime(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAnime removes a show with everyone's progress and its aliases.
func (s *Watchlog) DeleteAnime(ctx context.Context, id int64) error {
	return execOne(ctx, s.db, "DELETE FROM anime WHERE id = ?", id)
}

// AnimeByAlias returns the show a file name's title was matched to before.
func (s *Watchlog) AnimeByAlias(ctx context.Context, alias string) (*Anime, error) {
	return scanAnime(s.db.QueryRowContext(ctx,
		"SELECT "+animeColumns+" FROM anime WHERE id = (SELECT anime_id FROM anime_aliases WHERE alias = ?)", alias))
}

// SaveAlias remembers that a file name's title means the show animeID.
func (s *Watchlog) SaveAlias(ctx context.Context, alias string, animeID int64) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO anime_aliases (alias, anime_id) VALUES (?, ?) ON CONFLICT (alias) DO UPDATE SET anime_id = excluded.anime_id",
		alias, animeID)
	return err
}

// Alias is a name that means a show: the title part of a file's or a
// page's name, normalised.
type Alias struct {
	Alias   string `json:"alias"`
	AnimeID int64  `json:"animeId"`
}

// ListAliases returns the names matched to shows, by show and name.
func (s *Watchlog) ListAliases(ctx context.Context) ([]Alias, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT alias, anime_id FROM anime_aliases ORDER BY anime_id, alias")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alias{}
	for rows.Next() {
		var a Alias
		if err := rows.Scan(&a.Alias, &a.AnimeID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAlias forgets which show a name means. ErrNotFound if it meant none.
func (s *Watchlog) DeleteAlias(ctx context.Context, alias string) error {
	return execOne(ctx, s.db, "DELETE FROM anime_aliases WHERE alias = ?", alias)
}

// ListProgress returns what everyone has watched, by show and account.
func (s *Watchlog) ListProgress(ctx context.Context) ([]Progress, error) {
	return s.progress(ctx, "")
}

// Watched returns the episodes of a show an account has watched, as
// ranges; none if nothing.
func (s *Watchlog) Watched(ctx context.Context, userID, animeID int64) ([][2]int, error) {
	list, err := s.progress(ctx, "WHERE w.user_id = ? AND w.anime_id = ?", userID, animeID)
	if err != nil || len(list) == 0 {
		return [][2]int{}, err
	}
	return list[0].Watched, nil
}

func (s *Watchlog) progress(ctx context.Context, where string, args ...any) ([]Progress, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT w.user_id, w.anime_id, w.episode, w.watched_at
		 FROM watched_episodes w `+where+` ORDER BY w.anime_id, w.user_id, w.episode`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Progress{}
	for rows.Next() {
		var p Progress
		var episode int
		var at int64
		if err := rows.Scan(&p.UserID, &p.AnimeID, &episode, &at); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].UserID != p.UserID || out[n-1].AnimeID != p.AnimeID {
			out = append(out, p)
		}
		// Episodes come in order: the next one lengthens the last range.
		last := &out[len(out)-1]
		last.WatchedAt = max(last.WatchedAt, at)
		if n := len(last.Watched); n > 0 && last.Watched[n-1][1] == episode-1 {
			last.Watched[n-1][1] = episode
		} else {
			last.Watched = append(last.Watched, [2]int{episode, episode})
		}
	}
	return out, rows.Err()
}

// SetWatched marks the episodes from first to last of a show as watched
// by an account, or as not. What is watched is on its list. ErrNotFound if
// the show is not on the watchlog.
func (s *Watchlog) SetWatched(ctx context.Context, userID, animeID int64, first, last int, watched bool, source string) error {
	if !watched {
		_, err := s.db.ExecContext(ctx,
			"DELETE FROM watched_episodes WHERE user_id = ? AND anime_id = ? AND episode BETWEEN ? AND ?", userID, animeID, first, last)
		return err
	}
	now := s.unix()
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		before, err := lastWatched(ctx, tx, userID, animeID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`WITH RECURSIVE numbers(n) AS (SELECT ? UNION ALL SELECT n + 1 FROM numbers WHERE n < ?)
			 INSERT INTO watched_episodes (user_id, anime_id, episode, source, watched_at)
			 SELECT ?, ?, n, ?, ? FROM numbers WHERE true
			 ON CONFLICT (user_id, anime_id, episode) DO NOTHING`,
			first, last, userID, animeID, source, now)
		if isForeignKeyViolation(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := listWatched(ctx, tx, userID, animeID, FollowFollowing, now); err != nil {
			return err
		}
		if last <= before {
			return nil
		}
		return missWith(ctx, tx, userID, animeID, last, nil)
	})
}

// MarkWatched records that the accounts watched an episode of a show in a
// room. What they had watched before stays as it is, but for when: seeing
// an episode again is watching the show. Who gets on with the show was along
// with the others (With). ErrNotFound if the show is not on the
// watchlog.
func (s *Watchlog) MarkWatched(ctx context.Context, userIDs []int64, animeID int64, episode int) error {
	now := s.unix()
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		before := make(map[int64]int, len(userIDs))
		for _, id := range userIDs {
			last, err := lastWatched(ctx, tx, id, animeID)
			if err != nil {
				return err
			}
			before[id] = last
			_, err = tx.ExecContext(ctx,
				`INSERT INTO watched_episodes (user_id, anime_id, episode, source, watched_at) VALUES (?, ?, ?, 'auto', ?)
				 ON CONFLICT (user_id, anime_id, episode) DO UPDATE SET source = 'auto', watched_at = excluded.watched_at`,
				id, animeID, episode, now)
			if isForeignKeyViolation(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if err := listWatched(ctx, tx, id, animeID, FollowNew, now); err != nil {
				return err
			}
		}
		for _, id := range userIDs {
			// Seeing an episode again along with someone who is only
			// getting there is not watching the show with them.
			if episode <= before[id] {
				continue
			}
			var locked bool
			if err := tx.QueryRowContext(ctx, "SELECT with_locked FROM watch_list WHERE user_id = ? AND anime_id = ?", id, animeID).Scan(&locked); err != nil {
				return err
			}
			if locked {
				continue
			}
			for _, other := range userIDs {
				if other == id {
					continue
				}
				hits := 1
				if before[id] == 0 && before[other] == 0 {
					hits = withHits // they start it together
				}
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO watch_with (user_id, anime_id, other_id, mode, hits) VALUES (?, ?, ?, 'auto', ?)
					 ON CONFLICT (user_id, anime_id, other_id) DO UPDATE SET hits = hits + excluded.hits, missed = 0`, id, animeID, other, hits); err != nil {
					return err
				}
			}
			if err := missWith(ctx, tx, id, animeID, episode, userIDs); err != nil {
				return err
			}
		}
		return nil
	})
}

// lastWatched is the last episode of a show an account has watched; 0 if
// none.
func lastWatched(ctx context.Context, tx *sql.Tx, userID, animeID int64) (last int, err error) {
	err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(episode), 0) FROM watched_episodes WHERE user_id = ? AND anime_id = ?", userID, animeID).Scan(&last)
	return last, err
}

// listWatched puts a show an account has just watched some of on its list,
// as mode. One that was planned or left alone is followed (again), and so is a
// new one with its second episode, or ticked by hand (mode following).
func listWatched(ctx context.Context, tx *sql.Tx, userID, animeID int64, mode string, now int64) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO watch_list (user_id, anime_id, mode, changed_at) VALUES (?1, ?2, ?3, ?4)
		 ON CONFLICT (user_id, anime_id) DO UPDATE SET mode = 'following', changed_at = excluded.changed_at
		 WHERE mode IN ('planned', 'hold') OR mode = 'new' AND (excluded.mode = 'following'
		   OR (SELECT COUNT(*) FROM watched_episodes WHERE user_id = ?1 AND anime_id = ?2) > 1)`,
		userID, animeID, mode, now)
	return err
}

// missWith counts an episode an account watched without those it watches
// the show with, for who has not seen it either and is not among present;
// after withMisses in a row it no longer watches it with them, and with who
// only joined for one at once. Those picked
// by hand stay.
func missWith(ctx context.Context, tx *sql.Tx, userID, animeID int64, episode int, present []int64) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT other_id FROM watch_with WHERE user_id = ? AND anime_id = ? AND mode = 'auto'
		 AND NOT EXISTS (SELECT 1 FROM watch_list l WHERE l.user_id = watch_with.user_id AND l.anime_id = watch_with.anime_id AND l.with_locked)
		 AND COALESCE((SELECT MAX(episode) FROM watched_episodes w WHERE w.user_id = other_id AND w.anime_id = watch_with.anime_id), 0) < ?`,
		userID, animeID, episode)
	if err != nil {
		return err
	}
	defer rows.Close()
	var missing []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if !slices.Contains(present, id) {
			missing = append(missing, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range missing {
		if _, err := tx.ExecContext(ctx, "UPDATE watch_with SET missed = missed + 1 WHERE user_id = ? AND anime_id = ? AND other_id = ?", userID, animeID, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM watch_with WHERE user_id = ? AND anime_id = ? AND mode = 'auto' AND (missed >= ? OR missed > 0 AND hits < ?)", userID, animeID, withMisses, withHits)
	return err
}

// SetFollow puts a show on an account's list as mode, one of the Follow
// modes. ErrNotFound if the show is not on the watchlog.
func (s *Watchlog) SetFollow(ctx context.Context, userID, animeID int64, mode string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO watch_list (user_id, anime_id, mode, changed_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (user_id, anime_id) DO UPDATE SET mode = excluded.mode, changed_at = excluded.changed_at`,
		userID, animeID, mode, s.unix())
	if isForeignKeyViolation(err) {
		return ErrNotFound
	}
	return err
}

// RemoveFromList takes a show off an account's list, with what it watched
// of it and who it watched it with.
func (s *Watchlog) RemoveFromList(ctx context.Context, userID, animeID int64) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, table := range []string{"watch_list", "watched_episodes", "watch_with"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id = ? AND anime_id = ?", userID, animeID); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListFollows returns the shows on everyone's lists.
func (s *Watchlog) ListFollows(ctx context.Context) ([]Follow, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT user_id, anime_id, mode, changed_at, with_locked FROM watch_list ORDER BY anime_id, user_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Follow{}
	for rows.Next() {
		var f Follow
		if err := rows.Scan(&f.UserID, &f.AnimeID, &f.Mode, &f.ChangedAt, &f.Locked); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetWith says by hand whether an account watches a show with another.
// ErrNotFound if the show is not on the watchlog.
func (s *Watchlog) SetWith(ctx context.Context, userID, animeID, otherID int64, with bool) error {
	mode := WithNo
	if with {
		mode = WithYes
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO watch_with (user_id, anime_id, other_id, mode) VALUES (?, ?, ?, ?)
		 ON CONFLICT (user_id, anime_id, other_id) DO UPDATE SET mode = excluded.mode, missed = 0`,
		userID, animeID, otherID, mode)
	if isForeignKeyViolation(err) {
		return ErrNotFound
	}
	return err
}

// SetWithLocked fixes who an account watches a show with, or lets it be
// found out by itself again. Fixed, who only joined for an episode is
// forgotten. ErrNotFound if the show is not on its list.
func (s *Watchlog) SetWithLocked(ctx context.Context, userID, animeID int64, locked bool) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE watch_list SET with_locked = ? WHERE user_id = ? AND anime_id = ?", locked, userID, animeID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if locked {
			_, err = tx.ExecContext(ctx, "DELETE FROM watch_with WHERE user_id = ? AND anime_id = ? AND mode = 'auto' AND hits < ?", userID, animeID, withHits)
		}
		return err
	})
}

// ListWith returns who an account watches its shows with, and who not by
// its own choice.
func (s *Watchlog) ListWith(ctx context.Context, userID int64) ([]With, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT anime_id, other_id, CASE WHEN mode = 'auto' AND hits < ? THEN 'joined' ELSE mode END FROM watch_with WHERE user_id = ? ORDER BY anime_id, other_id", withHits, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []With{}
	for rows.Next() {
		var w With
		if err := rows.Scan(&w.AnimeID, &w.OtherID, &w.Mode); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// History returns what an account watched before a time (unix seconds),
// latest first: the episodes of a show marked together are one entry. It is
// limit entries or a few more: all of the last one's second, since the next
// page is asked for by that time.
func (s *Watchlog) History(ctx context.Context, userID, before int64, limit int) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		`WITH entries AS (
		   SELECT anime_id, watched_at, source = 'auto', MIN(episode), MAX(episode), COUNT(*) FROM watched_episodes
		   WHERE user_id = ? AND watched_at < ? GROUP BY anime_id, watched_at, source)
		 SELECT * FROM entries
		 WHERE watched_at >= ifnull((SELECT watched_at FROM entries ORDER BY watched_at DESC LIMIT 1 OFFSET ?), 0)
		 ORDER BY watched_at DESC, anime_id`, userID, before, limit-1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.AnimeID, &e.WatchedAt, &e.InRoom, &e.From, &e.To, &e.Count); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if !out[i].InRoom {
			continue
		}
		if out[i].WithIDs, err = s.along(ctx, userID, out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// along is who else a room marked an entry for.
func (s *Watchlog) along(ctx context.Context, userID int64, e Entry) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT user_id FROM watched_episodes
		 WHERE anime_id = ? AND watched_at = ? AND source = 'auto' AND episode BETWEEN ? AND ? AND user_id != ? ORDER BY user_id`,
		e.AnimeID, e.WatchedAt, e.From, e.To, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// DeleteUser removes what a deleted account watched, its list and who
// watched with it.
func (s *Watchlog) DeleteUser(ctx context.Context, id int64) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, column := range []string{"watched_episodes WHERE user_id", "watch_list WHERE user_id", "watch_with WHERE user_id", "watch_with WHERE other_id"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+column+" = ?", id); err != nil {
				return err
			}
		}
		return nil
	})
}
