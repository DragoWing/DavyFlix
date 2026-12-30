package apiv2

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// onlineSubtitles is a subtitle provider that has every file but the ones in
// without.
type onlineSubtitles struct {
	mu      sync.Mutex
	asked   []int
	without map[int]bool
}

func (*onlineSubtitles) OnlineTextAvailable() bool { return true }

func (o *onlineSubtitles) OnlineText(_ context.Context, file *models.MediaFile, _ string, try func([]byte, subtitles.SubtitleFormat) error) error {
	o.mu.Lock()
	o.asked = append(o.asked, file.ID)
	o.mu.Unlock()
	if o.without[file.ID] {
		return errors.New("nothing offered")
	}
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, "%d\n00:%02d:01,000 --> 00:%02d:02,000\nSpoken line %d of file %d.\n\n", i+1, i%25, i%25, i, file.ID)
	}
	return try([]byte(b.String()), subtitles.FormatSRT)
}

// TestARecapOfUnprobedStreamsReadsProviderSubtitlesDB: the earlier episodes of
// a virtual series, whose streams were never probed and so list no subtitles,
// are recapped from what is said in them. One no provider has keeps its
// description, and the playing file is never looked up.
func TestARecapOfUnprobedStreamsReadsProviderSubtitlesDB(t *testing.T) {
	pool := viewerAccessTestPool(t)
	none := []recapFile{{resolution: "1080p", noText: true}}
	s := seedRecapSeries(t, pool, "PG", 10, none, none, none, none)
	mustExec(t, pool, `UPDATE media_files SET file_path = 'virtual://series/tt1/1/' || id || '?result=x', container = 'virtual',
		file_hash = '', file_size = 0, duration = 0, edition_raw = 'Show.' || id WHERE episode_id = ANY($1)`, s.episodes)
	provider := newRecapProvider(t)
	online := &onlineSubtitles{without: map[int]bool{s.files[1][0]: true}}
	w := newRecapWorld(t, pool, recapViewers(s.library), provider, func(w *recapWorld) { w.online = online })

	w.warm(s, 3)
	got := decodeAs[companionJSON](t, w.companion(dialogueOwner, s.episodes[3], s.files[3][0]), http.StatusOK)
	if got.Previously.State != "ready" {
		t.Fatalf("the recap reads %q, want ready", got.Previously.State)
	}
	sent := strings.Join(provider.prompts, "\n")
	for i, spoken := range []bool{true, false, true, false} {
		if has := strings.Contains(sent, fmt.Sprintf("of file %d.", s.files[i][0])); has != spoken {
			t.Errorf("dialogue of episode %d sent = %v, want %v", i+1, has, spoken)
		}
	}
	if !strings.Contains(sent, "Synopsis of episode 2.") {
		t.Error("the episode without subtitles lost its description")
	}
	online.mu.Lock()
	defer online.mu.Unlock()
	if len(online.asked) != 3 {
		t.Errorf("provider asked for files %v, want each earlier one once", online.asked)
	}
}
