package davyflixlive

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/ratingsources"
)

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// maxCandidates bounds the movies and episodes one channel is laid out from,
// and maxCollectionTitles the titles read of one collection.
const (
	maxCandidates       = 50000
	maxCollectionTitles = 20000
)

// sources resolves the rule's series, collections and filter to title ids, in
// the order of its collections. limited is false when the rule names none of
// them, so the whole library is the source.
func (s *Service) sources(ctx context.Context, rule Rule) (ids []string, limited bool, err error) {
	var lists [][]string
	for _, id := range rule.SeriesIDs {
		lists = append(lists, []string{id})
	}
	for _, id := range rule.CollectionIDs {
		titles, err := s.collectionTitles(ctx, id)
		if err != nil {
			return nil, false, err
		}
		lists = append(lists, titles)
	}
	need := 1
	if rule.SourcesAll {
		need = len(lists)
	}
	in := map[string]int{}
	for _, list := range lists {
		seen := map[string]bool{}
		for _, id := range list {
			if seen[id] {
				continue
			}
			seen[id] = true
			// Listed once, when the last source it needs has it.
			if in[id]++; in[id] == need {
				ids = append(ids, id)
			}
		}
	}
	filter := rule.filter()
	if !filter.HasCompleteRule() {
		return ids, len(lists) > 0, nil
	}
	executor := &catalog.QueryExecutor{Pool: s.pool, Scope: filter.MediaScope}
	matched, err := executor.MatchTitleIDs(ctx, filter, catalog.AccessFilter{}, maxCandidates)
	if err != nil {
		return nil, false, fmt.Errorf("davyflixlive: run filter: %w", err)
	}
	if len(lists) == 0 {
		return matched, true, nil
	}
	keep := make(map[string]bool, len(matched))
	for _, id := range matched {
		keep[id] = true
	}
	return slices.DeleteFunc(ids, func(id string) bool { return !keep[id] }), true, nil
}

