package apiv2

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"

	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/davyflixlive"
	"github.com/Silo-Server/silo-server/internal/iptv"
)

const (
	queryMatchAll = "all"
	queryMatchAny = "any"
)

// DavyFlixLiveRule says what a library channel plays.
type DavyFlixLiveRule struct {
	Media         string   `json:"media" enum:"all,movies,series" doc:"What is played of the selected titles" example:"all"`
	Genres        []string `json:"genres" maxItems:"100" doc:"Titles with any of these genres" example:"[\"Comedy\"]"`
	SeriesIDs     []string `json:"series_ids" maxItems:"100" doc:"These series; together with collection_ids the channel's sources" example:"[\"series-1100\"]"`
	CollectionIDs []string `json:"collection_ids" maxItems:"100" doc:"The titles of these library collections" example:"[\"col-1\"]"`
	LibraryIDs    []ID     `json:"library_ids" maxItems:"100" doc:"Only titles of these libraries" example:"[\"3\"]"`
	YearMin       int      `json:"year_min" minimum:"0" maximum:"9999" doc:"From this year; 0 for no limit" example:"1990"`
	YearMax       int      `json:"year_max" minimum:"0" maximum:"9999" doc:"Up to this year; 0 for no limit" example:"1999"`

	SourcesMatch string                 `json:"sources_match,omitempty" enum:"any,all" doc:"any, the default: a title of any series or collection named plays. all: only titles all of them have" example:"any"`
	Match        string                 `json:"match,omitempty" enum:"all,any" doc:"Whether a title must pass all of groups, the default, or any" example:"all"`
	Groups       []CatalogQueryGroup    `json:"groups,omitempty" maxItems:"10" doc:"Filter in the rule language of smart collections. Fields that differ per viewer are refused"`
	Seasons      []DavyFlixLiveRuleShow `json:"seasons,omitempty" maxItems:"100" doc:"Plays only these seasons of a series in series_ids"`
	Specials     bool                   `json:"specials,omitempty" doc:"Play specials (season 0) too" example:"false"`
	Mentions     []string               `json:"mentions,omitempty" maxItems:"10" doc:"Only episodes whose title or description has one of these words or phrases; films are not affected" example:"[\"Christmas\"]"`
}

// DavyFlixLiveRuleShow is the seasons of one series that a channel plays.
type DavyFlixLiveRuleShow struct {
	SeriesID string `json:"series_id" minLength:"1" maxLength:"200" example:"series-1100"`
	Seasons  []int  `json:"seasons" minItems:"1" maxItems:"100" example:"[1,2]"`
}

func (r DavyFlixLiveRule) rule() (davyflixlive.Rule, *Problem) {
	out := davyflixlive.Rule{Media: r.Media, Genres: r.Genres, SeriesIDs: r.SeriesIDs, CollectionIDs: r.CollectionIDs, YearMin: r.YearMin, YearMax: r.YearMax,
		SourcesAll: r.SourcesMatch == queryMatchAll, Match: r.Match, Specials: r.Specials, Mentions: r.Mentions}
	for _, g := range r.Groups {
		group := catalogpkg.QueryGroup{Match: g.Match, Rules: []catalogpkg.QueryRule{}}
		for _, rule := range g.Rules {
			group.Rules = append(group.Rules, catalogpkg.QueryRule{Field: rule.Field, Op: rule.Op, Value: rule.Value})
		}
		out.Groups = append(out.Groups, group)
	}
	for _, show := range r.Seasons {
		if out.Seasons == nil {
			out.Seasons = map[string][]int{}
		}
		out.Seasons[show.SeriesID] = show.Seasons
	}
	for _, id := range r.LibraryIDs {
		n, err := intOfID(id)
		if err != nil {
			return out, validationProblem("body.rule.library_ids", "invalid", "library_ids must name libraries.")
		}
		out.LibraryIDs = append(out.LibraryIDs, n)
	}
	return out, nil
}

