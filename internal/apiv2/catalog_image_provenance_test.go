package apiv2

import (
	"testing"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/ratingsources"
)

// An episode detail's poster is the episode's still. When its URL doesn't
// resolve, the still's ThumbHash is still served and must stay protected.
func TestV2EpisodeDetailPosterStaysAStillWithoutURL(t *testing.T) {
	detail := &catalogpkg.ItemDetail{ContentID: "episode:1", Type: "episode", Title: "Pilot", PosterThumbhash: "still-hash"}
	out := catalogItemDetailOf(detail, ratingsources.Selection{})
	if out.PosterIsEpisodeStill == nil || !*out.PosterIsEpisodeStill {
		t.Fatalf("poster_is_episode_still = %v with the still's ThumbHash served", out.PosterIsEpisodeStill)
	}
	if out.BackdropIsEpisodeStill == nil || *out.BackdropIsEpisodeStill {
		t.Fatalf("backdrop_is_episode_still = %v for the series backdrop", out.BackdropIsEpisodeStill)
	}
}

// Episode cards in Continue Watching and Next Up rows keep the episode still,
// and fall back to the season backdrop, then the series backdrop, only when
// the episode has no still. Other rows keep the backdrop the section chose.
func TestV2ContinueWatchingEpisodeCardBackdrop(t *testing.T) {
	still := handlers.SectionItemView{ContentID: "episode:1", Type: "episode", BackdropURL: "/still", BackdropThumbhash: "still-hash", BackdropIsEpisodeStill: new(true)}
	season := handlers.EpisodeParentArtworkView{SeasonBackdropURL: "/season", SeasonBackdropThumbhash: "season-hash"}
	series := handlers.EpisodeParentArtworkView{SeriesBackdropURL: "/series", SeriesBackdropThumbhash: "series-hash"}
	noStill := handlers.SectionItemView{ContentID: "episode:1", Type: "episode", BackdropURL: "/series-raw", BackdropThumbhash: "series-raw-hash", BackdropIsEpisodeStill: new(false)}
	both := season
	both.SeriesBackdropURL, both.SeriesBackdropThumbhash = series.SeriesBackdropURL, series.SeriesBackdropThumbhash
	for _, tc := range []struct {
		name, sectionType string
		card              handlers.SectionItemView
		parents           handlers.EpisodeParentArtworkView
		wantURL, wantHash string
		wantStill         bool
	}{
		{"continue watching keeps the still over season art", "continue_watching", still, both, "/still", "still-hash", true},
		{"next up keeps the still over series art", "next_up", still, series, "/still", "still-hash", true},
		{"continue watching without a still uses season art", "continue_watching", noStill, both, "/season", "season-hash", false},
		{"next up without a still uses series art", "next_up", noStill, series, "/series", "series-hash", false},
		{"no still and no parent art keeps the section's backdrop", "continue_watching", noStill, handlers.EpisodeParentArtworkView{}, "/series-raw", "series-raw-hash", false},
		{"recently added", "recently_added", still, both, "/still", "still-hash", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := tc.card
			card.ParentArtwork = tc.parents
			out := sectionOf(handlers.SectionView{SectionType: tc.sectionType, Items: []handlers.SectionItemView{card}}, ratingsources.Selection{}).Items[0]
			if out.BackdropURL != tc.wantURL || out.BackdropThumbhash != tc.wantHash {
				t.Errorf("backdrop = %q/%q, want %q/%q", out.BackdropURL, out.BackdropThumbhash, tc.wantURL, tc.wantHash)
			}
			if out.BackdropIsEpisodeStill == nil || *out.BackdropIsEpisodeStill != tc.wantStill {
				t.Errorf("backdrop_is_episode_still = %v, want %v", out.BackdropIsEpisodeStill, tc.wantStill)
			}
		})
	}
}
