package playback

import (
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
)

func TestDavyFlixLanguageOrOriginal(t *testing.T) {
	// A Japanese film whose Italian dub is the default track.
	tracks := []models.AudioTrack{
		{Language: "jpn"}, {Language: "eng"}, {Language: "ita", Default: true},
	}
	ja := func() string { return "ja" }
	cases := []struct {
		name, preferred, original, want string
	}{
		{"preferred present", "en", "ja", "en"},
		{"preferred missing falls back to original", "de", "ja", "ja"},
		{"original missing too keeps preferred", "de", "ko", "de"},
		{"no preference stays unset", "", "ja", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original := ja
			if tc.original != "ja" {
				o := tc.original
				original = func() string { return o }
			}
			got := DavyFlixLanguageOrOriginal(tracks, tc.preferred, original)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if idx := SelectAudioTrack(tracks, DavyFlixLanguageOrOriginal(tracks, "de", ja), nil); idx != 0 {
		t.Fatalf("selected track %d, want the Japanese track 0", idx)
	}
}
