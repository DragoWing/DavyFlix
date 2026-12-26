package apiv2

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/davyflixlive"
	"github.com/Silo-Server/silo-server/internal/iptv"
)

// DavyFlix Live: 24/7 channels an administrator builds from the library
// (internal/davyflixlive). They are merged into each profile's Live TV lineup,
// guide, favorites and recents (iptv.go), and played by starting the title
// that is on air at its live position. An administrator also decides here
// which channels, and which groups of its own IPTV source, a profile sees.
// See docs/architecture/live-tv.md.

const (
	tagDavyFlixLive = "davyflix-live"

	pathDavyFlixLiveOnAir      = Prefix + "/iptv/channels/{channel_id}/on-air"
	pathDavyFlixLiveChannels   = Prefix + "/admin/davyflix/live/channels"
	pathDavyFlixLiveChannel    = Prefix + "/admin/davyflix/live/channels/{channel_id}"
	pathDavyFlixLivePreview    = Prefix + "/admin/davyflix/live/preview"
	pathDavyFlixLiveOptions    = Prefix + "/admin/davyflix/live/options"
	pathDavyFlixLiveSeries     = Prefix + "/admin/davyflix/live/series"
	pathDavyFlixLiveProfiles   = Prefix + "/admin/davyflix/live/profiles"
	pathDavyFlixLiveProfileOne = Prefix + "/admin/davyflix/live/profiles/{user_id}/{profile_id}"
)

// DavyFlixLiveService is internal/davyflixlive.Service.
type DavyFlixLiveService interface {
	VisibleChannels(ctx context.Context, v davyflixlive.Viewer) ([]davyflixlive.VisibleChannel, error)
	HiddenGroups(ctx context.Context, userID int, profileID string) (map[string]bool, error)
	Guide(ctx context.Context, v davyflixlive.Viewer, channelIDs []string, from, to time.Time) (map[string][]davyflixlive.Programme, error)
	OnAir(ctx context.Context, v davyflixlive.Viewer, channelID string) (davyflixlive.OnAir, error)
	Channels(ctx context.Context) ([]davyflixlive.Channel, error)
	Create(ctx context.Context, c davyflixlive.Channel) (davyflixlive.Channel, error)
	Update(ctx context.Context, c davyflixlive.Channel) (davyflixlive.Channel, error)
	Delete(ctx context.Context, id string) error
	Preview(ctx context.Context, channel davyflixlive.Channel) (davyflixlive.Preview, error)
	Options(ctx context.Context) (davyflixlive.Options, error)
	SearchSeries(ctx context.Context, query string, ids []string) ([]davyflixlive.Option, error)
	Profiles(ctx context.Context) ([]davyflixlive.ProfileView, error)
	SetProfileAccess(ctx context.Context, userID int, profileID string, channels map[string]bool, hiddenGroups []string) error
}

// DavyFlixLiveImages signs catalog artwork.
type DavyFlixLiveImages interface {
	PresignImageURLs(ctx context.Context, paths []string, imageType, size string) map[string]string
}

// liveViewer is the acting profile with its catalog access.
func (reg *Registry) liveViewer(ctx context.Context, owner iptv.Owner) (davyflixlive.Viewer, *Problem) {
	if reg.deps.CatalogAccess == nil {
		return davyflixlive.Viewer{}, unavailable("Live TV")
	}
	filter, err := reg.deps.CatalogAccess.ContextAccessFilter(ctx, handlers.AccessFilterOptions{})
	if err != nil {
		return davyflixlive.Viewer{}, catalogProblem(err, "query")
	}
	return davyflixlive.Viewer{UserID: owner.UserID, ProfileID: owner.ProfileID, Filter: filter}, nil
}

func (reg *Registry) visibleLibraryChannels(ctx context.Context, owner iptv.Owner) ([]davyflixlive.VisibleChannel, *Problem) {
	if reg.deps.DavyFlixLive == nil {
		return nil, nil
	}
	channels, err := reg.deps.DavyFlixLive.VisibleChannels(ctx, davyflixlive.Viewer{UserID: owner.UserID, ProfileID: owner.ProfileID})
	if err != nil {
		return nil, serviceProblem(err)
	}
	return channels, nil
}

