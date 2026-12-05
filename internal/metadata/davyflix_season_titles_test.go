package metadata

import "testing"

func TestMergeSeasonTitleText(t *testing.T) {
	for _, tc := range []struct {
		name, target, source string
		fixed                bool
		mode                 MergeMode
		want                 string
	}{
		{"fill-empty takes a real name over a stand-in", "Season 1", "Murder House", false, MergeFillEmpty, "Murder House"},
		{"fill-empty keeps a real name", "Murder House", "Asylum", false, MergeFillEmpty, "Murder House"},
		{"replace keeps a real name over a stand-in", "Murder House", "Seizoen 1", false, MergeReplaceUnlocked, "Murder House"},
		{"replace takes another real name", "Murder House", "Moordhuis", false, MergeReplaceUnlocked, "Moordhuis"},
		{"a layout's fixed title replaces a name", "Murder House", "Season 1", true, MergeReplaceUnlocked, "Season 1"},
		{"a stand-in fills an empty title", "", "Season 1", false, MergeFillEmpty, "Season 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.target
			mergeSeasonTitleText(&got, tc.source, tc.fixed, 1, tc.mode)
			if got != tc.want {
				t.Fatalf("title = %q, want %q", got, tc.want)
			}
		})
	}
}

// American Horror Story numbered by TVDB ("Season 1") keeps TMDB's names
// for the seasons both providers number alike.
func TestMergeSeriesStructure_TakesOtherProvidersSeasonNames(t *testing.T) {
	tvdb := providerStructure{
		slug:    "tvdb",
		seasons: []SeasonResult{{SeasonNumber: 1, Title: "Season 1"}, {SeasonNumber: 2, Title: "Season 2"}},
		episodes: []EpisodeResult{
			structureEpisode(1, 1, "Pilot", map[string]string{"tvdb": "t1", "tmdb": "m1"}),
			structureEpisode(2, 1, "Welcome to Briarcliff", map[string]string{"tvdb": "t2", "tmdb": "m2"}),
		},
	}
	tmdb := providerStructure{
		slug:    "tmdb",
		seasons: []SeasonResult{{SeasonNumber: 1, Title: "Murder House"}, {SeasonNumber: 2, Title: "Asylum"}},
		episodes: []EpisodeResult{
			structureEpisode(1, 1, "Pilot", map[string]string{"tmdb": "m1"}),
			structureEpisode(2, 1, "Welcome to Briarcliff", map[string]string{"tmdb": "m2"}),
		},
	}

	seasons, _, _ := mergeSeriesStructure([]providerStructure{tvdb, tmdb}, []string{"tvdb", "tmdb"}, "tvdb", "en")

	if len(seasons) != 2 || seasons[0].Title != "Murder House" || seasons[1].Title != "Asylum" {
		t.Fatalf("seasons = %+v, want TMDB's names on TVDB's seasons", seasons)
	}
}

// A Dutch refresh where every provider only says "Seizoen 1" fetches the
// English name, and that name fills the season.
func TestSeasonStandInIsFallbackGap(t *testing.T) {
	seasons := []SeasonResult{{SeasonNumber: 1, Title: "Seizoen 1", TitleLanguage: "nl", Overview: "x"}}
	gaps, _ := childGaps(seasons, nil, "nl")
	if len(gaps) != 1 {
		t.Fatalf("gaps = %+v, want the stand-in season", gaps)
	}
	found := map[int]SeasonResult{}
	collectFallbackSeasons(found, []SeasonResult{{SeasonNumber: 1, Title: "Season 1"}}, "en")
	collectFallbackSeasons(found, []SeasonResult{{SeasonNumber: 1, Title: "Murder House"}}, "en")
	f := &fallbackText{language: "en", seasons: found}
	f.applyToChildren(seasons, nil, "nl", "")
	if seasons[0].Title != "Murder House" {
		t.Fatalf("title = %q, want the English name", seasons[0].Title)
	}
}
