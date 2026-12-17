package handlers

import (
	"strings"

	"github.com/Silo-Server/silo-server/internal/playback"
)

// DavyFlix: the automatic subtitle pick of a playback plan never lands on a
// track without a real language. A stream can carry an unnamed embedded track
// ("Subtitle 2", `und`, no tag at all) that a stored series signature without a
// language also matched; the player then started on that track and only showed
// the right subtitle after a restart. Subtitles now start off until a track in
// the profile's language is there; a viewer can still pick any track by hand.

// davyflixNamedLanguageSubtitles keeps the inventory items with a real language.
func davyflixNamedLanguageSubtitles(inventory []playback.SubtitleInventoryItemV3) []playback.SubtitleInventoryItemV3 {
	named := make([]playback.SubtitleInventoryItemV3, 0, len(inventory))
	for _, item := range inventory {
		if davyflixHasSubtitleLanguage(item.Language) {
			named = append(named, item)
		}
	}
	return named
}

// davyflixHasSubtitleLanguage reports whether tag names a real language: a
// two- or three-letter base subtag that is not undetermined or a non-language.
func davyflixHasSubtitleLanguage(tag string) bool {
	base := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(base, "-_"); i >= 0 {
		base = base[:i]
	}
	if len(base) < 2 || len(base) > 3 {
		return false
	}
	for _, r := range base {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	switch base {
	case "und", "mul", "zxx", "mis", "qaa":
		return false
	}
	return true
}