// DavyFlixLiveChannelAccess is one profile's own answer for a channel.
type DavyFlixLiveChannelAccess struct {
	UserID    ID     `json:"user_id" example:"1"`
	ProfileID string `json:"profile_id" minLength:"1" maxLength:"128" example:"p-1"`
	Allowed   bool   `json:"allowed" example:"true"`
}

// DavyFlixLiveChannelWrite is a library channel as it is saved.
type DavyFlixLiveChannelWrite struct {
	Number          int                         `json:"number" minimum:"0" maximum:"99999" doc:"Channel number; 0 takes the next free one, or keeps the stored one" example:"9001"`
	Name            string                      `json:"name" minLength:"1" maxLength:"80" example:"Sitcoms 24/7"`
	Color           string                      `json:"color" maxLength:"7" doc:"Accent color as #rrggbb, or empty" example:"#10b981"`
	LogoURL         string                      `json:"logo_url" maxLength:"2048" doc:"http(s) address of a logo, or empty; checked by the server, not validated as a URI" example:""`
	Enabled         bool                        `json:"enabled" example:"true"`
	Rule            DavyFlixLiveRule            `json:"rule"`
	Ordering        string                      `json:"ordering" enum:"shuffle_shows,shuffle,oldest,newest,added,collection_order" doc:"shuffle_shows mixes the titles while each series runs in episode order. collection_order follows the rule's one collection" example:"shuffle_shows"`
	EpisodesPerTurn int                         `json:"episodes_per_turn" minimum:"1" maximum:"10" doc:"Episodes of a series in a row, for shuffle_shows" example:"2"`
	Balance         string                      `json:"balance,omitempty" enum:"equal,by_length" doc:"For shuffle_shows. equal, the default: every series gets one turn a round, and the films together one. by_length: a longer series comes up more often" example:"equal"`
	Start           string                      `json:"start,omitempty" enum:"first,random" doc:"For shuffle_shows: the episode a series that has not been on the channel starts at; default first" example:"first"`
	Reshuffle       bool                        `json:"reshuffle,omitempty" doc:"Draw a new order. Never set in an answer" example:"false"`
	AccessMode      string                      `json:"access_mode" enum:"everyone,selected" doc:"everyone: every profile except child profiles. selected: only profiles allowed in access" example:"everyone"`
	Access          []DavyFlixLiveChannelAccess `json:"access" maxItems:"2000" doc:"Profiles with their own answer over access_mode. Saving replaces the list"`
}

func (w DavyFlixLiveChannelWrite) channel() (davyflixlive.Channel, *Problem) {
	rule, p := w.Rule.rule()
	if p != nil {
		return davyflixlive.Channel{}, p
	}
	out := davyflixlive.Channel{Number: w.Number, Name: w.Name, Color: w.Color, LogoURL: w.LogoURL, Enabled: w.Enabled, Rule: rule,
		Ordering: w.Ordering, EpisodesPerTurn: w.EpisodesPerTurn, Balance: w.Balance, Start: w.Start, Reshuffle: w.Reshuffle, AccessMode: w.AccessMode}
	for _, a := range w.Access {
		user, err := intOfID(a.UserID)
		if err != nil {
			return out, validationProblem("body.access", "invalid", "access must name accounts and profiles.")
		}
		out.Access = append(out.Access, davyflixlive.ProfileAccess{UserID: user, ProfileID: a.ProfileID, Allowed: a.Allowed})
	}
	return out, nil
}

// DavyFlixLiveChannel is a library channel as an administrator reads it.
type DavyFlixLiveChannel struct {
	ID string `json:"id" example:"dfl-4f1c"`
	DavyFlixLiveChannelWrite
	UpdatedAt Instant `json:"updated_at" example:"2026-12-26T10:00:00.000Z"`
}

