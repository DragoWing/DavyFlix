package davyflixlive

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

func liveDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(t.Context(), `
		TRUNCATE users, media_folders, media_items, episodes, davyflix_live_channels, people, library_collections CASCADE;
		INSERT INTO users (id, username, email, password_hash, role) VALUES (1, 'viewer', 'viewer@example.test', 'x', 'admin');
		INSERT INTO user_profiles (id, user_id, name, is_primary, is_child) VALUES
			('main', 1, 'Main', true, false), ('guest', 1, 'Guest', false, false), ('kid', 1, 'Kid', false, true);
		INSERT INTO media_folders (id, type, name) VALUES (7, 'series', 'Series'), (8, 'movies', 'Movies');
		INSERT INTO media_items (content_id, type, title, sort_title, year, genres, runtime, content_rating) VALUES
			('show', 'series', 'Show', 'show', 1999, '{Comedy}', 22, 'TV-14'),
			('film', 'movie', 'Film', 'film', 2001, '{Comedy,Drama}', 95, 'PG'),
			('gone', 'movie', 'Gone', 'gone', 2002, '{Comedy}', 95, 'PG');
		INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ('show', 7), ('film', 8), ('gone', 8);
		INSERT INTO episodes (content_id, series_id, season_number, episode_number, title) VALUES
			('show-1', 'show', 1, 1, 'One'), ('show-2', 'show', 1, 2, 'Two'), ('show-3', 'show', 1, 3, 'Not aired'),
			('show-0', 'show', 0, 1, 'Special');
		INSERT INTO media_files (media_folder_id, file_path, content_id, episode_id, container, duration) VALUES
			(7, 'virtual://series/1/1/1', 'show', 'show-1', 'virtual', 0),
			(7, 'virtual://series/1/1/2', 'show', 'show-2', 'virtual', 1500),
			(7, 'virtual://series/1/0/1', 'show', 'show-0', 'virtual', 1500),
			(8, 'virtual://movies/1', 'film', NULL, 'virtual', 0);
		UPDATE media_items SET studios = '{Acme}' WHERE content_id = 'show';
		INSERT INTO people (id, name) VALUES (900001, 'Ann Actor');
		INSERT INTO item_people (id, content_id, person_id, kind) VALUES (900001, 'film', 900001, 1);
		INSERT INTO library_collections (id, library_id, title, slug, collection_type) VALUES ('picks', 8, 'Picks', 'picks', 'manual');
		INSERT INTO library_collection_items (collection_id, media_item_id, position) VALUES ('picks', 'film', 0), ('picks', 'show', 1)`); err != nil {
		t.Fatal(err)
	}
	return pool
}

