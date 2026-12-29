package keptsub

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/embeddedsub"
	"github.com/Silo-Server/silo-server/internal/playback"
)

const (
	// indexReads bounds the index reads one node runs at once, apart from
	// the whole reads playback does (wholeReads).
	indexReads = 2
	// indexReadMaxBytes bounds the packets one index read holds: a text
	// track is kilobytes to a few megabytes (keptTextMaxBytes).
	indexReadMaxBytes = keptTextMaxBytes
	// pictureReadMaxBytes is indexReadMaxBytes for a PGS track, whose
	// pictures run to tens of megabytes for a film.
	pictureReadMaxBytes = 128 << 20
	// pictureReads is how many reads a PGS track has in flight. A viewer waits
	// for it and it has thousands of packets, so it reads faster than a
	// background read (4) and stays below what playback uses (16).
	pictureReads = 8
	// remoteSlowRead is slowRead for a stream read over HTTP (DavyFlix): one
	// range request at a debrid service takes a few hundred milliseconds, and
	// a line there costs no more than its own bytes.
	remoteSlowRead = 2 * time.Second
)

// remoteSource reports whether path is read over HTTP, as the stream relay's
// inputs are.
func remoteSource(path string) bool {
	return strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://")
}

// KeptText returns ref's kept track for the source's current version, the way
// ensure finds it, or false when there is none. It never reads the source,
// claims a read or keeps anything, so a track not kept is a miss, not an
// error. A nil Store has no kept tracks.
func (s *Store) KeptText(ctx context.Context, path string, ref playback.EmbeddedSubtitleRef) (*playback.SubtitlePacketInput, bool, error) {
	if s == nil || !servable(ref.Codec) || s.mirrorDir() == "" {
		return nil, false, nil
	}
	info, err := embeddedsub.StatSource(ctx, path)
	if err != nil {
		return nil, false, err
	}
	t, err := s.repo.Track(ctx, ref.MediaFileID, ref.StreamIndex)
	if err != nil {
		return nil, false, err
	}
	if !t.matches(versionOf(path, info), ref) {
		return nil, false, nil
	}
	return s.streamInput(t), true, nil
}

// IndexReader reads embedded text and PGS tracks whole through the source's
// index for a caller that only wants their text. It keeps nothing, writes
// nothing and
// needs no kept-track store, so it works on a server that has none.
type IndexReader struct {
	ffmpegPath func() string
	indexes    *embeddedsub.Cache
	reads      chan struct{}
}

// NewIndexReader returns an IndexReader that finds ffprobe next to the
// configured ffmpeg binary; a nil ffmpegPath means "ffmpeg".
func NewIndexReader(ffmpegPath func() string) *IndexReader {
	return &IndexReader{
		ffmpegPath: ffmpegPath,
		indexes:    playback.SubtitleIndexes(),
		reads:      make(chan struct{}, indexReads),
	}
}

func (r *IndexReader) ffmpeg() string {
	if r.ffmpegPath != nil {
		if p := r.ffmpegPath(); p != "" {
			return p
		}
	}
	return "ffmpeg"
}

// ReadText reads ref's track whole, in one of the node's 2 index-read slots,
// at background priority, and returns it as conversion input. Waiting for a
// slot and the read together end after wholeReadTimeout, or with ctx. It
// returns every error: embeddedsub.ErrSlowReads on storage that answers small
// reads slowly, ErrTooLarge past 16 MiB, a track the index lacks, a track
// with no packets.
func (r *IndexReader) ReadText(ctx context.Context, path string, ref playback.EmbeddedSubtitleRef) (*playback.SubtitlePacketInput, error) {
	opts := embeddedsub.ReadOptions{Background: embeddedsub.NewBackgroundPriority(), MaxBytes: indexReadMaxBytes}
	if remoteSource(path) {
		// DavyFlix: a debrid stream has no disk to share and a viewer waits.
		opts.Background = nil
	}
	return r.read(ctx, path, ref, opts)
}

// ReadPictures is ReadText for a PGS track: at normal priority, up to 128 MiB.
func (r *IndexReader) ReadPictures(ctx context.Context, path string, ref playback.EmbeddedSubtitleRef) (*playback.SubtitlePacketInput, error) {
	return r.read(ctx, path, ref, embeddedsub.ReadOptions{Concurrency: pictureReads, MaxBytes: pictureReadMaxBytes})
}

func (r *IndexReader) read(ctx context.Context, path string, ref playback.EmbeddedSubtitleRef, opts embeddedsub.ReadOptions) (*playback.SubtitlePacketInput, error) {
	if !servable(ref.Codec) {
		return nil, errNotServable
	}
	ctx, cancel := context.WithTimeout(ctx, wholeReadTimeout)
	defer cancel()
	select {
	case r.reads <- struct{}{}:
		defer func() { <-r.reads }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	idx, err := r.indexes.Index(ctx, path)
	if err != nil {
		return nil, err
	}
	// DavyFlix: a virtual stream's rows carry no container track ID, so the
	// track is found the way playback finds it.
	track, err := playback.IndexedSubtitleTrack(idx, ref)
	if err != nil {
		return nil, err
	}
	start, err := playback.SubtitleSourceStartTime(ctx, r.ffmpeg(), path)
	if err != nil {
		return nil, err
	}
	opts.SlowRead = slowRead
	if remoteSource(path) {
		opts.SlowRead = remoteSlowRead
	}
	// Dialogue can use the indexed lines after a cut. Keep the shared index
	// strict for playback, which can demux the whole track.
	opts.AllowIncomplete = track.FrameCountCopied
	began := time.Now()
	res, err := embeddedsub.ReadPackets(ctx, path, idx, track.Number, embeddedsub.WholeFrom, embeddedsub.WholeTo, opts)
	if err != nil {
		if errors.Is(err, embeddedsub.ErrSlowReads) {
			slog.InfoContext(ctx, "embedded subtitle index read gave way on slow storage", "component", "keptsub",
				"file_id", ref.MediaFileID, "stream_index", ref.StreamIndex, "elapsed_ms", time.Since(began).Milliseconds())
		}
		return nil, err
	}
	if len(res.Packets) == 0 {
		return nil, errNoPackets
	}
	return &playback.SubtitlePacketInput{Index: idx, Track: track, Packets: res.Packets, SourceStartTime: start, ExpectCues: true}, nil
}