func davyflixLiveChannel(c davyflixlive.Channel) DavyFlixLiveChannel {
	out := DavyFlixLiveChannel{ID: c.ID, UpdatedAt: NewInstant(c.UpdatedAt), DavyFlixLiveChannelWrite: DavyFlixLiveChannelWrite{
		Number: c.Number, Name: c.Name, Color: c.Color, LogoURL: c.LogoURL, Enabled: c.Enabled,
		Rule: DavyFlixLiveRule{Media: c.Rule.Media, Genres: NonNil(c.Rule.Genres), SeriesIDs: NonNil(c.Rule.SeriesIDs),
			CollectionIDs: NonNil(c.Rule.CollectionIDs), LibraryIDs: []ID{}, YearMin: c.Rule.YearMin, YearMax: c.Rule.YearMax,
			SourcesMatch: queryMatchAny, Match: c.Rule.Match, Specials: c.Rule.Specials, Mentions: c.Rule.Mentions},
		Ordering: c.Ordering, EpisodesPerTurn: c.EpisodesPerTurn, Balance: c.Balance, Start: c.Start, AccessMode: c.AccessMode, Access: []DavyFlixLiveChannelAccess{},
	}}
	if c.Rule.SourcesAll {
		out.Rule.SourcesMatch = queryMatchAll
	}
	for _, g := range c.Rule.Groups {
		group := CatalogQueryGroup{Match: g.Match, Rules: []CatalogQueryRule{}}
		for _, rule := range g.Rules {
			group.Rules = append(group.Rules, CatalogQueryRule{Field: rule.Field, Op: rule.Op, Value: rule.Value})
		}
		out.Rule.Groups = append(out.Rule.Groups, group)
	}
	for _, id := range slices.Sorted(maps.Keys(c.Rule.Seasons)) {
		out.Rule.Seasons = append(out.Rule.Seasons, DavyFlixLiveRuleShow{SeriesID: id, Seasons: c.Rule.Seasons[id]})
	}
	for _, id := range c.Rule.LibraryIDs {
		out.Rule.LibraryIDs = append(out.Rule.LibraryIDs, IDFromInt(int64(id)))
	}
	for _, a := range c.Access {
		out.Access = append(out.Access, DavyFlixLiveChannelAccess{UserID: IDFromInt(int64(a.UserID)), ProfileID: a.ProfileID, Allowed: a.Allowed})
	}
	return out
}

// DavyFlixLiveOption is something a channel's rule can name.
type DavyFlixLiveOption struct {
	ID      string `json:"id" example:"Comedy"`
	Name    string `json:"name" example:"Comedy"`
	Count   int    `json:"count" doc:"Titles in it; for a series, its episodes" example:"120"`
	Seasons []int  `json:"seasons,omitempty" doc:"Season numbers of a series, 0 for its specials" example:"[1,2]"`
}

func davyflixLiveOptions(in []davyflixlive.Option) []DavyFlixLiveOption {
	out := make([]DavyFlixLiveOption, 0, len(in))
	for _, o := range in {
		out = append(out, DavyFlixLiveOption{ID: o.ID, Name: o.Name, Count: o.Count, Seasons: o.Seasons})
	}
	return out
}

// DavyFlixLiveOptions are the genres, libraries and collections to choose from.
type DavyFlixLiveOptions struct {
	Genres      []DavyFlixLiveOption `json:"genres"`
	Libraries   []DavyFlixLiveOption `json:"libraries"`
	Collections []DavyFlixLiveOption `json:"collections"`
}

// DavyFlixLivePreview is what a rule would play.
type DavyFlixLivePreview struct {
	Movies        int                            `json:"movies" example:"12"`
	Series        int                            `json:"series" example:"4"`
	Episodes      int                            `json:"episodes" example:"310"`
	LengthSeconds int64                          `json:"length_seconds" doc:"How long the channel runs before it repeats" example:"620000"`
	Titles        []string                       `json:"titles" doc:"The first few titles, by name" example:"[\"Friends\"]"`
	Upcoming      []DavyFlixLivePreviewProgramme `json:"upcoming" doc:"How such a channel could begin; a saved channel draws its own order"`
}

// DavyFlixLivePreviewProgramme is one programme of a preview.
type DavyFlixLivePreviewProgramme struct {
	Title    string  `json:"title" example:"Friends"`
	Subtitle string  `json:"subtitle" doc:"Season, number and title of an episode, or empty" example:"S01E02 · The One with the Sonogram"`
	Start    Instant `json:"start" example:"2026-12-26T10:00:00.000Z"`
	End      Instant `json:"end" example:"2026-12-26T10:22:00.000Z"`
}