// liveLineup is what the profile sees in Live TV: the library channels it may
// see, then its own IPTV lineup without the groups an administrator hid. With
// library channels, a missing or failing IPTV source leaves just those;
// providerDown reports the failing one.
func (reg *Registry) liveLineup(ctx context.Context, owner iptv.Owner) (lineup *iptv.Lineup, providerDown bool, p *Problem) {
	library, p := reg.visibleLibraryChannels(ctx, owner)
	if p != nil {
		return nil, false, p
	}
	own, err := reg.deps.IPTV.Lineup(ctx, owner)
	switch {
	case err == nil:
	case len(library) > 0 && (errors.Is(err, iptv.ErrNotConfigured) || errors.Is(err, iptv.ErrUpstream)):
		own, providerDown = &iptv.Lineup{}, errors.Is(err, iptv.ErrUpstream)
	default:
		return nil, false, iptvProblem(err)
	}
	var hidden map[string]bool
	if reg.deps.DavyFlixLive != nil && len(own.Channels) > 0 {
		if hidden, err = reg.deps.DavyFlixLive.HiddenGroups(ctx, owner.UserID, owner.ProfileID); err != nil {
			return nil, false, serviceProblem(err)
		}
	}
	if len(library) == 0 && len(hidden) == 0 {
		return own, providerDown, nil
	}
	// The provider's lineup is shared with other requests: build a new one.
	out := &iptv.Lineup{
		Categories: make([]iptv.Category, 0, len(own.Categories)+1),
		Channels:   make([]iptv.Channel, 0, len(own.Channels)+len(library)),
	}
	if len(library) > 0 {
		out.Categories = append(out.Categories, iptv.Category{ID: davyflixlive.CategoryID, Name: davyflixlive.CategoryName, Count: len(library)})
	}
	for _, c := range library {
		out.Channels = append(out.Channels, iptv.Channel{ID: c.ID, Number: c.Number, Name: c.Name, LogoURL: c.LogoURL,
			CategoryID: davyflixlive.CategoryID, Library: true, Color: c.Color})
	}
	for _, c := range own.Categories {
		if !hidden[c.ID] {
			out.Categories = append(out.Categories, c)
		}
	}
	for _, c := range own.Channels {
		if !hidden[c.CategoryID] {
			out.Channels = append(out.Channels, c)
		}
	}
	return out, providerDown, nil
}

// liveGuide is the guide of lineup: the profile's own, without channels it
// does not see, and what its library channels play between from and to.
// images signs the artwork of what is on now.
func (reg *Registry) liveGuide(ctx context.Context, owner iptv.Owner, lineup *iptv.Lineup, from, to time.Time, images bool) (iptv.Guide, *Problem) {
	var libraryIDs []string
	own := false
	for _, ch := range lineup.Channels {
		if ch.Library {
			libraryIDs = append(libraryIDs, ch.ID)
		} else {
			own = true
		}
	}
	guide := iptv.Guide{}
	if own {
		read, err := reg.deps.IPTV.Guide(ctx, owner)
		if err != nil {
			return nil, iptvProblem(err)
		}
		guide = read
	}
	if len(libraryIDs) == 0 {
		return guide, nil
	}
	viewer, p := reg.liveViewer(ctx, owner)
	if p != nil {
		return nil, p
	}
	programmes, err := reg.deps.DavyFlixLive.Guide(ctx, viewer, libraryIDs, from, to)
	if err != nil {
		return nil, serviceProblem(err)
	}
	var urls map[string]string
	if images {
		on := make([]*davyflixlive.Programme, 0, len(programmes))
		for _, list := range programmes {
			if current, _ := davyflixlive.NowNext(list, from); current != nil {
				on = append(on, current)
			}
		}
		urls = reg.liveImages(ctx, on)
	}
	// The own guide is cached and shared: add to a copy.
	merged := make(iptv.Guide, len(guide)+len(programmes))
	maps.Copy(merged, guide)
	for id, list := range programmes {
		out := make([]iptv.Programme, len(list))
		for i := range list {
			out[i] = liveProgramme(&list[i], urls)
		}
		merged[id] = out
	}
	return merged, nil
}

func liveProgramme(p *davyflixlive.Programme, urls map[string]string) iptv.Programme {
	return iptv.Programme{Title: p.Title, Subtitle: p.Subtitle, Description: p.Description, Category: p.Category,
		Start: p.Start, Stop: p.End, ContentID: p.ContentID, ImageURL: urls[p.ImagePath]}
}

// liveImages signs the artwork of programmes, by path.
func (reg *Registry) liveImages(ctx context.Context, programmes []*davyflixlive.Programme) map[string]string {
	if reg.deps.DavyFlixLiveImages == nil {
		return nil
	}
	paths := map[string][]string{}
	for _, p := range programmes {
		if p != nil && p.ImagePath != "" {
			paths[p.ImageType] = append(paths[p.ImageType], p.ImagePath)
		}
	}
	urls := map[string]string{}
	for kind, list := range paths {
		maps.Copy(urls, reg.deps.DavyFlixLiveImages.PresignImageURLs(ctx, list, kind, "medium"))
	}
	return urls
}

// libraryChannelVisible answers not found unless the profile sees the library
// channel.
func (reg *Registry) libraryChannelVisible(ctx context.Context, owner iptv.Owner, channelID string) *Problem {
	channels, p := reg.visibleLibraryChannels(ctx, owner)
	if p != nil {
		return p
	}
	for _, c := range channels {
		if c.ID == channelID {
			return nil
		}
	}
	return iptvProblem(iptv.ErrChannelNotFound)
}