//nolint:gocyclo // one database, one story: make, watch, limit, change, delete
func TestDavyFlixLiveChannelsDB(t *testing.T) {
	pool := liveDB(t)
	ctx := t.Context()
	s := NewService(pool)

	preview, err := s.Preview(ctx, Channel{Rule: Rule{Genres: []string{"Comedy"}}})
	if err != nil || preview.Movies != 1 || preview.Series != 1 || preview.Episodes != 2 {
		t.Fatalf("preview = %+v, %v: a title without a stream, a special or an unaired episode must not count", preview, err)
	}

	if len(preview.Upcoming) != previewUpcoming || !strings.HasPrefix(preview.Upcoming[0].Title, "Show") && preview.Upcoming[0].Title != "Film" {
		t.Fatalf("upcoming = %+v", preview.Upcoming)
	}
	is := func(field string, value any) []catalog.QueryGroup {
		return []catalog.QueryGroup{{Match: "all", Rules: []catalog.QueryRule{{Field: field, Op: "is", Value: value}}}}
	}
	for name, tc := range map[string]struct {
		rule             Rule
		movies, episodes int
	}{
		"actor":            {Rule{Groups: is("actor", "Ann Actor")}, 1, 0},
		"studio":           {Rule{Groups: is("studio", "Acme")}, 0, 2},
		"decade":           {Rule{Groups: is("decade", 1990)}, 0, 2},
		"filter on source": {Rule{SeriesIDs: []string{"show"}, Groups: is("studio", "Other")}, 0, 0},
		"any source":       {Rule{SeriesIDs: []string{"show"}, CollectionIDs: []string{"picks"}}, 1, 2},
		"every source":     {Rule{SeriesIDs: []string{"show"}, CollectionIDs: []string{"picks"}, SourcesAll: true}, 0, 2},
		"seasons":          {Rule{SeriesIDs: []string{"show"}, Seasons: map[string][]int{"show": {0}}}, 0, 1},
		"specials":         {Rule{SeriesIDs: []string{"show"}, Specials: true}, 0, 3},
		"mentions":         {Rule{Genres: []string{"Comedy"}, Mentions: []string{"two"}}, 1, 1},
		"part of a word":   {Rule{SeriesIDs: []string{"show"}, Mentions: []string{"tw"}}, 0, 0},
	} {
		if got, err := s.Preview(ctx, Channel{Rule: tc.rule}); err != nil || got.Movies != tc.movies || got.Episodes != tc.episodes {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if got, err := s.Preview(ctx, Channel{Ordering: OrderCollection, Rule: Rule{CollectionIDs: []string{"picks"}}}); err != nil ||
		got.Upcoming[0].Title != "Film" || got.Upcoming[1].ContentID != "show-1" || got.Upcoming[2].ContentID != "show-2" {
		t.Errorf("collection order: %+v, %v", got, err)
	}
	// Nothing that differs per viewer, and never the whole library by accident.
	for _, rule := range []Rule{{Groups: is("watched", true)}, {Groups: is("studio", "")}, {Groups: is("nonsense", "x")}} {
		if _, err := s.Preview(ctx, Channel{Rule: rule}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v = %v", rule, err)
		}
	}

	open, err := s.Create(ctx, Channel{Name: "Comedy 24/7", Enabled: true, Rule: Rule{Genres: []string{"Comedy"}},
		Access: []ProfileAccess{{UserID: 1, ProfileID: "guest", Allowed: false}}})
	if err != nil || !IsChannelID(open.ID) || open.Number == 0 {
		t.Fatalf("create = %+v, %v", open, err)
	}
	closed, err := s.Create(ctx, Channel{Name: "Only the show", Enabled: true, AccessMode: AccessSelected,
		Rule: Rule{SeriesIDs: []string{"show"}}, Access: []ProfileAccess{{UserID: 1, ProfileID: "kid", Allowed: true}}})
	if err != nil || closed.Number == open.Number {
		t.Fatalf("create = %+v, %v", closed, err)
	}
	if _, err := s.Create(ctx, Channel{Name: "No rule"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a channel of the whole library = %v", err)
	}

	sees := func(profile string) (ids []string) {
		t.Helper()
		channels, err := s.VisibleChannels(ctx, Viewer{UserID: 1, ProfileID: profile})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range channels {
			ids = append(ids, c.ID)
		}
		return ids
	}
	if got := sees("main"); !slices.Equal(got, []string{open.ID}) {
		t.Fatalf("main sees %v", got)
	}
	if got := sees("guest"); len(got) != 0 {
		t.Fatalf("guest sees %v", got)
	}
	if got := sees("kid"); !slices.Equal(got, []string{closed.ID}) {
		t.Fatalf("kid sees %v", got)
	}

	// Tuning in gives the programme that is on, at its own start.
	main := Viewer{UserID: 1, ProfileID: "main"}
	air, err := s.OnAir(ctx, main, open.ID)
	if err != nil || air.Now == nil || air.Next == nil || air.Now.Start.After(air.ServerTime) || !air.Now.End.After(air.ServerTime) {
		t.Fatalf("on air = %+v, %v", air, err)
	}
	if _, err := s.OnAir(ctx, main, closed.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a channel main does not see = %v", err)
	}
	// Limits of the viewer hold inside a channel it may see.
	limited := main
	limited.Filter = catalog.AccessFilter{AllowedLibraryIDs: []int{8}}
	now := time.Now()
	guide, err := s.Guide(ctx, limited, []string{open.ID}, now, now.Add(24*time.Hour))
	if err != nil || len(guide[open.ID]) == 0 {
		t.Fatalf("guide = %v, %v", guide, err)
	}
	for _, p := range guide[open.ID] {
		if p.ContentID != "film" {
			t.Fatalf("a viewer without the series library sees %+v", p)
		}
	}

	// Building again changes nothing that was announced.
	before := slots(t, pool, open.ID)
	if n, err := s.BuildAll(ctx); err != nil || n != 2 {
		t.Fatalf("build all = %d, %v", n, err)
	}
	if after := slots(t, pool, open.ID); !slices.Equal(before, after[:len(before)]) {
		t.Fatal("an hourly build moved the programme")
	}

	// Access per profile, and what happens to a favorite of a deleted channel.
	if err := s.SetProfileAccess(ctx, 1, "guest", map[string]bool{open.ID: true, closed.ID: true}, []string{"x1"}); err != nil {
		t.Fatal(err)
	}
	if got := sees("guest"); len(got) != 2 {
		t.Fatalf("guest sees %v", got)
	}
	if hidden, err := s.HiddenGroups(ctx, 1, "guest"); err != nil || !hidden["x1"] || len(hidden) != 1 {
		t.Fatalf("hidden = %v, %v", hidden, err)
	}
	if err := s.SetProfileAccess(ctx, 1, "nobody", nil, nil); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("unknown profile = %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO iptv_favorites (user_id, profile_id, channel_id) VALUES (1, 'main', $1), (1, 'main', 'x7')`, open.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, open.ID); err != nil {
		t.Fatal(err)
	}
	var favorites []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(channel_id) FROM iptv_favorites`).Scan(&favorites); err != nil || !slices.Equal(favorites, []string{"x7"}) {
		t.Fatalf("favorites = %v, %v", favorites, err)
	}
}

func slots(t *testing.T, pool *pgxpool.Pool, channel string) []string {
	t.Helper()
	var out []string
	if err := pool.QueryRow(context.Background(), `SELECT array_agg(start_at::text || content_id ORDER BY start_at) FROM davyflix_live_slots WHERE channel_id = $1`, channel).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