// DavyFlixLivePreviewWrite is a rule, and optionally how it is played.
type DavyFlixLivePreviewWrite struct {
	DavyFlixLiveRule
	Ordering        string `json:"ordering,omitempty" enum:"shuffle_shows,shuffle,oldest,newest,added,collection_order" example:"shuffle_shows"`
	EpisodesPerTurn int    `json:"episodes_per_turn,omitempty" minimum:"1" maximum:"10" example:"2"`
	Balance         string `json:"balance,omitempty" enum:"equal,by_length" example:"equal"`
	Start           string `json:"start,omitempty" enum:"first,random" example:"first"`
}

// DavyFlixLiveProfile is a profile and the library channels it sees.
type DavyFlixLiveProfile struct {
	UserID       ID       `json:"user_id" example:"1"`
	Username     string   `json:"username" example:"davy"`
	ProfileID    string   `json:"profile_id" example:"p-1"`
	Name         string   `json:"name" example:"Davy"`
	IsChild      bool     `json:"is_child" example:"false"`
	HasIPTV      bool     `json:"has_iptv" doc:"Whether the profile has its own IPTV source" example:"true"`
	ChannelIDs   []string `json:"channel_ids" doc:"The library channels the profile sees" example:"[\"dfl-4f1c\"]"`
	HiddenGroups int      `json:"hidden_groups" doc:"How many groups of its own IPTV source are hidden from it" example:"0"`
}

// DavyFlixLiveGroup is a group of a profile's own IPTV source. Only its name
// and size are read; the source's address and login are not.
type DavyFlixLiveGroup struct {
	ID           string `json:"id" example:"x12"`
	Name         string `json:"name" example:"NL | Sport"`
	ChannelCount int    `json:"channel_count" example:"24"`
	Hidden       bool   `json:"hidden" example:"false"`
}

// DavyFlixLiveProfileGroups are the IPTV groups of one profile.
type DavyFlixLiveProfileGroups struct {
	Groups      []DavyFlixLiveGroup `json:"groups"`
	Unavailable bool                `json:"unavailable" doc:"The profile's provider could not be read now" example:"false"`
}

// DavyFlixLiveProfileInput addresses one profile.
type DavyFlixLiveProfileInput struct {
	UserID    ID     `path:"user_id" example:"1"`
	ProfileID string `path:"profile_id" minLength:"1" maxLength:"128" example:"p-1"`
}

// DavyFlixLiveProfileWrite replaces what one profile sees.
type DavyFlixLiveProfileWrite struct {
	Channels     []DavyFlixLiveProfileChannel `json:"channels" maxItems:"200" doc:"The profile's answer per library channel; a channel left out keeps its answer"`
	HiddenGroups []string                     `json:"hidden_groups" maxItems:"5000" doc:"Every group of its own IPTV source to hide" example:"[\"x12\"]"`
}

// DavyFlixLiveProfileChannel is one channel's answer for the profile.
type DavyFlixLiveProfileChannel struct {
	ChannelID string `json:"channel_id" minLength:"1" maxLength:"128" example:"dfl-4f1c"`
	Allowed   bool   `json:"allowed" example:"true"`
}

