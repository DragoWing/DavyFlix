package catalog

import (
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/userstore/pgstore"
)

// With new releases first, a virtual episode ranks by when it aired. An old
// series whose files a sync added today stays at its last-watched place, and an
// episode that just aired leads even when its arrival was never recorded as a
// release. Files on disk still rank by arrival.
func TestDavyFlixNextUpNewEpisodesFollowAirDateDB(t *testing.T) {
	f := newNextUpSpecialsFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	day := 24 * time.Hour

	seed := func(name string, watched, aired time.Time, arrived *time.Time, virtual bool) {
		t.Helper()
		series := f.prefix + "-" + name
		f.seedSeries(t, series, []nextUpTestEpisode{{1, 1, false}, {1, 2, false}}, []nextUpTestEpisode{{1, 1, false}}, watched)
		next := series + "-s01e02"
		f.exec(t, `UPDATE episodes SET air_date=$2 WHERE content_id=$1`, next, aired)
		if virtual {
			f.exec(t, `UPDATE media_files SET file_path='virtual://'||$1::text, container='virtual' WHERE episode_id=$1`, next)
		}
		if arrived != nil {
			f.exec(t, `INSERT INTO episode_availability (library_id,episode_id,series_id,season_number,episode_number,episode_key,available_at,released_at)
				VALUES ($1,$2,$3,1,2,1000002,$4,$4)`, f.folder, next, series, *arrived)
		}
	}
	synced, yesterday := now.Add(-time.Hour), now.Add(-day)
	seed("old-synced-today", now.Add(-40*day), now.Add(-3000*day), &synced, true)
	seed("aired-unrecorded", now.Add(-30*day), now.Add(-3*day), nil, true)
	seed("aired-recorded", now.Add(-20*day), now.Add(-2*day), &yesterday, true)
	seed("watched-lately", now.Add(-10*day), now.Add(-3000*day), nil, true)
	seed("disk-arrived-today", now.Add(-50*day), now.Add(-3000*day), &synced, false)

	repo := NewNextUpRepository(f.pool, pgstore.NewPostgresProvider(f.pool))
	results, err := repo.ListNextUp(t.Context(), NextUpQuery{UserID: f.userID, ProfileID: f.profileID, Limit: 20, RankByRelease: true})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(results))
	for _, res := range results {
		got = append(got, strings.TrimPrefix(res.SeriesID, f.prefix+"-"))
	}
	want := "disk-arrived-today aired-recorded aired-unrecorded watched-lately old-synced-today"
	if strings.Join(got, " ") != want {
		t.Fatalf("order = %v, want %s", got, want)
	}
}
