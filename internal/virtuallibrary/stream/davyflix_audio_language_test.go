package stream

import (
	"encoding/json"
	"testing"
)

func TestDavyFlixPreferredAudioLanguageRank(t *testing.T) {
	cases := []struct {
		name      string
		evidence  AudioLanguageEvidence
		preferred string
		original  string
		want      AudioLanguageRank
	}{
		{"german release name", AudioLanguageEvidence{Texts: []string{"Movie.2020.German.1080p.WEB.x264-GRP"}}, "de", "en", AudioLanguageMatch},
		{"german DL", AudioLanguageEvidence{Texts: []string{"Movie.2020.DL.1080p.BluRay.x264-GRP"}}, "deu", "en", AudioLanguageMatch},
		{"WEB-DL is a source", AudioLanguageEvidence{Texts: []string{"Movie.2020.1080p.WEB-DL.x264"}}, "de", "en", AudioLanguageUnknown},
		{"DL is not dutch", AudioLanguageEvidence{Texts: []string{"Movie.2020.DL.1080p.BluRay.x264-GRP"}}, "nl", "en", AudioLanguageMultiUnnamed},
		{"deutsch name", AudioLanguageEvidence{Texts: []string{"AIOStreams 4K\nDeutsch | English"}}, "ger", "en", AudioLanguageMatch},
		{"flag emoji", AudioLanguageEvidence{Texts: []string{"🎬 1080p 🗣 🇩🇪 🇬🇧"}}, "de-DE", "en", AudioLanguageMatch},
		{"GER code", AudioLanguageEvidence{Texts: []string{"[GER] Movie 2160p"}}, "de", "en", AudioLanguageMatch},
		{"structured language", AudioLanguageEvidence{Languages: []string{"German"}, Texts: []string{"Movie 1080p"}}, "de", "en", AudioLanguageMatch},
		{"multi without german", AudioLanguageEvidence{Texts: []string{"Movie.MULTi.1080p"}}, "de", "en", AudioLanguageMultiUnnamed},
		{"multi subs is not audio", AudioLanguageEvidence{Texts: []string{"Movie.1080p.MULTI.SUBS"}}, "de", "en", AudioLanguageUnknown},
		{"dutch subs are not dutch audio", AudioLanguageEvidence{Languages: []string{"NLD"}, Texts: []string{"Movie 1080p NL subs"}}, "nl", "en", AudioLanguageUnknown},
		{"subtitle line", AudioLanguageEvidence{Texts: []string{"Movie 1080p\n💬 Dutch, German"}}, "de", "en", AudioLanguageUnknown},
		{"probed track wins over subtitle text", AudioLanguageEvidence{Probed: true, Languages: []string{"nl"}, Texts: []string{"Movie NL subs"}}, "nl", "en", AudioLanguageMatch},
		{"other language only", AudioLanguageEvidence{Texts: []string{"Movie.2020.FRENCH.1080p"}}, "de", "en", AudioLanguageOther},
		{"untagged plays original", AudioLanguageEvidence{Texts: []string{"Movie.2020.1080p.WEB"}}, "en", "en", AudioLanguageMatch},
		{"untagged not original", AudioLanguageEvidence{Texts: []string{"Movie.2020.1080p.WEB"}}, "de", "en", AudioLanguageUnknown},
		{"lowercase de in title is no language", AudioLanguageEvidence{Texts: []string{"La casa de papel 1080p"}}, "de", "es", AudioLanguageUnknown},
		{"IT is a title", AudioLanguageEvidence{Texts: []string{"IT 2017 1080p"}}, "it", "en", AudioLanguageUnknown},
		{"no preference", AudioLanguageEvidence{Texts: []string{"Movie.FRENCH"}}, "", "en", AudioLanguageMatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PreferredAudioLanguageRank(tc.evidence, tc.preferred, tc.original); got != tc.want {
				t.Fatalf("rank = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestDavyFlixStreamDataLanguagesMerge(t *testing.T) {
	var candidate StreamCandidate
	payload := `{"name":"AIOStreams","description":"Movie 1080p","streamData":{"parsedFile":{"languages":["German","Multi"]}}}`
	if err := json.Unmarshal([]byte(payload), &candidate); err != nil {
		t.Fatal(err)
	}
	ParseStreamMetadata(&candidate)
	if !candidate.IsMultiAudio {
		t.Fatalf("Multi in streamData should set IsMultiAudio")
	}
	if got := PreferredAudioLanguageRank(AudioLanguageEvidence{Languages: candidate.AudioLanguages}, "de", "en"); got != AudioLanguageMatch {
		t.Fatalf("AudioLanguages %v do not match German", candidate.AudioLanguages)
	}
}