type (
	DavyFlixLiveChannelsOutput struct {
		Body Collection[DavyFlixLiveChannel]
	}
	DavyFlixLiveChannelOutput struct{ Body DavyFlixLiveChannel }
	DavyFlixLiveCreateInput   struct{ Body DavyFlixLiveChannelWrite }
	DavyFlixLiveUpdateInput   struct {
		ChannelID string `path:"channel_id" minLength:"1" maxLength:"128" example:"dfl-4f1c"`
		Body      DavyFlixLiveChannelWrite
	}
	DavyFlixLiveDeleteInput struct {
		ChannelID string `path:"channel_id" minLength:"1" maxLength:"128" example:"dfl-4f1c"`
	}
	DavyFlixLivePreviewInput  struct{ Body DavyFlixLivePreviewWrite }
	DavyFlixLivePreviewOutput struct{ Body DavyFlixLivePreview }
	DavyFlixLiveOptionsOutput struct{ Body DavyFlixLiveOptions }
	DavyFlixLiveSeriesInput   struct {
		Query string   `query:"q" maxLength:"200" doc:"Part of the name" example:"friends"`
		IDs   []string `query:"ids,explode" maxItems:"100" doc:"Exactly these series, instead of a search" example:"series-1100"`
	}
	DavyFlixLiveSeriesOutput struct {
		Body Collection[DavyFlixLiveOption]
	}
	DavyFlixLiveProfilesOutput struct {
		Body Collection[DavyFlixLiveProfile]
	}
	DavyFlixLiveProfileGroupsOutput struct{ Body DavyFlixLiveProfileGroups }
	DavyFlixLiveProfileWriteInput   struct {
		DavyFlixLiveProfileInput
		Body DavyFlixLiveProfileWrite
	}
)

