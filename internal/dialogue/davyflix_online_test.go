package dialogue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// fakeOnline offers texts, best first.
type fakeOnline struct {
	texts []string
	reads int
}

func (*fakeOnline) OnlineTextAvailable() bool { return true }

func (f *fakeOnline) OnlineText(_ context.Context, _ *models.MediaFile, _ string, try func([]byte, subtitles.SubtitleFormat) error) error {
	f.reads++
	err := errors.New("nothing offered")
	for _, text := range f.texts {
		if err = try([]byte(text), subtitles.FormatSRT); err == nil {
			return nil
		}
	}
	return err
}

func srtOf(lines int) string {
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,900\nLine %d\n\n", i+1, i/60, i%60, i/60, i%60, i+1)
	}
	return b.String()
}

// TestOnlineTextServesOnlyReadersThatMayUseIt: a virtual file with no known
// subtitles is built from the first provider subtitle that holds the dialogue.
// A reader that maps lines to the playhead never sees that text, nor queues it.
func TestOnlineTextServesOnlyReadersThatMayUseIt(t *testing.T) {
	file := &models.MediaFile{ID: 7, FilePath: "virtual://series/tt1/1/1?result=abc", Container: "virtual", EditionRaw: "Show.S01E01.1080p.WEB-DL-GRP"}
	online := &fakeOnline{texts: []string{srtOf(3), srtOf(60)}}
	store := &recordingStore{}
	lister := &Lister{Reads: &fakeReads{}, Rows: &fileStore{}, Online: online}

	offered := map[int][]string{}
	if err := lister.AddOnlineLanguages(t.Context(), []*models.MediaFile{file, {ID: 8, FilePath: "/media/local.mkv"}}, offered); err != nil {
		t.Fatal(err)
	}
	if len(offered) != 1 || len(offered[7]) != 1 || offered[7][0] != "en" {
		t.Fatalf("offered = %v, want English for the virtual file alone", offered)
	}

	if err := NewBuilder(BuilderConfig{Node: "n", Store: store, Lister: lister}).Ensure(t.Context(), file, "en"); err != nil {
		t.Fatal(err)
	}
	if len(store.completes) == 0 {
		t.Fatalf("nothing completed; failures: %+v", store.failures)
	}
	last := store.completes[len(store.completes)-1]
	if online.reads != 1 || last.src.Chosen == nil || last.src.Chosen.Kind != KindOnline {
		t.Fatalf("reads = %d, last store call = %+v; want one completed online read", online.reads, last)
	}

	queue := &fileQueue{}
	plain := NewService(&fileStore{}, lister, queue)
	got, err := plain.Transcript(t.Context(), file, "en")
	if err != nil || got.Status != FileNoSubtitles {
		t.Fatalf("a timed reader got %q, %v; want no subtitles", got.Status, err)
	}
	if got, err = plain.Transcript(WithOnlineText(t.Context()), file, "en"); err != nil || got.Status != FilePreparing {
		t.Fatalf("a recap got %q, %v; want preparing", got.Status, err)
	}
	// The file's own track failed and its row holds online text.
	row := Row{Source: Source{Chosen: &SourceRef{Kind: KindOnline}}}
	if r := TranscriptReadiness(row, true, row.UpdatedAt, file, Source{Skipped: []SourceRef{{Kind: KindEmbedded}}}, false); r != TranscriptUnusable {
		t.Fatalf("readiness = %v, want unusable for a timed reader", r)
	}
}