// collectionTitles lists the movies and series of a library collection: the
// stored members, or for a smart collection what its rules match now. A
// collection that was deleted has none.
func (s *Service) collectionTitles(ctx context.Context, id string) ([]string, error) {
	collection, err := s.collections.GetByID(ctx, id)
	if err != nil {
		// A deleted collection empties its part of the channel. Any other
		// failure must not: the timeline would lose its programme.
		var exists bool
		if qerr := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM library_collections WHERE id = $1)`, id).Scan(&exists); qerr == nil && !exists {
			return nil, nil
		}
		return nil, fmt.Errorf("davyflixlive: read collection: %w", err)
	}
	// No viewer: what a profile may watch is decided when it reads the guide.
	membership, err := catalog.ResolveLibraryCollectionMembership(collection, catalog.AccessFilter{}, ratingsources.Selection{})
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read collection rules: %w", err)
	}
	if membership.Live {
		if membership.OutOfScope {
			return nil, nil
		}
		executor := &catalog.QueryExecutor{Pool: s.pool, Scope: membership.Query.MediaScope}
		ids, err := executor.MatchTitleIDs(ctx, membership.Query, catalog.AccessFilter{}, maxCollectionTitles)
		if err != nil {
			return nil, fmt.Errorf("davyflixlive: read smart collection: %w", err)
		}
		return ids, nil
	}
	ids, _, err := s.collections.ListItemIDsPage(ctx, id, maxCollectionTitles, 0)
	return ids, err
}

// candidates lists what a rule plays: the released movies and aired episodes
// it selects that have a stream or file now. Specials play only when asked for.
func (s *Service) candidates(ctx context.Context, rule Rule) ([]candidate, error) {
	ids, limited, err := s.sources(ctx, rule)
	if err != nil || (limited && len(ids) == 0) {
		return nil, err
	}
	types := map[string][]string{MediaMovies: {typeMovie}, MediaSeries: {typeSeries}}[rule.Media]
	if types == nil {
		types = []string{typeMovie, typeSeries}
	}
	genres, libraries := rule.Genres, rule.LibraryIDs
	if len(genres) == 0 {
		genres = nil
	}
	if len(libraries) == 0 {
		libraries = nil
	}
	var seasonSeries []string
	var seasonNumbers []int
	for id, seasons := range rule.Seasons {
		for _, n := range seasons {
			seasonSeries, seasonNumbers = append(seasonSeries, id), append(seasonNumbers, n)
		}
	}
	// The length of a slot is the middle one of the title's probed streams:
	// one broken or cut stream does not decide it.
	const file = `
		CROSS JOIN LATERAL (
			SELECT count(*) AS files, min(mf.created_at) AS added,
				percentile_disc(0.5) WITHIN GROUP (ORDER BY mf.duration) FILTER (WHERE mf.duration >= 60) AS seconds
			FROM media_files mf
			WHERE %s AND mf.extra_id IS NULL AND mf.missing_since IS NULL
				AND COALESCE(mf.presentation_part_total, 0) <= 1
				AND ($7::int[] IS NULL OR mf.media_folder_id = ANY($7))
		) f`
	rows, err := s.pool.Query(ctx, `
		WITH titles AS (
			SELECT mi.content_id, mi.type, mi.title, mi.runtime, mi.release_date, mi.year
			FROM media_items mi
			WHERE mi.type = ANY($1::text[])
				AND (NOT $2::boolean OR mi.content_id = ANY($3::text[]))
				AND ($4::text[] IS NULL OR mi.genres && $4)
				AND ($5 = 0 OR mi.year >= $5) AND ($6 = 0 OR (mi.year > 0 AND mi.year <= $6))
				AND ($7::int[] IS NULL OR EXISTS (SELECT 1 FROM media_item_libraries l
					WHERE l.content_id = mi.content_id AND l.media_folder_id = ANY($7)))
		)
		SELECT t.content_id, t.content_id, t.title, '', false, 0, 0,
			COALESCE(t.release_date, CASE WHEN t.year BETWEEN 1 AND 9999 THEN make_date(t.year, 1, 1) END),
			f.added, COALESCE(f.seconds, 0), COALESCE(t.runtime, 0)
		FROM titles t`+fmt.Sprintf(file, "mf.content_id = t.content_id AND mf.episode_id IS NULL")+`
		WHERE t.type = 'movie' AND f.files > 0
		UNION ALL
		SELECT e.content_id, t.content_id, t.title, COALESCE(e.title, ''), true, e.season_number, e.episode_number,
			COALESCE(e.air_date, CASE WHEN t.year BETWEEN 1 AND 9999 THEN make_date(t.year, 1, 1) END),
			f.added, COALESCE(f.seconds, 0), COALESCE(NULLIF(e.runtime, 0), t.runtime, 0)
		FROM titles t
		JOIN episodes e ON e.series_id = t.content_id AND NOT e.unlisted
			AND CASE WHEN t.content_id = ANY($9::text[])
				THEN EXISTS (SELECT 1 FROM unnest($9::text[], $10::int[]) AS s (series, season) WHERE s.series = t.content_id AND s.season = e.season_number)
				ELSE e.season_number > 0 OR $11::boolean END
			AND ($12 = '' OR concat_ws(' ', e.title, e.overview) ~* $12)`+
		fmt.Sprintf(file, "mf.episode_id = e.content_id")+`
		WHERE t.type = 'series' AND f.files > 0
		LIMIT $8`,
		types, limited, ids, genres, rule.YearMin, rule.YearMax, libraries, maxCandidates,
		nonNil(seasonSeries), nonNil(seasonNumbers), rule.Specials, mentionPattern(rule.Mentions))
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read titles: %w", err)
	}
	defer rows.Close()
	position := make(map[string]int, len(ids))
	for i, id := range ids {
		position[id] = i
	}
	var out []candidate
	for rows.Next() {
		var (
			c                candidate
			aired            *time.Time
			seconds, runtime int64
		)
		if err := rows.Scan(&c.ContentID, &c.ItemID, &c.Title, &c.Subtitle, &c.Episode, &c.Season, &c.Number, &aired, &c.Added, &seconds, &runtime); err != nil {
			return nil, fmt.Errorf("davyflixlive: read title: %w", err)
		}
		if aired != nil {
			c.Aired = *aired
		}
		c.Position = position[c.ItemID]
		c.Duration = slotLength(seconds, runtime)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("davyflixlive: read titles: %w", err)
	}
	fillLengths(out)
	return out, nil
}

// mentionPattern matches a text with any of the words or phrases, whole and in
// any case; empty matches everything.
func mentionPattern(mentions []string) string {
	if len(mentions) == 0 {
		return ""
	}
	quoted := make([]string, len(mentions))
	for i, words := range mentions {
		quoted[i] = regexp.QuoteMeta(words)
	}
	return `(^|\W)(` + strings.Join(quoted, "|") + `)(\W|$)`
}

// slotLength is how long a title is on: its stream's probed length, or the
// catalog's runtime when no stream was probed yet, as is usual in a virtual
// library. A probe far from the runtime is a wrong stream (an error video, a
// sample), and the runtime is used.
func slotLength(probedSeconds, runtimeMinutes int64) time.Duration {
	probed, runtime := time.Duration(probedSeconds)*time.Second, time.Duration(runtimeMinutes)*time.Minute
	if runtime > 0 && (probed < runtime/2 || probed > 2*runtime) {
		return runtime
	}
	return probed
}

// fillLengths gives an episode without a length the middle length of its
// series' other episodes. A title still without one is not scheduled.
func fillLengths(all []candidate) {
	known := map[string][]time.Duration{}
	for _, c := range all {
		if c.Episode && c.Duration > 0 {
			known[c.ItemID] = append(known[c.ItemID], c.Duration)
		}
	}
	for _, lengths := range known {
		slices.Sort(lengths)
	}
	for i := range all {
		if c := &all[i]; c.Episode && c.Duration <= 0 {
			if lengths := known[c.ItemID]; len(lengths) > 0 {
				c.Duration = lengths[len(lengths)/2]
			}
		}
	}
}

// Preview is what a rule would play.
type Preview struct {
	Movies   int
	Series   int
	Episodes int
	Length   time.Duration
	// Titles are the first few titles, by name.
	Titles []string
	// Upcoming is how the channel would begin. It is a sample: a saved
	// channel draws its own order.
	Upcoming []Programme
}

const previewUpcoming = 8

// Preview says what a channel's rule selects and how it would begin, without
// saving anything. Only the rule and the order of c are read.
func (s *Service) Preview(ctx context.Context, c Channel) (Preview, error) {
	c.Name = CategoryName
	c, err := c.validate()
	if err != nil {
		return Preview{}, err
	}
	found, err := s.candidates(ctx, c.Rule)
	if err != nil {
		return Preview{}, err
	}
	var p Preview
	titles := map[string]string{}
	byID := make(map[string]candidate, len(found))
	for _, t := range found {
		if t.Duration < minimumPlaying {
			continue
		}
		if t.Episode {
			p.Episodes++
			if _, seen := titles[t.ItemID]; !seen {
				p.Series++
			}
		} else {
			p.Movies++
		}
		p.Length += t.Duration
		titles[t.ItemID] = t.Title
		byID[t.ContentID] = t
	}
	c.anchor = s.now().UTC().Truncate(5 * time.Minute)
	timeline, _ := rebuild(c, found, nil, c.anchor)
	for _, sl := range timeline[:min(len(timeline), previewUpcoming)] {
		t := byID[sl.ContentID]
		on := Programme{ContentID: t.ContentID, ItemID: t.ItemID, Title: t.Title, Start: sl.Start, End: sl.End}
		if t.Episode {
			on.Subtitle = episodeLabel(t.Season, t.Number, t.Subtitle)
		}
		p.Upcoming = append(p.Upcoming, on)
	}
	for _, title := range titles {
		p.Titles = append(p.Titles, title)
	}
	slices.Sort(p.Titles)
	p.Titles = p.Titles[:min(len(p.Titles), 12)]
	return p, nil
}

// Option is something a rule can name.
type Option struct {
	ID    string
	Name  string
	Count int
	// Seasons are a series' season numbers, 0 for its specials.
	Seasons []int
}

// Options are the genres, libraries and collections a rule can name.
type Options struct {
	Genres      []Option
	Libraries   []Option
	Collections []Option
}

// Options lists what the channel builder can choose from.
func (s *Service) Options(ctx context.Context) (Options, error) {
	var out Options
	for _, q := range []struct {
		dst *[]Option
		sql string
	}{
		{&out.Genres, `SELECT g, g, count(*)::int FROM media_items mi, unnest(mi.genres) g
			WHERE mi.type IN ('movie', 'series') AND g <> '' GROUP BY g ORDER BY count(*) DESC, g LIMIT 200`},
		{&out.Libraries, `SELECT f.id::text, f.name, (SELECT count(*)::int FROM media_item_libraries l WHERE l.media_folder_id = f.id)
			FROM media_folders f WHERE COALESCE(f.enabled, true) ORDER BY f.sort_order, f.name LIMIT 200`},
		{&out.Collections, `SELECT id, title, CASE WHEN collection_type = 'smart' THEN item_count_cached
				ELSE (SELECT count(*)::int FROM library_collection_items i WHERE i.collection_id = c.id) END
			FROM library_collections c ORDER BY lower(title), id LIMIT 1000`},
	} {
		list, err := s.readOptions(ctx, q.sql)
		if err != nil {
			return Options{}, err
		}
		*q.dst = list
	}
	return out, nil
}

// SearchSeries finds series for the channel builder: by name, or exactly the
// ones named by ids.
func (s *Service) SearchSeries(ctx context.Context, query string, ids []string) ([]Option, error) {
	const columns = `SELECT mi.content_id, mi.title || CASE WHEN mi.year > 0 THEN ' (' || mi.year || ')' ELSE '' END,
		(SELECT count(*)::int FROM episodes e WHERE e.series_id = mi.content_id AND e.season_number > 0),
		ARRAY(SELECT DISTINCT e.season_number FROM episodes e WHERE e.series_id = mi.content_id AND NOT e.unlisted ORDER BY 1) FROM media_items mi `
	if len(ids) > 0 {
		return s.readOptions(ctx, columns+`WHERE mi.type = 'series' AND mi.content_id = ANY($1::text[]) ORDER BY mi.sort_title`, ids)
	}
	return s.readOptions(ctx, columns+`WHERE mi.type = 'series'
		AND (strpos(lower(mi.title), lower($1)) > 0 OR strpos(lower(mi.original_title), lower($1)) > 0)
		ORDER BY strpos(lower(mi.title), lower($1)) = 1 DESC, mi.sort_title LIMIT 40`, query)
}

func (s *Service) readOptions(ctx context.Context, sql string, args ...any) ([]Option, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read options: %w", err)
	}
	defer rows.Close()
	out := []Option{}
	for rows.Next() {
		var o Option
		into := []any{&o.ID, &o.Name, &o.Count}
		if len(rows.FieldDescriptions()) > len(into) {
			into = append(into, &o.Seasons)
		}
		if err := rows.Scan(into...); err != nil {
			return nil, fmt.Errorf("davyflixlive: read option: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
