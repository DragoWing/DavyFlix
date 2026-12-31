package dialogue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// DavyFlix: a virtual episode often has no known subtitles. Its tracks are
// known only once a stream was probed, and the row of a release the provider
// stopped listing is deleted with them. A recap of such episodes could only
// repeat their descriptions. The subtitle providers have the same dialogue, so
// an earlier episode may be read from there.
//
// The text can be timed for another release. A reader that maps lines to the
// playhead ("Just said", "So far", the playing file of an Ask) must not use it,
// so only a context made with WithOnlineText sees this source.

// KindOnline is a subtitle fetched from a subtitle provider for its text alone.
// It ranks last and is never added to the file's subtitle tracks.
const KindOnline = "online"

// onlineLanguage is the one language online text is offered in.
const onlineLanguage = "en"

// minOnlineCues is the least a full subtitle has when the file's duration is
// not known.
const minOnlineCues = 40

var (
	errNoOnline  = errors.New("no online subtitle provider is configured")
	errFewOnline = errors.New("online subtitle has too few lines to be the dialogue")
)

// OnlineTexts reads the text of a subtitle a provider offers for a file.
// *handlers.SubtitleSearchHandler implements it.
type OnlineTexts interface {
	OnlineTextAvailable() bool
	// OnlineText returns candidates best first through try until one is
	// accepted, and an error when none was.
	OnlineText(ctx context.Context, file *models.MediaFile, language string, try func(data []byte, format subtitles.SubtitleFormat) error) error
}

type onlineTextKey struct{}

// WithOnlineText lets the reads under ctx use KindOnline sources.
func WithOnlineText(ctx context.Context) context.Context {
	return context.WithValue(ctx, onlineTextKey{}, true)
}

func onlineText(ctx context.Context) bool {
	on, _ := ctx.Value(onlineTextKey{}).(bool)
	return on
}

// fromOnline reports whether the transcript src describes is online text.
func (s Source) fromOnline() bool { return s.Chosen != nil && s.Chosen.Kind == KindOnline }

func (l *Lister) onlineCandidates(ctx context.Context, file *models.MediaFile) []Candidate {
	if !onlineText(ctx) || !isVirtualFile(file) || l.Online == nil || !l.Online.OnlineTextAvailable() {
		return nil
	}
	return []Candidate{{Ref: SourceRef{Kind: KindOnline}}}
}

// AddOnlineLanguages adds the online language to offered for each virtual file
// of files that has no text in it and whose last online read is not waiting out
// a failure.
func (l *Lister) AddOnlineLanguages(ctx context.Context, files []*models.MediaFile, offered map[int][]string) error {
	ctx = WithOnlineText(ctx)
	var (
		wanted []*models.MediaFile
		ids    []int
	)
	for _, f := range files {
		if !slices.Contains(offered[f.ID], onlineLanguage) && !slices.Contains(ids, f.ID) && len(l.onlineCandidates(ctx, f)) > 0 {
			wanted, ids = append(wanted, f), append(ids, f.ID)
		}
	}
	if len(wanted) == 0 || l.Rows == nil {
		return nil
	}
	rows, now, err := l.Rows.Status(ctx, ids, onlineLanguage)
	if err != nil {
		return fmt.Errorf("read transcripts of online subtitles: %w", err)
	}
	stored := make(map[int]Source, len(rows))
	for id, row := range rows {
		stored[id] = row.Source
	}
	current, _, err := l.Current(ctx, wanted, onlineLanguage, stored)
	if err != nil {
		return err
	}
	for _, f := range wanted {
		row, found := rows[f.ID]
		cur, answered := current[f.ID]
		if !answered || classify(row, found, now, IdentityOf(f), cur, PayloadVersion) == stateFailed {
			continue
		}
		offered[f.ID] = append(offered[f.ID], onlineLanguage)
		slices.Sort(offered[f.ID])
	}
	return nil
}

// readOnline reads the first provider subtitle that holds the whole dialogue.
func (b *Builder) readOnline(ctx context.Context, file *models.MediaFile, language string) ([]subtitles.SubtitleCue, error) {
	if b.cfg.Lister == nil || b.cfg.Lister.Online == nil {
		return nil, errNoOnline
	}
	least := minOnlineCues
	if file.Duration > 0 {
		least = int(time.Duration(file.Duration) * time.Second / pictureEvery)
	}
	var cues []subtitles.SubtitleCue
	err := b.cfg.Lister.Online.OnlineText(ctx, file, language, func(data []byte, format subtitles.SubtitleFormat) error {
		parsed, err := subtitles.ParseCuesForFormat(format, data)
		if err != nil {
			return err
		}
		if len(parsed) < least {
			return fmt.Errorf("%w: %d", errFewOnline, len(parsed))
		}
		cues = parsed
		return nil
	})
	return cues, err
}
