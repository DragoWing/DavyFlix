package ai

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
)

// A transcribe-and-translate request must use an existing full text subtitle
// when the file has one: translating text is faster and more accurate than
// running the audio through Whisper first.
func TestPreferTextSourceRewritesTranscribeTranslate(t *testing.T) {
	srt := func(lang string, forced bool) models.ExternalSubtitle {
		return models.ExternalSubtitle{Path: "/media/film." + lang + ".srt", Language: lang, Format: "srt", Forced: forced}
	}
	cases := []struct {
		name       string
		external   []models.ExternalSubtitle
		embedded   []models.SubtitleTrack
		kind       JobKind
		wantKind   JobKind
		wantSource int
		wantLang   string
	}{
		{name: "English sidecar", external: []models.ExternalSubtitle{srt("fr", false), srt("en", false)}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranslate, wantSource: 1, wantLang: "en"},
		{name: "embedded English text track", external: []models.ExternalSubtitle{srt("de", false)}, embedded: []models.SubtitleTrack{{Language: "eng", Codec: "subrip"}}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranslate, wantSource: 1, wantLang: "en"},
		{name: "embedded English beats English sidecar", external: []models.ExternalSubtitle{srt("en", false)}, embedded: []models.SubtitleTrack{{Language: "eng", Codec: "subrip"}}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranslate, wantSource: 1, wantLang: "en"},
		{name: "server-picked translate source", external: []models.ExternalSubtitle{srt("nl", false), srt("en", false)}, embedded: []models.SubtitleTrack{{Language: "eng", Codec: "subrip"}}, kind: JobKindTranslate, wantKind: JobKindTranslate, wantSource: 2, wantLang: "en"},
		{name: "other language when no English", external: []models.ExternalSubtitle{srt("de", false)}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranslate, wantSource: 0, wantLang: "de"},
		{name: "forced only keeps audio", external: []models.ExternalSubtitle{srt("en", true)}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranscribeTranslate, wantSource: -1},
		{name: "bitmap only keeps audio", embedded: []models.SubtitleTrack{{Language: "eng", Codec: "hdmv_pgs_subtitle"}}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranscribeTranslate, wantSource: -1},
		{name: "target language only keeps audio", external: []models.ExternalSubtitle{srt("nl", false)}, kind: JobKindTranscribeTranslate, wantKind: JobKindTranscribeTranslate, wantSource: -1},
		{name: "plain transcribe untouched", external: []models.ExternalSubtitle{srt("en", false)}, kind: JobKindTranscribe, wantKind: JobKindTranscribe, wantSource: -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := &models.MediaFile{ID: 10, FilePath: "/media/film.mkv", ExternalSubtitles: tc.external, SubtitleTracks: tc.embedded}
			svc := newRunTranscribeServiceWithFile(&recordingRepo{}, nil, nil, &recordingSubtitleStore{}, nil, Config{}, file)
			req := JobRequest{MediaFileID: 10, Kind: tc.kind, SourceIndex: -1, TargetLanguage: "nl"}

			svc.preferTextSource(context.Background(), &req)

			if req.Kind != tc.wantKind || req.SourceIndex != tc.wantSource || req.SourceLanguage != tc.wantLang {
				t.Fatalf("request = kind %q source %d lang %q, want %q %d %q",
					req.Kind, req.SourceIndex, req.SourceLanguage, tc.wantKind, tc.wantSource, tc.wantLang)
			}
		})
	}
}