// ownChannelVisible answers not found for a channel of the profile's own
// source whose group an administrator hid from it.
func (reg *Registry) ownChannelVisible(ctx context.Context, owner iptv.Owner, channelID string) *Problem {
	if reg.deps.DavyFlixLive == nil {
		return nil
	}
	hidden, err := reg.deps.DavyFlixLive.HiddenGroups(ctx, owner.UserID, owner.ProfileID)
	if err != nil {
		return serviceProblem(err)
	}
	if len(hidden) == 0 {
		return nil
	}
	lineup, err := reg.deps.IPTV.Lineup(ctx, owner)
	if err != nil {
		return iptvProblem(err)
	}
	if ch, ok := lineup.Find(channelID); ok && hidden[ch.CategoryID] {
		return iptvProblem(iptv.ErrChannelNotFound)
	}
	return nil
}

// DavyFlixLiveOnAir is what a library channel plays now. A client plays
// file_id with startPlayback from start_position and asks again at until.
type DavyFlixLiveOnAir struct {
	ChannelID     string         `json:"channel_id" example:"dfl-4f1c"`
	Status        string         `json:"status" enum:"on_air,unavailable" doc:"unavailable: nothing this profile can play is on now" example:"on_air"`
	Programme     *IPTVProgramme `json:"programme,omitempty" doc:"What is on now"`
	Next          *IPTVProgramme `json:"next,omitempty" doc:"What follows"`
	FileID        ID             `json:"file_id,omitempty" doc:"The version to play: the first one of the title for this profile" example:"481"`
	StartPosition float64        `json:"start_position" doc:"Seconds into the title the channel is at, at server_time" example:"1312.4"`
	Until         Instant        `json:"until" doc:"When to ask again: the end of the programme, or the start of the next one" example:"2026-12-26T20:41:00.000Z"`
	ServerTime    Instant        `json:"server_time" example:"2026-12-26T20:02:12.000Z"`
}

// DavyFlixLiveOnAirInput is the getDavyFlixLiveOnAir request.
type DavyFlixLiveOnAirInput struct {
	IPTVChannelInput
	Upcoming bool `query:"upcoming" doc:"Answer for the programme after the one on now, as if it had just started. A player uses this shortly before a programme ends to have the next one ready"`
}

// DavyFlixLiveOnAirOutput is the getDavyFlixLiveOnAir response.
type DavyFlixLiveOnAirOutput struct{ Body DavyFlixLiveOnAir }

func (reg *Registry) getDavyFlixLiveOnAir(ctx context.Context, in *DavyFlixLiveOnAirInput) (*DavyFlixLiveOnAirOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	if reg.deps.DavyFlixLive == nil || reg.deps.Watch == nil {
		return nil, unavailable("DavyFlix Live")
	}
	viewer, p := reg.liveViewer(ctx, owner)
	if p != nil {
		return nil, p
	}
	air, err := reg.deps.DavyFlixLive.OnAir(ctx, viewer, in.ChannelID)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	position := 0.0
	switch {
	case in.Upcoming:
		air.Now, air.Next = air.Next, nil
		if air.Now != nil {
			air.Until = air.Now.End
		}
	case air.Now != nil:
		position = air.ServerTime.Sub(air.Now.Start).Seconds()
	}
	urls := reg.liveImages(ctx, []*davyflixlive.Programme{air.Now})
	programme := func(p *davyflixlive.Programme) *IPTVProgramme {
		if p == nil {
			return nil
		}
		converted := liveProgramme(p, urls)
		return iptvProgramme(&converted)
	}
	body := DavyFlixLiveOnAir{
		ChannelID: in.ChannelID, Status: "unavailable", Programme: programme(air.Now), Next: programme(air.Next),
		Until: NewInstant(air.Until), ServerTime: NewInstant(air.ServerTime),
	}
	if air.Now == nil {
		return &DavyFlixLiveOnAirOutput{Body: body}, nil
	}
	// The version is chosen now, as the title's own page would: the streams
	// of a virtual library change between the guide and the tune-in.
	detail, err := reg.deps.Watch.WatchDetail(ctx, owner.UserID, owner.ProfileID, air.Now.ContentID, viewer.Filter)
	if err != nil {
		var problem *Problem
		if err = watchDetailProblem(err); !errors.As(err, &problem) || problem.Status != http.StatusNotFound {
			return nil, err
		}
		return &DavyFlixLiveOnAirOutput{Body: body}, nil
	}
	if len(detail.Versions) == 0 {
		return &DavyFlixLiveOnAirOutput{Body: body}, nil
	}
	body.Status = "on_air"
	body.FileID = IDFromInt(int64(detail.Versions[0].FileID))
	body.StartPosition = position
	return &DavyFlixLiveOnAirOutput{Body: body}, nil
}

func davyflixLiveProblem(err error) *Problem {
	switch {
	case errors.Is(err, davyflixlive.ErrNotFound):
		return NewProblem(TypeNotFound, "Channel not found.")
	case errors.Is(err, davyflixlive.ErrProfileNotFound):
		return NewProblem(TypeNotFound, "Profile not found.")
	case errors.Is(err, davyflixlive.ErrInvalid):
		return NewProblem(TypeValidationFailed, strings.TrimPrefix(err.Error(), "davyflixlive: "))
	}
	return serviceProblem(err)
}
