package davyflixstreams

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// provider answers None for a path in empty, Unclear for one in broken, and
// Found otherwise.
type provider struct {
	tracker       *Tracker
	empty, broken []string
}

func (p *provider) list(ctx context.Context, path string) error {
	answer := Found
	for _, prefix := range p.empty {
		if strings.HasPrefix(path, prefix) {
			answer = None
		}
	}
	for _, prefix := range p.broken {
		if strings.HasPrefix(path, prefix) {
			answer = Unclear
		}
	}
	p.tracker.Listed(ctx, path, answer)
	return nil
}

//nolint:funlen // one database, one story: empty, confirmed, sampled, found again
func TestDavyFlixTitlesWithoutStreamsDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO media_folders (id, type, name) VALUES (1, 'mixed', 'Virtual');
		INSERT INTO media_items (content_id, type, title, sort_title) VALUES
			('film', 'movie', 'Film', 'film'), ('stored', 'movie', 'Stored', 'stored'),
			('dutch', 'series', 'Dutch', 'dutch'), ('partly', 'series', 'Partly', 'partly');
		INSERT INTO episodes (content_id, series_id, season_number, episode_number, title, air_date)
			SELECT s || '-' || n, s, 1, n, 'E', CASE WHEN n = 6 THEN CURRENT_DATE + 7 ELSE CURRENT_DATE - 30 END
			FROM unnest(ARRAY['dutch', 'partly']) s, generate_series(1, 6) n;
		INSERT INTO media_files (content_id, media_folder_id, file_path) VALUES
			('film', 1, 'virtual://movie/tt1?profile=1080p'), ('film', 1, 'virtual://movie/tt1?profile=4k'),
			('stored', 1, 'virtual://movie/tt2?profile=1080p&result=abc');
		INSERT INTO media_files (content_id, episode_id, media_folder_id, file_path)
			SELECT series_id, content_id, 1, 'virtual://series/' || series_id || '/1/' || episode_number || '?profile=1080p' FROM episodes`)

	tracker := &Tracker{}
	tracker.use(pool)
	p := &provider{tracker: tracker, empty: []string{"virtual://movie/tt1", "virtual://series/dutch", "virtual://series/partly/1/3"}}
	check := func() {
		t.Helper()
		exec(`UPDATE davyflix_stream_checks SET next_check_at = now() - interval '1 second' WHERE next_check_at IS NOT NULL`)
		if err := tracker.checkNext(ctx, p.list); err != nil {
			t.Fatal(err)
		}
	}
	later := func() {
		exec(`UPDATE davyflix_stream_checks SET first_empty_at = first_empty_at - interval '11 minutes'`)
	}
	expect := func(when, id string, want bool) {
		t.Helper()
		if got := tracker.Unavailable(id); got != want {
			t.Errorf("%s: %s unavailable = %v, want %v", when, id, got, want)
		}
	}
	empty := func(path string) {
		t.Helper()
		if err := tracker.noteEmpty(ctx, path); err != nil {
			t.Fatal(err)
		}
	}

	// A viewer's empty listing alone is no proof, nor is a second one at once.
	empty("virtual://movie/tt1")
	empty("virtual://movie/tt2")
	check()
	expect("too soon", "film", false)

	// An error entry and a provider that answers nothing at all prove nothing.
	later()
	p.broken = []string{"virtual://movie/tt1"}
	check()
	expect("error", "film", false)
	p.broken = nil
	tracker.lastFound = time.Time{}
	p.empty = append(p.empty, "virtual://movie/tt2")
	check()
	expect("provider down", "film", false)
	p.empty = p.empty[:3]
	check()
	expect("confirmed", "film", true)
	expect("a stored stream", "stored", false)

	// A viewer's listing with a stream takes the label away.
	if err := tracker.noteFound(ctx, "virtual://movie/tt1"); err != nil {
		t.Fatal(err)
	}
	expect("found", "film", false)

	// A series follows from three of its aired episodes, which the server searches itself.
	empty("virtual://series/dutch/1/2")
	empty("virtual://series/partly/1/3")
	for range 12 {
		later()
		check()
	}
	expect("episode", "dutch-2", true)
	expect("series", "dutch", true)
	expect("one missing episode", "partly-3", true)
	expect("series with streams", "partly", false)
	var unaired int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM davyflix_stream_checks WHERE content_id LIKE '%-6'`).Scan(&unaired); err != nil {
		t.Fatal(err)
	}
	if unaired != 0 {
		t.Error("an episode that has not aired was searched")
	}
}
