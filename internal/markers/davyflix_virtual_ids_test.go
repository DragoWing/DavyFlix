package markers

import (
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
)

// A virtual file's probe rewrites duration and size during the lookup; its
// marker identity must not change with them, while a local file's must.
func TestDavyFlixVirtualMarkerFileIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		stable bool
	}{
		{"virtual", "virtual://series/tt1844624/1/2", true},
		{"local", "/media/tv/ahs/s01e02.mkv", false},
	} {
		before := &models.MediaFile{ID: 7, EpisodeID: "ep", FilePath: tc.path, Duration: 3600}
		after := *before
		after.Duration, after.FileSize = 2520, 1<<30
		if got := virtualMarkerFileIdentity(before) == virtualMarkerFileIdentity(&after); got != tc.stable {
			t.Fatalf("%s: identity unchanged = %v, want %v", tc.name, got, tc.stable)
		}
	}
}

func TestDavyFlixVirtualEpisodeNumbering(t *testing.T) {
	for _, tc := range []struct {
		source string
		ids    ExternalIDs
		want   string
	}{
		{"", ExternalIDs{ImdbID: "tt1844624", TvdbID: "250487", TmdbID: "1413"}, "tvdb"},
		{"tmdb", ExternalIDs{TvdbID: "250487", TmdbID: "1413"}, "tmdb"},
		{"tmdb", ExternalIDs{TvdbID: "250487"}, "tvdb"},
		{"", ExternalIDs{ImdbID: "tt1844624"}, ""},
	} {
		if got := virtualEpisodeNumbering(tc.source, tc.ids); got != tc.want {
			t.Fatalf("virtualEpisodeNumbering(%q, %+v) = %q, want %q", tc.source, tc.ids, got, tc.want)
		}
	}
}
