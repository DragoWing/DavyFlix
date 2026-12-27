package handlers

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
)

type davyflixTitles map[string]string

func (l davyflixTitles) GetByID(_ context.Context, id string) (*models.MediaItem, error) {
	return &models.MediaItem{ContentID: id, Title: l[id]}, nil
}

type davyflixEpisodes struct{}

func (davyflixEpisodes) GetByID(_ context.Context, id string) (*models.Episode, error) {
	if id != "episode" {
		return nil, nil
	}
	return &models.Episode{SeriesID: "series", SeasonNumber: 10, EpisodeNumber: 9}, nil
}

func TestDavyFlixStartNamesTheTitleAndVersion(t *testing.T) {
	h := &PlaybackHandler{EpisodeLookup: davyflixEpisodes{}, DavyFlixTitleLookup: davyflixTitles{"series": "Show", "movie": "Film"}}
	for id, want := range map[string]string{"episode": "Show S10E09", "movie": "Film"} {
		if got := h.davyflixTitle(t.Context(), id); got != want {
			t.Errorf("title of %s = %q, want %q", id, got, want)
		}
	}
	file := &models.MediaFile{EditionRaw: "Show.S10E09.1080p\n  4 GB"}
	if got := davyflixVersionName(file); got != "Show.S10E09.1080p 4 GB" {
		t.Errorf("version = %q", got)
	}
}
