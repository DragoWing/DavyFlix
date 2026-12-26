package apiv2

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/davyflixlive"
	"github.com/Silo-Server/silo-server/internal/iptv"
)

// fakeLive has two channels, of which every profile sees the first.
type fakeLive struct {
	DavyFlixLiveService
	hidden map[string]bool
}

func (f *fakeLive) VisibleChannels(context.Context, davyflixlive.Viewer) ([]davyflixlive.VisibleChannel, error) {
	return []davyflixlive.VisibleChannel{{ID: "dfl-one", Number: 9001, Name: "Comedy 24/7", Color: "#10b981"}}, nil
}

func (f *fakeLive) HiddenGroups(context.Context, int, string) (map[string]bool, error) {
	return f.hidden, nil
}

func (f *fakeLive) Guide(_ context.Context, _ davyflixlive.Viewer, ids []string, from, _ time.Time) (map[string][]davyflixlive.Programme, error) {
	if !slices.Equal(ids, []string{"dfl-one"}) {
		panic("guide of a channel the profile does not see")
	}
	return map[string][]davyflixlive.Programme{"dfl-one": {{ContentID: "movie:heat-1995", ItemID: "movie:heat-1995", Title: "Heat", Start: from.Add(-time.Hour), End: from.Add(time.Hour)}}}, nil
}

func (f *fakeLive) OnAir(_ context.Context, _ davyflixlive.Viewer, id string) (davyflixlive.OnAir, error) {
	if id != "dfl-one" {
		return davyflixlive.OnAir{}, davyflixlive.ErrNotFound
	}
	now := time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)
	return davyflixlive.OnAir{ServerTime: now, Until: now.Add(time.Hour),
		Now:  &davyflixlive.Programme{ContentID: "movie:heat-1995", Title: "Heat", Start: now.Add(-90 * time.Second), End: now.Add(time.Hour)},
		Next: &davyflixlive.Programme{ContentID: "movie:heat-1995", Title: "Ronin", Start: now.Add(time.Hour), End: now.Add(3 * time.Hour)}}, nil
}

// fakeIPTV is one provider with two groups.
type fakeIPTV struct {
	IPTVService
	err     error
	library []string
}

func (f *fakeIPTV) Lineup(context.Context, iptv.Owner) (*iptv.Lineup, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &iptv.Lineup{
		Categories: []iptv.Category{{ID: "x1", Name: "News", Count: 1}, {ID: "x2", Name: "Adults", Count: 1}},
		Channels:   []iptv.Channel{{ID: "x10", Name: "NPO 1", CategoryID: "x1"}, {ID: "x20", Name: "Late", CategoryID: "x2"}},
	}, nil
}

func (f *fakeIPTV) Guide(context.Context, iptv.Owner) (iptv.Guide, error)   { return iptv.Guide{}, f.err }
func (f *fakeIPTV) Favorites(context.Context, iptv.Owner) ([]string, error) { return nil, nil }
func (f *fakeIPTV) LogoToken(string) string                                 { return "" }

func (f *fakeIPTV) Tune(_ context.Context, _ iptv.Owner, id, _ string) (iptv.Stream, error) {
	return iptv.Stream{TSToken: id + ".ts", ExpiresAt: time.Now()}, nil
}

func (f *fakeIPTV) AddLibraryFavorite(_ context.Context, _ iptv.Owner, id string) error {
	f.library = append(f.library, id)
	return nil
}
func (f *fakeIPTV) SetFavorite(context.Context, iptv.Owner, string, bool) error { return f.err }

func TestDavyFlixLiveChannelsJoinTheProfilesLineup(t *testing.T) {
	provider := &fakeIPTV{}
	live := &fakeLive{}
	deps := watchDeps(&fakeWatch{})
	deps.CatalogAccess = &fakeWatch{}
	deps.IPTV, deps.DavyFlixLive = provider, live
	h := newTestHandler(t, deps)
	owner := with(bearer(memberToken), "X-Profile-Id", "p-owner")

	type channels struct {
		Items []struct {
			ID, Kind string
			Now      *struct{ Title string }
		}
		ProviderUnavailable bool `json:"provider_unavailable"`
	}
	list := func() (string, channels) {
		t.Helper()
		rec := do(t, h, http.MethodGet, "/api/v2/iptv/channels", "", owner)
		var out channels
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		var ids strings.Builder
		for _, c := range out.Items {
			ids.WriteString(c.Kind + ":" + c.ID + " ")
		}
		return ids.String(), out
	}

	ids, out := list()
	if ids != "library:dfl-one iptv:x10 iptv:x20 " || out.Items[0].Now == nil || out.Items[0].Now.Title != "Heat" {
		t.Fatalf("channels = %s, %+v", ids, out)
	}

	// A hidden group is gone everywhere, not only from the list.
	live.hidden = map[string]bool{"x2": true}
	if ids, _ = list(); ids != "library:dfl-one iptv:x10 " {
		t.Fatalf("channels = %s", ids)
	}
	requireProblem(t, do(t, h, http.MethodGet, "/api/v2/iptv/channels/x20/stream", "", owner), TypeNotFound)
	requireProblem(t, do(t, h, http.MethodPut, "/api/v2/iptv/favorites/x20", "", owner), TypeNotFound)
	if rec := do(t, h, http.MethodGet, "/api/v2/iptv/channels/x10/stream", "", owner); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}

	// Without a source, or with one that is down, the library channels stay.
	provider.err = iptv.ErrNotConfigured
	if ids, out = list(); ids != "library:dfl-one " || out.ProviderUnavailable {
		t.Fatalf("channels = %s, %+v", ids, out)
	}
	provider.err = iptv.ErrUpstream
	if ids, out = list(); ids != "library:dfl-one " || !out.ProviderUnavailable {
		t.Fatalf("channels = %s, %+v", ids, out)
	}
	provider.err = nil

	// A library channel can be a favorite only when the profile sees it.
	if rec := do(t, h, http.MethodPut, "/api/v2/iptv/favorites/dfl-one", "", owner); rec.Code != http.StatusNoContent || !slices.Equal(provider.library, []string{"dfl-one"}) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	requireProblem(t, do(t, h, http.MethodPut, "/api/v2/iptv/favorites/dfl-two", "", owner), TypeNotFound)

	rec := do(t, h, http.MethodGet, "/api/v2/iptv/channels/dfl-one/on-air", "", owner)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"file_id":"42"`) || !strings.Contains(rec.Body.String(), `"start_position":90`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodGet, "/api/v2/iptv/channels/dfl-one/on-air?upcoming=true", "", owner)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"Ronin"`) || !strings.Contains(rec.Body.String(), `"start_position":0`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	requireProblem(t, do(t, h, http.MethodGet, "/api/v2/iptv/channels/dfl-two/on-air", "", owner), TypeNotFound)

	// Building channels is for administrators.
	requireProblem(t, do(t, h, http.MethodGet, "/api/v2/admin/davyflix/live/channels", "", owner), TypePermissionDenied)
}
