package playback

import "github.com/Silo-Server/silo-server/internal/models"

// DavyFlixLanguageOrOriginal is the audio language to select on a file: the
// preferred language when a track carries it, otherwise the title's original
// language when a track carries that, otherwise preferred unchanged. Without
// it a file that lacks the preferred language played its default track, which
// on many multi-language releases is a dub (an Italian track marked default on
// a Japanese film) instead of the original audio. original is only called when
// the preferred language is missing.
func DavyFlixLanguageOrOriginal(tracks []models.AudioTrack, preferred string, original func() string) string {
	if preferred == "" || len(tracks) == 0 || bestLanguageTrack(tracks, preferred) >= 0 || original == nil {
		return preferred
	}
	if lang := original(); lang != "" && !IsOriginalLanguagePreference(lang) && bestLanguageTrack(tracks, lang) >= 0 {
		return lang
	}
	return preferred
}
