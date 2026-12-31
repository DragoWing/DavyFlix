// Package davyflixstreams knows which virtual titles have no streams, for the
// "Not available" label (DavyFlix fork).
//
// The catalog lists every title of the film database, also the ones no source
// offers. Only a listing at the provider tells them apart, and the library is
// never searched at large, so a title counts as unavailable only after somebody
// opened it (or its card was prepared), the provider answered without a stream,
// and a second search at least confirmAfter later said the same. An error, a
// timeout or an answer that only holds error entries never counts.
//
// A series is unavailable when seriesSample of its episodes are (or all, when it
// has fewer) and no episode has a stream. The server searches those extra
// episodes itself. Unavailable titles are searched again now and then, and the
// first listing with a stream removes the label at once.
package davyflixstreams

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// confirmAfter lies between the first empty answer and the search that
	// confirms it.
	confirmAfter = 10 * time.Minute
	// checkEvery bounds the server's own searches: one per tick.
	checkEvery = time.Minute
	// followEvery is how soon other processes see a change.
	followEvery  = 30 * time.Second
	checkTimeout = 45 * time.Second
	writeTimeout = 10 * time.Second
	// controlEvery is how long a listing with streams proves that the provider
	// works at all. Without that proof an empty answer confirms nothing.
	controlEvery = 6 * time.Hour
	seriesSample = 3
)

// Answer is what one provider listing said about a title.
type Answer int

const (
	// Unclear is a failed listing, or one that only holds error entries.
	Unclear Answer = iota
	Found
	None
)

// realFileSQL holds for a file of f that can play: a local one, or a stream an
// earlier listing stored. The other virtual files are placeholders per quality.
const realFileSQL = `f.missing_since IS NULL AND (f.file_path NOT LIKE 'virtual:%' OR f.file_path ~ '[?&]result=')`

// Tracker keeps the answers. Without a pool it does nothing.
type Tracker struct {
	mu          sync.RWMutex
	pool        *pgxpool.Pool
	unavailable map[string]struct{}
	// waiting holds the paths a listing with streams has to clear.
	waiting   map[string]struct{}
	lastFound time.Time
}

// Default is the tracker of this process.
var Default = &Tracker{}

// Unavailable reports whether the movie, episode or series has no streams.
func (t *Tracker) Unavailable(contentID string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.unavailable[contentID]
	return ok
}

type answerKey struct{}

// Listed records what a listing of virtualPath answered. It never blocks.
func (t *Tracker) Listed(ctx context.Context, virtualPath string, answer Answer) {
	if own, ok := ctx.Value(answerKey{}).(*Answer); ok {
		*own = answer
		return
	}
	if answer == Unclear {
		return
	}
	path, _, _ := strings.Cut(virtualPath, "?")
	t.mu.Lock()
	if answer == Found {
		t.lastFound = time.Now()
	}
	pool := t.pool
	_, waits := t.waiting[path]
	t.mu.Unlock()
	// The titles that have streams, nearly all, cost no database work.
	if pool == nil || waits == (answer == None) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
		defer cancel()
		write := t.noteEmpty
		if answer == Found {
			write = t.noteFound
		}
		if err := write(ctx, path); err != nil {
			slog.WarnContext(ctx, "davyflix: stream check not saved", "error", err)
		}
	}()
}

// Follow keeps the answers of this process current until ctx ends.
func (t *Tracker) Follow(ctx context.Context, pool *pgxpool.Pool) {
	t.use(pool)
	for {
		if err := t.reload(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "davyflix: stream checks not read", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(followEvery):
		}
	}
}

func (t *Tracker) use(pool *pgxpool.Pool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pool = pool
}

func (t *Tracker) reload(ctx context.Context) error {
	//nolint:rowserrcheck // pgx.CollectRows returns rows.Err
	rows, err := t.pool.Query(ctx, `SELECT c.content_id FROM davyflix_stream_checks c
		WHERE c.state = 'none' AND NOT EXISTS (
			SELECT 1 FROM media_files f WHERE `+realFileSQL+`
				AND ((c.series_id = '' AND f.content_id = c.content_id) OR (c.series_id <> '' AND f.episode_id = c.content_id)))
		UNION ALL
		SELECT s.series_id FROM (
			SELECT series_id, count(*) FILTER (WHERE state = 'none') AS without
			FROM davyflix_stream_checks WHERE series_id <> ''
			GROUP BY series_id HAVING bool_and(state <> 'found') AND bool_or(state = 'none')
		) s
		WHERE s.without >= LEAST($1, (`+airedEpisodesSQL("count(DISTINCT e.content_id)", "s.series_id")+`))
			AND NOT EXISTS (SELECT 1 FROM media_files f WHERE f.content_id = s.series_id AND `+realFileSQL+`)`, seriesSample)
	if err != nil {
		return fmt.Errorf("query unavailable titles: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("read unavailable titles: %w", err)
	}
	//nolint:rowserrcheck // pgx.CollectRows returns rows.Err
	rows, err = t.pool.Query(ctx, `SELECT DISTINCT virtual_path FROM davyflix_stream_checks WHERE state <> 'found'`)
	if err != nil {
		return fmt.Errorf("query waiting titles: %w", err)
	}
	paths, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("read waiting titles: %w", err)
	}
	unavailable, waiting := setOf(ids), setOf(paths)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unavailable, t.waiting = unavailable, waiting
	return nil
}

