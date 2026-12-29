package dialogue

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/keptsub"
	"github.com/Silo-Server/silo-server/internal/models"
)

// relayInput serves a file the way the stream relay does and counts the inputs
// a build has open.
type relayInput struct {
	url    string
	opened int
	open   int
}

func (r *relayInput) ResolveVirtualDownloadInput(_ context.Context, _ *models.MediaFile) (string, func(), error) {
	r.opened++
	r.open++
	return r.url, func() { r.open-- }, nil
}

func virtualFile() *models.MediaFile {
	return &models.MediaFile{
		ID: 7, FilePath: "virtual://series/tt1/1/1?result=abc", Container: "virtual", EditionRaw: "Show.S01E01.1080p.WEB-DL-GRP",
		SubtitleTracks: []models.SubtitleTrack{
			{Index: 2, Language: "eng", Codec: "subrip"},
			{Index: 3, Language: "jpn", Codec: "ass"},
			{Index: 4, Language: "eng", Codec: "hdmv_pgs_subtitle"},
		},
	}
}

// TestVirtualEmbeddedTracksAreReadThroughTheRelay: the tracks of a virtual row,
// which carry no container track ID, are each found by position and language and
// read from the relay's URL, and the input is released.
func TestVirtualEmbeddedTracksAreReadThroughTheRelay(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	server := httptest.NewServer(http.FileServer(http.Dir("../scanner/testdata")))
	defer server.Close()
	relay := &relayInput{url: server.URL + "/subtitles.mkv"}
	b := NewBuilder(BuilderConfig{Index: keptsub.NewIndexReader(nil), Virtual: relay})
	file := virtualFile()
	texts := map[string]string{}
	for _, language := range []string{"en", "ja"} {
		c := trackCandidates(file, language, KindEmbedded, usableTrack)
		if len(c) != 1 {
			t.Fatalf("%s candidates = %+v, want one", language, c)
		}
		cues, _, err := b.read(t.Context(), file, c[0], language)
		if err != nil || len(cues) == 0 {
			t.Fatalf("read %s: %d cues, %v", language, len(cues), err)
		}
		texts[language] = strings.Join(cues[0].Lines, " ")
	}
	if texts["en"] == texts["ja"] {
		t.Fatalf("both languages read the same track: %q", texts["en"])
	}
	if relay.opened != 2 || relay.open != 0 {
		t.Fatalf("relay inputs: %d opened, %d still open; want 2 and 0", relay.opened, relay.open)
	}
	b.cfg.Virtual = nil
	if _, _, err := b.read(t.Context(), file, trackCandidates(file, "en", KindEmbedded, usableTrack)[0], "en"); err == nil {
		t.Fatal("a virtual row was read without a resolver")
	}
}

// TestAVirtualTranscriptOutlivesTheProbe: the probe at playback start rewrites a
// virtual row's size, hash, duration, times and track IDs. None of those makes a
// stored transcript stale; another release under the row does.
func TestAVirtualTranscriptOutlivesTheProbe(t *testing.T) {
	refs := func(f *models.MediaFile) []SourceRef {
		return refsOf(append(trackCandidates(f, "en", KindEmbedded, usableTrack), pictureTracks(f, "en")...))
	}
	before, after := virtualFile(), virtualFile()
	now := time.Now()
	after.Container, after.FileHash, after.FileSize, after.Duration, after.FileModifiedAt = "mkv", "h", 9, 3600, &now
	after.SubtitleTracks[0].ContainerTrackID, after.SubtitleTracks[2].ContainerTrackID = "3", "5"
	if IdentityOf(before) != IdentityOf(after) || !slices.Equal(refs(before), refs(after)) {
		t.Fatalf("the probe changed the descriptor: %+v %+v, %+v %+v", IdentityOf(before), refs(before), IdentityOf(after), refs(after))
	}
	if got := refs(after); len(got) != 2 || got[1].Kind != KindPicture {
		t.Fatalf("sources = %+v, want the text track, then the pictures", got)
	}
	after.EditionRaw = "Show.S01E01.720p.HDTV-OTHER"
	if IdentityOf(before) == IdentityOf(after) {
		t.Fatal("another release kept the identity")
	}
}
