package handlers

import (
	"strings"
	"testing"
)

func TestDavyFlixPreferVirtualStreamsByAudioLanguage(t *testing.T) {
	streams := []VirtualPlaybackStream{
		{URI: "a", Label: "Movie.2160p.WEB-DL"},
		{URI: "b", Label: "Movie.2160p.FRENCH"},
		{URI: "c", Label: "Movie.1080p.German.DL", Rejected: true},
		{URI: "d", Label: "Movie.1080p.MULTi"},
		{URI: "e", Label: "Movie 720p", AudioLanguages: []string{"DEU"}},
	}
	order := func(list []VirtualPlaybackStream) string {
		var out strings.Builder
		for _, s := range list {
			out.WriteString(s.URI)
		}
		return out.String()
	}
	cases := []struct {
		name string
		pref virtualAudioLanguagePreference
		want string
	}{
		{"german first, rejects behind accepted", virtualAudioLanguagePreference{preferred: "de", original: "en"}, "ecdab"},
		{"no preference keeps order", virtualAudioLanguagePreference{}, "abcde"},
		{"no dub keeps the best original", virtualAudioLanguagePreference{preferred: "nl", original: "en"}, "abcde"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := order(preferVirtualStreamsByAudioLanguage(streams, tc.pref)); got != tc.want {
				t.Fatalf("order = %s, want %s", got, tc.want)
			}
		})
	}
}