func setOf(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

// airedEpisodesSQL selects columns from the aired episodes of series that have a file.
func airedEpisodesSQL(columns, series string) string {
	return `SELECT ` + columns + ` FROM episodes e
		JOIN media_files f ON f.episode_id = e.content_id AND f.missing_since IS NULL
		WHERE e.series_id = ` + series + ` AND (e.air_date IS NULL OR e.air_date <= CURRENT_DATE)`
}

// noteEmpty queues the title of path for a confirming search, unless it already
// waits for one or a stream of it is stored.
func (t *Tracker) noteEmpty(ctx context.Context, path string) error {
	// The bounds are the paths that start with "<path>?"; these operators use
	// the pattern index whatever the database's collation is.
	if _, err := t.pool.Exec(ctx, `
		INSERT INTO davyflix_stream_checks AS c (content_id, series_id, virtual_path, first_empty_at, next_check_at)
		SELECT DISTINCT ON (title.id) title.id, title.series, $1, now(), now() + make_interval(secs => $2)
		FROM media_files m
		CROSS JOIN LATERAL (SELECT
			COALESCE(NULLIF(m.episode_id, ''), m.content_id) AS id,
			CASE WHEN COALESCE(m.episode_id, '') = '' THEN '' ELSE m.content_id END AS series) title
		WHERE (m.file_path = $1 OR (m.file_path ~>=~ ($1 || '?') AND m.file_path ~<~ ($1 || '@')))
			AND m.missing_since IS NULL AND title.id <> ''
			AND NOT EXISTS (SELECT 1 FROM media_files f WHERE `+realFileSQL+`
				AND ((title.series = '' AND f.content_id = title.id) OR (title.series <> '' AND f.episode_id = title.id)))
		ON CONFLICT (content_id) DO UPDATE
		SET state = 'queued', first_empty_at = now(), next_check_at = EXCLUDED.next_check_at, virtual_path = EXCLUDED.virtual_path
		WHERE c.state = 'found'`, path, confirmAfter.Seconds()); err != nil {
		return fmt.Errorf("queue stream check: %w", err)
	}
	return t.reload(ctx)
}

// noteFound records that the titles of path have streams.
func (t *Tracker) noteFound(ctx context.Context, path string) error {
	if _, err := t.pool.Exec(ctx, `UPDATE davyflix_stream_checks
		SET state = 'found', first_empty_at = NULL, next_check_at = NULL
		WHERE virtual_path = $1`, path); err != nil {
		return fmt.Errorf("save found streams: %w", err)
	}
	return t.reload(ctx)
}

// Lister lists the streams of a virtual path. The listing reports its answer
// through Listed.
type Lister func(ctx context.Context, virtualPath string) error

// Check confirms empty answers and looks for streams of unavailable titles, one
// search per tick, until ctx ends. enabled is asked before each search.
func (t *Tracker) Check(ctx context.Context, pool *pgxpool.Pool, list Lister, enabled func(context.Context) bool) {
	t.use(pool)
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !enabled(ctx) {
			continue
		}
		if err := t.checkNext(ctx, list); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "davyflix: stream check failed", "error", err)
		}
	}
}

func (t *Tracker) checkNext(ctx context.Context, list Lister) error {
	var id, series, path string
	var gone bool
	// Moving next_check_at ahead claims the title, and is the retry when the
	// provider gives no clear answer.
	err := t.pool.QueryRow(ctx, `UPDATE davyflix_stream_checks c SET next_check_at = now() + interval '1 hour'
		WHERE content_id = (
			SELECT content_id FROM davyflix_stream_checks WHERE next_check_at <= now()
			ORDER BY state = 'queued' DESC, next_check_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING content_id, series_id, virtual_path, NOT EXISTS (
			SELECT 1 FROM media_files f WHERE f.missing_since IS NULL
				AND (f.file_path = c.virtual_path OR (f.file_path ~>=~ (c.virtual_path || '?') AND f.file_path ~<~ (c.virtual_path || '@'))))`).
		Scan(&id, &series, &path, &gone)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("claim stream check: %w", err)
	}
	if gone {
		if _, err := t.pool.Exec(ctx, `DELETE FROM davyflix_stream_checks WHERE content_id = $1`, id); err != nil {
			return fmt.Errorf("drop stream check: %w", err)
		}
		return t.reload(ctx)
	}
	switch ask(ctx, list, path) {
	case Found:
		t.sawStreams()
		return t.noteFound(ctx, path)
	case None:
		if works, err := t.providerWorks(ctx, list); err != nil || !works {
			return err
		}
		return t.confirm(ctx, id, series)
	default:
		return nil
	}
}

