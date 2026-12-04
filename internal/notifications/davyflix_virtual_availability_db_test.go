package notifications

import (
	"testing"
)

// TestDavyFlixVirtualEpisodeReleasesFollowPlayableFileDB covers new-episode
// detection for a virtual library: an episode the addon lists before it airs
// (linked, no file) is not available yet, an aired episode whose virtual file
// is new becomes a release event, one whose file is older than the release
// window is recorded silently, and the unaired episode becomes a release when
// its file appears on a later pass.
func TestDavyFlixVirtualEpisodeReleasesFollowPlayableFileDB(t *testing.T) {
	pool := schemaDB(t, "davyflix_virtual_avail_")
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		CREATE TABLE media_folders (LIKE public.media_folders INCLUDING ALL);
		CREATE TABLE media_folder_paths (LIKE public.media_folder_paths INCLUDING ALL);
		CREATE TABLE media_files (LIKE public.media_files INCLUDING ALL);
		CREATE TABLE episodes (LIKE public.episodes INCLUDING ALL);
		CREATE TABLE episode_libraries (LIKE public.episode_libraries INCLUDING ALL);
		CREATE TABLE episode_availability (LIKE public.episode_availability INCLUDING ALL);
		CREATE TABLE release_events (LIKE public.release_events INCLUDING ALL);
		CREATE TABLE notification_library_seed_state (LIKE public.notification_library_seed_state INCLUDING ALL);
		CREATE TABLE notification_content_seed_state (LIKE public.notification_content_seed_state INCLUDING ALL)`); err != nil {
		t.Fatalf("create tables: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_folders (id, type, name) VALUES (7, 'series', 'Series');
		INSERT INTO media_folder_paths (media_folder_id, path) VALUES (7, 'virtual://series');
		INSERT INTO notification_library_seed_state (library_id) VALUES (7);
		INSERT INTO episodes (content_id, series_id, season_number, episode_number, title, air_date) VALUES
			('ep-1', 'series-x', 1, 1, 'Old', now() - interval '60 days'),
			('ep-2', 'series-x', 1, 2, 'New', now() - interval '1 day'),
			('ep-3', 'series-x', 1, 3, 'Next week', now() + interval '6 days');
		INSERT INTO episode_libraries (episode_id, media_folder_id, first_seen_at) VALUES
			('ep-1', 7, now() - interval '90 days'),
			('ep-2', 7, now() - interval '90 days'),
			('ep-3', 7, now() - interval '90 days');
		INSERT INTO media_files (media_folder_id, file_path, episode_id, container, created_at) VALUES
			(7, 'virtual://series/tmdb/1/1/1', 'ep-1', 'virtual', now() - interval '59 days'),
			(7, 'virtual://series/tmdb/1/1/2', 'ep-2', 'virtual', now() - interval '1 hour')`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	detector := NewAvailabilityDetector(NewReleaseRepository(pool))
	detector.RecordVirtualLibraries(ctx)

	type availability struct {
		released bool
	}
	readAvailability := func() map[string]availability {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT episode_id, released_at IS NOT NULL FROM episode_availability WHERE library_id = 7`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]availability{}
		for rows.Next() {
			var id string
			var released bool
			if err := rows.Scan(&id, &released); err != nil {
				t.Fatal(err)
			}
			out[id] = availability{released: released}
		}
		return out
	}
	readEvents := func() []string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT episode_id FROM release_events WHERE library_id = 7 ORDER BY episode_key`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			out = append(out, id)
		}
		return out
	}

	got := readAvailability()
	if len(got) != 2 || got["ep-1"].released || !got["ep-2"].released {
		t.Fatalf("availability after first pass = %+v, want ep-1 silent and ep-2 released, ep-3 absent", got)
	}
	if events := readEvents(); len(events) != 1 || events[0] != "ep-2" {
		t.Fatalf("release events after first pass = %v, want [ep-2]", events)
	}

	// ep-3 airs: the monitor creates its virtual file.
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_files (media_folder_id, file_path, episode_id, container)
		VALUES (7, 'virtual://series/tmdb/1/1/3', 'ep-3', 'virtual')`); err != nil {
		t.Fatal(err)
	}
	detector.RecordVirtualLibraries(ctx)
	if got := readAvailability(); !got["ep-3"].released {
		t.Fatalf("availability after ep-3 aired = %+v, want ep-3 released", got)
	}
	if events := readEvents(); len(events) != 2 || events[1] != "ep-3" {
		t.Fatalf("release events after ep-3 aired = %v, want [ep-2 ep-3]", events)
	}
}