func registerDavyFlixLive(reg *Registry) {
	onAir := Operation{
		Operation: humaOp(http.MethodGet, pathDavyFlixLiveOnAir, "getDavyFlixLiveOnAir", tagIPTV,
			"Tune in to a DavyFlix Live channel: what it plays now and where in it the channel is. Start file_id with startPlayback at start_position with progress_persistence client, so watching a channel writes no resume point, and ask again at until."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}
	onAir.Errors = []int{http.StatusNotFound}
	Register(reg, onAir, reg.getDavyFlixLiveOnAir)

	read := func(path, id, summary string) Operation {
		return Operation{Operation: humaOp(http.MethodGet, path, id, tagDavyFlixLive, summary), Class: ClassActingAdmin, ServiceBacked: true}
	}
	write := func(method, path, id, summary string, safety RetrySafety, errs ...int) Operation {
		op := Operation{Operation: humaOp(method, path, id, tagDavyFlixLive, summary), Class: ClassActingAdmin, ServiceBacked: true,
			DemoRestricted: true, RetrySafety: safety}
		op.Errors = errs
		return op
	}
	Register(reg, read(pathDavyFlixLiveChannels, "listDavyFlixLiveChannels", "List the 24/7 channels built from the library (DavyFlix)."), reg.listDavyFlixLiveChannels)
	create := write(http.MethodPost, pathDavyFlixLiveChannels, "createDavyFlixLiveChannel",
		"Build a 24/7 channel from the library and lay out its programme (DavyFlix).", RetrySafetyNonRetryable, http.StatusUnprocessableEntity)
	create.DefaultStatus = http.StatusCreated
	Register(reg, create, reg.createDavyFlixLiveChannel)
	Register(reg, write(http.MethodPut, pathDavyFlixLiveChannel, "updateDavyFlixLiveChannel",
		"Replace a 24/7 channel. What is on air stays; what follows it is laid out anew (DavyFlix).", RetrySafetyNaturalIdempotent, http.StatusNotFound, http.StatusUnprocessableEntity), reg.updateDavyFlixLiveChannel)
	remove := write(http.MethodDelete, pathDavyFlixLiveChannel, "deleteDavyFlixLiveChannel",
		"Delete a 24/7 channel and its programme. The library is not touched (DavyFlix).", RetrySafetyNaturalIdempotent)
	remove.DefaultStatus = http.StatusNoContent
	Register(reg, remove, reg.deleteDavyFlixLiveChannel)
	Register(reg, write(http.MethodPost, pathDavyFlixLivePreview, "previewDavyFlixLiveRule",
		"Say what a channel rule selects, without saving anything (DavyFlix).", RetrySafetyNaturalIdempotent, http.StatusUnprocessableEntity), reg.previewDavyFlixLiveRule)
	Register(reg, read(pathDavyFlixLiveOptions, "getDavyFlixLiveOptions", "List the genres, libraries and collections a channel can be built from (DavyFlix)."), reg.getDavyFlixLiveOptions)
	Register(reg, read(pathDavyFlixLiveSeries, "searchDavyFlixLiveSeries", "Find series to build a channel from (DavyFlix)."), reg.searchDavyFlixLiveSeries)
	Register(reg, read(pathDavyFlixLiveProfiles, "listDavyFlixLiveProfiles", "List every profile with the 24/7 channels it sees (DavyFlix)."), reg.listDavyFlixLiveProfiles)
	groups := read(pathDavyFlixLiveProfileOne, "getDavyFlixLiveProfileGroups", "List the groups of a profile's own IPTV source by name and size, to choose which it sees (DavyFlix).")
	Register(reg, groups, reg.getDavyFlixLiveProfileGroups)
	access := write(http.MethodPut, pathDavyFlixLiveProfileOne, "updateDavyFlixLiveProfileAccess",
		"Set which 24/7 channels, and which groups of its own IPTV source, a profile sees (DavyFlix).", RetrySafetyNaturalIdempotent, http.StatusNotFound)
	access.DefaultStatus = http.StatusNoContent
	Register(reg, access, reg.updateDavyFlixLiveProfileAccess)
}

func (reg *Registry) davyflixLive() (DavyFlixLiveService, *Problem) {
	if reg.deps.DavyFlixLive == nil {
		return nil, unavailable("DavyFlix Live")
	}
	return reg.deps.DavyFlixLive, nil
}

func (reg *Registry) listDavyFlixLiveChannels(ctx context.Context, _ *struct{}) (*DavyFlixLiveChannelsOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	channels, err := live.Channels(ctx)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	items := make([]DavyFlixLiveChannel, 0, len(channels))
	for _, c := range channels {
		items = append(items, davyflixLiveChannel(c))
	}
	return &DavyFlixLiveChannelsOutput{Body: NewCollection(items)}, nil
}

func (reg *Registry) createDavyFlixLiveChannel(ctx context.Context, in *DavyFlixLiveCreateInput) (*DavyFlixLiveChannelOutput, error) {
	return reg.saveDavyFlixLiveChannel(ctx, "", in.Body)
}

func (reg *Registry) updateDavyFlixLiveChannel(ctx context.Context, in *DavyFlixLiveUpdateInput) (*DavyFlixLiveChannelOutput, error) {
	return reg.saveDavyFlixLiveChannel(ctx, in.ChannelID, in.Body)
}

func (reg *Registry) saveDavyFlixLiveChannel(ctx context.Context, id string, body DavyFlixLiveChannelWrite) (*DavyFlixLiveChannelOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	channel, p := body.channel()
	if p != nil {
		return nil, p
	}
	save := live.Create
	if id != "" {
		channel.ID, save = id, live.Update
	}
	saved, err := save(ctx, channel)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	return &DavyFlixLiveChannelOutput{Body: davyflixLiveChannel(saved)}, nil
}

func (reg *Registry) deleteDavyFlixLiveChannel(ctx context.Context, in *DavyFlixLiveDeleteInput) (*struct{}, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	if err := live.Delete(ctx, in.ChannelID); err != nil {
		return nil, davyflixLiveProblem(err)
	}
	return nil, nil
}

func (reg *Registry) previewDavyFlixLiveRule(ctx context.Context, in *DavyFlixLivePreviewInput) (*DavyFlixLivePreviewOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	rule, p := in.Body.rule()
	if p != nil {
		return nil, p
	}
	preview, err := live.Preview(ctx, davyflixlive.Channel{Rule: rule, Ordering: in.Body.Ordering, EpisodesPerTurn: in.Body.EpisodesPerTurn,
		Balance: in.Body.Balance, Start: in.Body.Start})
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	upcoming := make([]DavyFlixLivePreviewProgramme, 0, len(preview.Upcoming))
	for _, u := range preview.Upcoming {
		upcoming = append(upcoming, DavyFlixLivePreviewProgramme{Title: u.Title, Subtitle: u.Subtitle, Start: NewInstant(u.Start), End: NewInstant(u.End)})
	}
	return &DavyFlixLivePreviewOutput{Body: DavyFlixLivePreview{Movies: preview.Movies, Series: preview.Series, Episodes: preview.Episodes,
		LengthSeconds: int64(preview.Length.Seconds()), Titles: NonNil(preview.Titles), Upcoming: upcoming}}, nil
}

func (reg *Registry) getDavyFlixLiveOptions(ctx context.Context, _ *struct{}) (*DavyFlixLiveOptionsOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	options, err := live.Options(ctx)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	return &DavyFlixLiveOptionsOutput{Body: DavyFlixLiveOptions{Genres: davyflixLiveOptions(options.Genres),
		Libraries: davyflixLiveOptions(options.Libraries), Collections: davyflixLiveOptions(options.Collections)}}, nil
}

func (reg *Registry) searchDavyFlixLiveSeries(ctx context.Context, in *DavyFlixLiveSeriesInput) (*DavyFlixLiveSeriesOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	found, err := live.SearchSeries(ctx, in.Query, in.IDs)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	return &DavyFlixLiveSeriesOutput{Body: NewCollection(davyflixLiveOptions(found))}, nil
}

func (reg *Registry) listDavyFlixLiveProfiles(ctx context.Context, _ *struct{}) (*DavyFlixLiveProfilesOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	profiles, err := live.Profiles(ctx)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	items := make([]DavyFlixLiveProfile, 0, len(profiles))
	for _, v := range profiles {
		items = append(items, DavyFlixLiveProfile{UserID: IDFromInt(int64(v.UserID)), Username: v.Username, ProfileID: v.ProfileID,
			Name: v.Name, IsChild: v.IsChild, HasIPTV: v.HasIPTV, ChannelIDs: NonNil(v.ChannelIDs), HiddenGroups: v.HiddenCount})
	}
	return &DavyFlixLiveProfilesOutput{Body: NewCollection(items)}, nil
}

func (reg *Registry) getDavyFlixLiveProfileGroups(ctx context.Context, in *DavyFlixLiveProfileInput) (*DavyFlixLiveProfileGroupsOutput, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	user, err := intOfID(in.UserID)
	if err != nil {
		return nil, davyflixLiveProblem(davyflixlive.ErrProfileNotFound)
	}
	body := DavyFlixLiveProfileGroups{Groups: []DavyFlixLiveGroup{}}
	if reg.deps.IPTV == nil {
		return &DavyFlixLiveProfileGroupsOutput{Body: body}, nil
	}
	hidden, err := live.HiddenGroups(ctx, user, in.ProfileID)
	if err != nil {
		return nil, davyflixLiveProblem(err)
	}
	lineup, err := reg.deps.IPTV.Lineup(ctx, iptv.Owner{UserID: user, ProfileID: in.ProfileID})
	switch {
	case errors.Is(err, iptv.ErrNotConfigured):
		return &DavyFlixLiveProfileGroupsOutput{Body: body}, nil
	case errors.Is(err, iptv.ErrUpstream):
		body.Unavailable = true
		return &DavyFlixLiveProfileGroupsOutput{Body: body}, nil
	case err != nil:
		return nil, iptvProblem(err)
	}
	for _, c := range lineup.Categories {
		body.Groups = append(body.Groups, DavyFlixLiveGroup{ID: c.ID, Name: c.Name, ChannelCount: c.Count, Hidden: hidden[c.ID]})
	}
	return &DavyFlixLiveProfileGroupsOutput{Body: body}, nil
}

func (reg *Registry) updateDavyFlixLiveProfileAccess(ctx context.Context, in *DavyFlixLiveProfileWriteInput) (*struct{}, error) {
	live, p := reg.davyflixLive()
	if p != nil {
		return nil, p
	}
	user, err := intOfID(in.UserID)
	if err != nil {
		return nil, davyflixLiveProblem(davyflixlive.ErrProfileNotFound)
	}
	channels := make(map[string]bool, len(in.Body.Channels))
	for _, c := range in.Body.Channels {
		channels[c.ChannelID] = c.Allowed
	}
	if err := live.SetProfileAccess(ctx, user, in.ProfileID, channels, in.Body.HiddenGroups); err != nil {
		return nil, davyflixLiveProblem(err)
	}
	return nil, nil
}