// ask lists path and returns the answer, without recording it.
func ask(ctx context.Context, list Lister, path string) Answer {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	answer := Unclear
	if err := list(context.WithValue(ctx, answerKey{}, &answer), path); err != nil {
		return Unclear
	}
	return answer
}

func (t *Tracker) sawStreams() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastFound = time.Now()
}

// providerWorks reports whether the provider recently listed streams for any
// title; when none did, it asks for one that had them. A provider whose sources
// all fail can answer every title with an empty list.
func (t *Tracker) providerWorks(ctx context.Context, list Lister) (bool, error) {
	t.mu.RLock()
	last := t.lastFound
	t.mu.RUnlock()
	if time.Since(last) < controlEvery {
		return true, nil
	}
	var path string
	err := t.pool.QueryRow(ctx, `SELECT split_part(file_path, '?', 1) FROM media_files
		WHERE file_path LIKE 'virtual://%' AND file_path ~ '[?&]result=' AND missing_since IS NULL
		ORDER BY id DESC LIMIT 1`).Scan(&path)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("pick control title: %w", err)
	}
	if ask(ctx, list, path) != Found {
		return false, nil
	}
	t.sawStreams()
	return true, nil
}

// confirm records an empty answer of a check. The first one only starts the
// clock; one that comes confirmAfter later makes the title unavailable.
func (t *Tracker) confirm(ctx context.Context, id, series string) error {
	var confirmed bool
	if err := t.pool.QueryRow(ctx, `UPDATE davyflix_stream_checks SET
			first_empty_at = COALESCE(first_empty_at, now()),
			state = CASE WHEN first_empty_at <= now() - make_interval(secs => $2) THEN 'none' ELSE state END,
			next_check_at = now() + CASE
				WHEN first_empty_at IS NULL OR first_empty_at > now() - make_interval(secs => $2) THEN make_interval(secs => $2)
				WHEN first_empty_at > now() - interval '2 days' THEN interval '6 hours'
				WHEN first_empty_at > now() - interval '14 days' THEN interval '1 day'
				ELSE interval '7 days' END
		WHERE content_id = $1 RETURNING state = 'none'`, id, confirmAfter.Seconds()).Scan(&confirmed); err != nil {
		return fmt.Errorf("confirm stream check: %w", err)
	}
	if confirmed && series != "" {
		if err := t.sampleSeries(ctx, series); err != nil {
			return err
		}
	}
	return t.reload(ctx)
}

// sampleSeries queues the first and the last aired episode that was not
// searched yet, until seriesSample episodes are. One known stream ends it.
func (t *Tracker) sampleSeries(ctx context.Context, series string) error {
	episodes := airedEpisodesSQL(`DISTINCT ON (e.season_number, e.episode_number) e.content_id, e.season_number, e.episode_number,
			split_part(f.file_path, '?', 1) AS path`, "$1") + `
			AND f.file_path LIKE 'virtual://%'
			AND NOT EXISTS (SELECT 1 FROM davyflix_stream_checks c WHERE c.content_id = e.content_id)
		ORDER BY e.season_number, e.episode_number, f.id`
	if _, err := t.pool.Exec(ctx, `
		INSERT INTO davyflix_stream_checks (content_id, series_id, virtual_path, next_check_at)
		SELECT content_id, $1, path, now() FROM (
			SELECT *, row_number() OVER (ORDER BY season_number = 0, season_number, episode_number) AS first,
				row_number() OVER (ORDER BY season_number DESC, episode_number DESC) AS last
			FROM (`+episodes+`) candidates
		) ranked
		WHERE (first = 1 OR last = 1)
			AND (SELECT count(*) < $2 AND COALESCE(bool_and(state <> 'found'), true) FROM davyflix_stream_checks WHERE series_id = $1)
			AND NOT EXISTS (SELECT 1 FROM media_files f WHERE f.content_id = $1 AND `+realFileSQL+`)
		ON CONFLICT (content_id) DO NOTHING`, series, seriesSample); err != nil {
		return fmt.Errorf("queue episodes of series: %w", err)
	}
	return nil
}
