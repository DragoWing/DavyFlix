package ai

import (
	"strings"
	"testing"
	"time"
)

func TestReadSRTBlocksEmitsEachCompleteCue(t *testing.T) {
	srt := "1\r\n00:00:01,000 --> 00:00:02,000\r\nHello\r\n\r\n2\n00:00:03,000 --> 00:00:04,500\nTwo\nlines\n\n3\n00:00:05,000 --> 00:00:06,000\nLast"
	var got []SubtitleCue
	if err := readSRTBlocks(strings.NewReader(srt), func(block []byte) bool {
		cues, err := ParseCues(block)
		if err != nil {
			t.Fatalf("block %q: %v", block, err)
		}
		got = append(got, cues...)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1].Start != 3*time.Second || strings.Join(got[1].Lines, "|") != "Two|lines" || got[2].Lines[0] != "Last" {
		t.Fatalf("cues = %+v", got)
	}
}

func TestSplitPreviewedReusesTranslatedCues(t *testing.T) {
	cues := []SubtitleCue{
		{Start: 10 * time.Second, End: 11 * time.Second, Lines: []string{"Hi"}},
		{Start: 12 * time.Second, End: 13 * time.Second, Lines: []string{"Bye"}},
	}
	previewed := map[cueKey][]string{
		keyOf(SubtitleCue{Start: 10*time.Second + 20*time.Millisecond, Lines: []string{"Hi"}}): {"Hoi"},
	}
	done, remaining := splitPreviewed(cues, previewed)
	if len(done) != 1 || done[0].Lines[0] != "Hoi" || done[0].Start != 10*time.Second {
		t.Fatalf("done = %+v", done)
	}
	if len(remaining) != 1 || remaining[0].Lines[0] != "Bye" {
		t.Fatalf("remaining = %+v", remaining)
	}
}
