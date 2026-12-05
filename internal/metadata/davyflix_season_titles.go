package metadata

import (
	"strings"

	"github.com/Silo-Server/silo-server/internal/titleutil"
)

// DavyFlix: real season names win over numbered stand-ins.
//
// Anthology series such as American Horror Story name their seasons
// ("Murder House", "Asylum"). TMDB has those names, while TVDB and TMDB in a
// language without a translation only send a numbered stand-in ("Season 1",
// "Seizoen 1"). A stand-in is no name: it never replaces a real name, a real
// name from any provider or from the fallback language replaces it, and the
// language fallback fetches a real name when the requested language only has
// a stand-in. A title a layout sets on purpose (titleFixed: the absolute
// layout's "Season 1", an admin's arranged season) is never a stand-in.

// isSeasonTitleStandIn reports whether title names the season only by its
// number, or not at all.
func isSeasonTitleStandIn(title string, number int) bool {
	title = strings.TrimSpace(title)
	return title == "" || titleutil.IsNumberedSeasonTitle(title, number)
}

// seasonTitleMissing is textMissing for a season title: it also counts a
// numbered stand-in as missing, unless a layout fixed the title.
func seasonTitleMissing(season SeasonResult, requested string) bool {
	if season.titleFixed {
		return false
	}
	return textMissing(season.Title, season.TitleLanguage, requested) ||
		titleutil.IsNumberedSeasonTitle(season.Title, season.SeasonNumber)
}

// realStoredSeasonTitle is realStoredText for a season title: stored text
// that is more than a numbered stand-in.
func realStoredSeasonTitle(text string, number int) string {
	text = strings.TrimSpace(text)
	if isSeasonTitleStandIn(text, number) {
		return ""
	}
	return text
}

// mergeSeasonTitleText merges a season title like mergeScalar, except that a
// numbered stand-in never replaces a real name (unless sourceFixed) and a
// real name replaces a stand-in even in a fill-empty merge. It reports
// whether it took source.
func mergeSeasonTitleText(target *string, source string, sourceFixed bool, number int, mode MergeMode) bool {
	if strings.TrimSpace(source) == "" {
		return false
	}
	targetStandIn := isSeasonTitleStandIn(*target, number)
	sourceStandIn := !sourceFixed && isSeasonTitleStandIn(source, number)
	switch {
	case strings.TrimSpace(*target) == "":
	case sourceStandIn && !targetStandIn:
		return false
	case mode == MergeReplaceUnlocked:
	case targetStandIn && !sourceStandIn:
	default:
		return false
	}
	*target = source
	return true
}

// mergeSeasonTitle is mergeSeasonTitleText for season results; the title's
// language and fixed mark follow the title.
func mergeSeasonTitle(source, target *SeasonResult, mode MergeMode) {
	if mergeSeasonTitleText(&target.Title, source.Title, source.titleFixed, source.SeasonNumber, mode) {
		target.TitleLanguage = source.TitleLanguage
		target.titleFixed = source.titleFixed
	}
}

// fillStructureSeasonNames gives the structure provider's seasons the real
// names another provider has for the same season. Seasons are the same when
// every bridged episode of the other provider's season lands in one structure
// season and that season's bridged episodes all come from it, so a provider
// that splits or merges seasons lends no names.
func fillStructureSeasonNames(seasons map[int]*SeasonResult, other providerStructure, bridged map[int]*EpisodeResult) {
	if len(bridged) == 0 || len(other.seasons) == 0 {
		return
	}
	toStructure := map[int]map[int]bool{}
	fromOther := map[int]map[int]bool{}
	for j, target := range bridged {
		from, to := other.episodes[j].SeasonNumber, target.SeasonNumber
		if from <= 0 || to <= 0 {
			continue
		}
		if toStructure[from] == nil {
			toStructure[from] = map[int]bool{}
		}
		toStructure[from][to] = true
		if fromOther[to] == nil {
			fromOther[to] = map[int]bool{}
		}
		fromOther[to][from] = true
	}
	for _, named := range other.seasons {
		targets := toStructure[named.SeasonNumber]
		if len(targets) != 1 || isSeasonTitleStandIn(named.Title, named.SeasonNumber) {
			continue
		}
		for to := range targets {
			season := seasons[to]
			if season == nil || len(fromOther[to]) != 1 || season.titleFixed ||
				!isSeasonTitleStandIn(season.Title, season.SeasonNumber) {
				continue
			}
			season.Title, season.TitleLanguage = named.Title, named.TitleLanguage
		}
	}
}
