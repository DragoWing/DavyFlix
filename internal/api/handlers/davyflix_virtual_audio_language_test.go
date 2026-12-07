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

func TestDavyFlixKeepOriginalVirtualCandidateWithinAttempts(t *testing.T) {
	order := func(list []VirtualPlaybackStream) string {
		var out strings.Builder
		for _, s := range list {
			out.WriteString(s.URI)
		}
		return out.String()
	}
	streams := func(uris string) []VirtualPlaybackStream {
		out := make([]VirtualPlaybackStream, 0, len(uris))
		for _, r := range uris {
			out = append(out, VirtualPlaybackStream{URI: string(r)})
		}
		return out
	}
	cases := []struct {
		name, ordered, original string
		max                     int
		want                    string
	}{
		{"original pushed out of the window takes its last slot", "bcdea", "a", 3, "bcade"},
		{"original already inside the window", "bacde", "a", 3, "bacde"},
		{"list fits the window", "bca", "a", 3, "bca"},
		{"single attempt keeps the preference", "bcdea", "a", 1, "bcdea"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := order(keepOriginalVirtualCandidateWithinAttempts(streams(tc.ordered), VirtualPlaybackStream{URI: tc.original}, tc.max))
			if got != tc.want {
				t.Fatalf("order = %s, want %s", got, tc.want)
			}
		})
	}
}
