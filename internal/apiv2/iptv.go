package apiv2

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Silo-Server/silo-server/internal/davyflixlive"
	"github.com/Silo-Server/silo-server/internal/iptv"
)

// DavyFlix fork: Live TV / IPTV. Each profile configures its own provider
// (Xtream Codes or M3U + XMLTV); every operation here acts on the acting
// profile's source only, so profiles never see each other's channels,
// credentials, or streams. The play and logo routes authorize by a token in
// the path, which the profile-scoped stream and channel operations mint.
// See CLAUDE.md, "Live TV / IPTV".

const (
	tagIPTV = "iptv"

	pathIPTVSource       = Prefix + "/iptv/source"
	pathIPTVSourceTest   = Prefix + "/iptv/source/test"
	pathIPTVCategories   = Prefix + "/iptv/categories"
	pathIPTVChannels     = Prefix + "/iptv/channels"
	pathIPTVChannelTune  = Prefix + "/iptv/channels/{channel_id}/stream"
	pathIPTVGuide        = Prefix + "/iptv/guide"
	pathIPTVFavorites    = Prefix + "/iptv/favorites"
	pathIPTVFavorite     = Prefix + "/iptv/favorites/{channel_id}"
	pathIPTVRecents      = Prefix + "/iptv/recent"
	pathIPTVRecent       = Prefix + "/iptv/recent/{channel_id}"
	pathIPTVPlay         = Prefix + "/iptv/play/{token}"
	pathIPTVLogo         = Prefix + "/iptv/logos/{token}"
	iptvPlayPrefix       = Prefix + "/iptv/play/"
	iptvLogoPrefix       = Prefix + "/iptv/logos/"
	iptvMaxGuideChannels = 300
)

// IPTVService is the Live TV backend (internal/iptv.Service).
type IPTVService interface {
	Source(ctx context.Context, o iptv.Owner) (iptv.SourceView, error)
	SaveSource(ctx context.Context, o iptv.Owner, in iptv.SourceInput) (iptv.SourceView, error)
	DeleteSource(ctx context.Context, o iptv.Owner) error
	Test(ctx context.Context, o iptv.Owner, in *iptv.SourceInput) (iptv.TestResult, error)
	Lineup(ctx context.Context, o iptv.Owner) (*iptv.Lineup, error)
	Guide(ctx context.Context, o iptv.Owner) (iptv.Guide, error)
	Tune(ctx context.Context, o iptv.Owner, channelID, device string) (iptv.Stream, error)
	Favorites(ctx context.Context, o iptv.Owner) ([]string, error)
	SetFavorite(ctx context.Context, o iptv.Owner, channelID string, favorite bool) error
	AddLibraryFavorite(ctx context.Context, o iptv.Owner, channelID string) error
	Recents(ctx context.Context, o iptv.Owner) ([]string, error)
	MarkWatched(ctx context.Context, o iptv.Owner, channelID string) error
	MarkLibraryWatched(ctx context.Context, o iptv.Owner, channelID string) error
	ClearRecents(ctx context.Context, o iptv.Owner) error
	LogoToken(logoURL string) string
	ServePlay(w http.ResponseWriter, r *http.Request, token string)
	ServeLogo(w http.ResponseWriter, r *http.Request, token string)
}

// IPTVSource describes the acting profile's provider without its secrets:
// the password is never returned, and M3U and XMLTV addresses (which often
// embed credentials) are reduced to their host.
type IPTVSource struct {
	Configured  bool     `json:"configured" doc:"Whether the profile has a provider configured" example:"true"`
	Kind        string   `json:"kind,omitempty" enum:"xtream,m3u" doc:"Provider type; absent when not configured" example:"xtream"`
	ServerURL   string   `json:"server_url,omitempty" doc:"Xtream Codes server address as stored; not validated as a URI" example:"http://provider.example:8080"`
	Username    string   `json:"username,omitempty" doc:"Xtream Codes username" example:"davy"`
	HasPassword bool     `json:"has_password" doc:"Whether an Xtream Codes password is stored" example:"true"`
	HasM3UURL   bool     `json:"has_m3u_url" doc:"Whether an M3U playlist address is stored" example:"false"`
	M3UHost     string   `json:"m3u_host,omitempty" doc:"Host of the stored M3U playlist address" example:"lists.example"`
	HasXMLTVURL bool     `json:"has_xmltv_url" doc:"Whether a separate XMLTV guide address is stored" example:"false"`
	XMLTVHost   string   `json:"xmltv_host,omitempty" doc:"Host of the stored XMLTV guide address" example:"epg.example"`
	UpdatedAt   *Instant `json:"updated_at,omitempty" doc:"When the source last changed" example:"2026-11-29T10:00:00.000Z"`
}

// IPTVSourceOutput is the getIPTVSource and updateIPTVSource response.
type IPTVSourceOutput struct {
	Body IPTVSource
}

// IPTVSourceUpdate sets the acting profile's provider. An omitted password,
// m3u_url or xmltv_url keeps the stored value; an empty string clears it.
type IPTVSourceUpdate struct {
	Kind      string  `json:"kind" enum:"xtream,m3u" doc:"Provider type" example:"xtream"`
	ServerURL string  `json:"server_url,omitempty" maxLength:"2048" doc:"Xtream Codes server address (host:port or http(s) URL); checked by the server, not validated as a URI" example:"http://provider.example:8080"`
	Username  string  `json:"username,omitempty" maxLength:"512" doc:"Xtream Codes username" example:"davy"`
	Password  *string `json:"password,omitempty" nullable:"false" maxLength:"512" doc:"Xtream Codes password; omitted keeps the stored one" example:"secret"`
	M3UURL    *string `json:"m3u_url,omitempty" nullable:"false" maxLength:"4096" doc:"M3U playlist address; omitted keeps the stored one; checked by the server, not validated as a URI" example:"https://lists.example/get.php?type=m3u_plus"`
	XMLTVURL  *string `json:"xmltv_url,omitempty" nullable:"false" maxLength:"4096" doc:"XMLTV guide address; omitted keeps the stored one, empty uses the provider's own guide; checked by the server, not validated as a URI" example:"https://epg.example/guide.xml.gz"`
}

func (u IPTVSourceUpdate) input() iptv.SourceInput {
	return iptv.SourceInput{
		Kind: iptv.Kind(u.Kind), ServerURL: u.ServerURL, Username: u.Username,
		Password: u.Password, M3UURL: u.M3UURL, XMLTVURL: u.XMLTVURL,
	}
}

// IPTVSourceUpdateInput is the updateIPTVSource request.
type IPTVSourceUpdateInput struct {
	Body IPTVSourceUpdate
}

// IPTVSourceTestInput is the testIPTVSource request; without a body the
// stored source is tested.
type IPTVSourceTestInput struct {
	Body *IPTVSourceUpdate `required:"false"`
}

// IPTVSourceTestResult reports whether a provider works with the given
// settings. A provider failure is ok false with a message, not an error.
type IPTVSourceTestResult struct {
	OK                bool     `json:"ok" doc:"Whether the provider answered and listed live channels" example:"true"`
	Message           string   `json:"message" doc:"Safe summary of the result or the failure" example:"812 live channels in 37 categories"`
	ChannelCount      int      `json:"channel_count" example:"812"`
	CategoryCount     int      `json:"category_count" example:"37"`
	HasGuide          bool     `json:"has_guide" doc:"Whether a programme guide source is known" example:"true"`
	AccountStatus     string   `json:"account_status,omitempty" doc:"Subscription status the Xtream panel reports" example:"Active"`
	ExpiresAt         *Instant `json:"expires_at,omitempty" doc:"Subscription end the Xtream panel reports" example:"2027-06-01T00:00:00.000Z"`
	MaxConnections    int      `json:"max_connections,omitempty" doc:"Concurrent streams the subscription allows" example:"2"`
	ActiveConnections int      `json:"active_connections,omitempty" doc:"Streams open on the subscription now" example:"0"`
}

// IPTVSourceTestOutput is the testIPTVSource response.
type IPTVSourceTestOutput struct {
	Body IPTVSourceTestResult
}

// IPTVCategory is a channel group of the profile's lineup.
type IPTVCategory struct {
	ID           string `json:"id" example:"x12"`
	Name         string `json:"name" example:"NL | Sport"`
	Region       string `json:"region,omitempty" doc:"Country or region tag read from the group name" example:"NL"`
	ChannelCount int    `json:"channel_count" example:"24"`
}

// IPTVCategoryCollection lists the lineup's categories in provider order.
type IPTVCategoryCollection struct {
	Collection[IPTVCategory]
	Regions []string `json:"regions" doc:"Distinct region tags, most channels first" example:"[\"NL\",\"DE\"]"`
}

// IPTVCategoryCollectionOutput is the listIPTVCategories response.
type IPTVCategoryCollectionOutput struct {
	Body IPTVCategoryCollection
}

// IPTVProgramme is one guide entry.
type IPTVProgramme struct {
	Title       string  `json:"title" example:"NOS Journaal"`
	Subtitle    string  `json:"subtitle,omitempty" example:"Achtuurjournaal"`
	Description string  `json:"description,omitempty" example:"Het laatste nieuws."`
	Category    string  `json:"category,omitempty" example:"News"`
	Start       Instant `json:"start" example:"2026-11-29T19:00:00.000Z"`
	End         Instant `json:"end" example:"2026-11-29T19:30:00.000Z"`
	ContentID   string  `json:"content_id,omitempty" doc:"The movie or episode that is on; only on DavyFlix Live channels" example:"movie-603"`
	ImageURL    string  `json:"image_url,omitempty" format:"uri-reference" doc:"Presigned, short-lived. Artwork of the programme on now, in channel lists; only on DavyFlix Live channels" example:"/api/v2/images/still.jpg"`
}

// IPTVChannel is a live channel with what is on now and next.
type IPTVChannel struct {
	ID         string         `json:"id" example:"x1042"`
	Kind       string         `json:"kind" enum:"iptv,library" doc:"iptv: a channel of the profile's own provider, played with getIPTVChannelStream. library: a DavyFlix Live channel built from the library, played by starting the title getDavyFlixLiveOnAir names" example:"iptv"`
	Color      string         `json:"color,omitempty" doc:"Accent color of a library channel" example:"#10b981"`
	Number     int            `json:"number,omitempty" example:"1"`
	Name       string         `json:"name" example:"NPO 1 HD"`
	LogoURL    string         `json:"logo_url,omitempty" format:"uri-reference" doc:"Same-origin path of the channel logo" example:"/api/v2/iptv/logos/aHR0cHM6Ly9leGFtcGxlLm9yZy9sb2dvLnBuZw.c2ln"`
	CategoryID string         `json:"category_id" example:"x12"`
	HasGuide   bool           `json:"has_guide" doc:"Whether the guide lists programmes for the channel" example:"true"`
	IsFavorite bool           `json:"is_favorite" doc:"Whether the acting profile marked the channel as a favorite" example:"false"`
	Now        *IPTVProgramme `json:"now,omitempty" doc:"The programme airing now"`
	Next       *IPTVProgramme `json:"next,omitempty" doc:"The programme after it"`
}

// IPTVChannelCollection lists the lineup's channels in provider order.
type IPTVChannelCollection struct {
	Collection[IPTVChannel]
	ProviderUnavailable bool `json:"provider_unavailable" doc:"The profile's own provider could not be read, so only DavyFlix Live channels are listed" example:"false"`
}

// IPTVChannelListInput filters listIPTVChannels.
type IPTVChannelListInput struct {
	CategoryID string `query:"category_id" maxLength:"128" doc:"Only channels of this category" example:"x12"`
	Region     string `query:"region" maxLength:"8" doc:"Only channels of categories with this region tag" example:"NL"`
	Query      string `query:"q" maxLength:"200" doc:"Case-insensitive match on channel name or current programme title" example:"npo"`
	Favorites  bool   `query:"favorites" doc:"Only the acting profile's favorite channels" example:"false"`
	Recent     bool   `query:"recent" doc:"Only the channels the acting profile watched recently, newest first" example:"false"`
}

// IPTVChannelCollectionOutput is the listIPTVChannels response.
type IPTVChannelCollectionOutput struct {
	Body IPTVChannelCollection
}

// IPTVGuideInput addresses guide rows.
type IPTVGuideInput struct {
	ChannelIDs string `query:"channel_ids" required:"true" maxLength:"16384" doc:"Comma-separated channel ids, at most 300" example:"x1042,x1043"`
	Hours      int    `query:"hours" minimum:"1" maximum:"36" default:"6" doc:"Hours of guide from the start of the current hour" example:"6"`
}

// IPTVGuideRow is one channel's programmes.
type IPTVGuideRow struct {
	ChannelID  string          `json:"channel_id" example:"x1042"`
	Programmes []IPTVProgramme `json:"programmes" doc:"Programmes overlapping the window, in start order"`
}

// IPTVGuide is the getIPTVGuide body.
type IPTVGuide struct {
	Collection[IPTVGuideRow]
	Start Instant `json:"start" doc:"Window start" example:"2026-11-29T19:00:00.000Z"`
	End   Instant `json:"end" doc:"Window end" example:"2026-11-30T01:00:00.000Z"`
}

// IPTVGuideOutput is the getIPTVGuide response.
type IPTVGuideOutput struct {
	Body IPTVGuide
}

// IPTVChannelInput addresses one channel.
type IPTVChannelInput struct {
	ChannelID string `path:"channel_id" maxLength:"128" doc:"The channel" example:"x1042"`
}

// IPTVStream is a tune-in: same-origin URLs that work without an
// Authorization header, for the web player and native players (ExoPlayer,
// MPV, VLC) alike, until expires_at.
type IPTVStream struct {
	ChannelID        string  `json:"channel_id" example:"x1042"`
	HLSURL           string  `json:"hls_url,omitempty" format:"uri-reference" doc:"HLS playlist path; absent when the provider offers no HLS form" example:"/api/v2/iptv/play/AbC.m3u8"`
	TSURL            string  `json:"ts_url,omitempty" format:"uri-reference" doc:"MPEG-TS stream path; absent when the provider offers no TS form" example:"/api/v2/iptv/play/DeF.ts"`
	TimeshiftURL     string  `json:"timeshift_url,omitempty" format:"uri-reference" doc:"HLS playlist of the last part of ts_url, to pause and rewind with. It has content from the moment ts_url is being played and as long as either is; absent when the server does not buffer the channel" example:"/api/v2/iptv/play/GhI.m3u8"`
	TimeshiftSeconds int     `json:"timeshift_seconds,omitempty" doc:"How far back timeshift_url goes at most" example:"1800"`
	ExpiresAt        Instant `json:"expires_at" doc:"When the URLs stop working" example:"2026-11-30T03:00:00.000Z"`
}

// IPTVStreamInput addresses a channel to tune in to.
type IPTVStreamInput struct {
	IPTVChannelInput
	DeviceID string `header:"X-Vio-Device-Id" maxLength:"128" doc:"The client's stable device identifier. The channel this device watched before is let go at once, for providers that allow one connection; absent uses the login session" example:"tv-1"`
}

// IPTVStreamOutput is the getIPTVChannelStream response.
type IPTVStreamOutput struct {
	Body IPTVStream
}

// IPTVFavorite is one of the acting profile's favorite channels.
type IPTVFavorite struct {
	ChannelID string `json:"channel_id" doc:"Channel id from listIPTVChannels" example:"x1042"`
}

// IPTVFavoriteCollection lists the profile's favorite channels, oldest
// first. It can name channels the provider no longer lists.
type IPTVFavoriteCollection struct {
	Collection[IPTVFavorite]
}

// IPTVFavoriteCollectionOutput is the listIPTVFavorites response.
type IPTVFavoriteCollectionOutput struct {
	Body IPTVFavoriteCollection
}

// IPTVRecent is a channel the acting profile watched recently.
type IPTVRecent struct {
	ChannelID string `json:"channel_id" doc:"Channel id from listIPTVChannels" example:"x1042"`
}

// IPTVRecentCollection lists the profile's recently watched channels, newest
// first, at most 50. It can name channels the provider no longer lists.
type IPTVRecentCollection struct {
	Collection[IPTVRecent]
}

// IPTVRecentCollectionOutput is the listIPTVRecents response.
type IPTVRecentCollectionOutput struct {
	Body IPTVRecentCollection
}

func registerIPTV(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, pathIPTVSource, "getIPTVSource", tagIPTV,
			"Get the acting profile's Live TV provider, without its password."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}, reg.getIPTVSource)
	put := Operation{
		Operation: humaOp(http.MethodPut, pathIPTVSource, "updateIPTVSource", tagIPTV,
			"Set the acting profile's Live TV provider: an Xtream Codes login, or an M3U playlist with an optional XMLTV guide. Credentials are stored encrypted."),
		Class: ClassProfileScoped, ServiceBacked: true, DemoRestricted: true,
		RetrySafety: RetrySafetyNaturalIdempotent,
	}
	put.Errors = []int{http.StatusUnprocessableEntity}
	Register(reg, put, reg.updateIPTVSource)
	Register(reg, Operation{
		Operation: humaOp(http.MethodDelete, pathIPTVSource, "deleteIPTVSource", tagIPTV,
			"Remove the acting profile's Live TV provider and its credentials."),
		Class: ClassProfileScoped, ServiceBacked: true, DemoRestricted: true,
		RetrySafety: RetrySafetyNaturalIdempotent,
	}, reg.deleteIPTVSource)
	test := Operation{
		Operation: humaOp(http.MethodPost, pathIPTVSourceTest, "testIPTVSource", tagIPTV,
			"Test a Live TV provider: sign in and load its live channels. With a body the given settings are tested (omitted secrets fall back to the stored ones); without one the stored source is. Nothing is saved."),
		Class: ClassProfileScoped, ServiceBacked: true, DemoRestricted: true,
		RetrySafety: RetrySafetyNaturalIdempotent, BlankBodyIsAbsent: true,
	}
	test.Errors = []int{http.StatusConflict, http.StatusUnprocessableEntity}
	Register(reg, test, reg.testIPTVSource)

	cats := Operation{
		Operation: humaOp(http.MethodGet, pathIPTVCategories, "listIPTVCategories", tagIPTV,
			"List the live channel categories of the acting profile's provider. Movies and series are left out."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}
	cats.Errors = []int{http.StatusConflict}
	Register(reg, cats, reg.listIPTVCategories)
	channels := Operation{
		Operation: humaOp(http.MethodGet, pathIPTVChannels, "listIPTVChannels", tagIPTV,
			"List the acting profile's live channels with logos and what is on now and next."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}
	channels.Errors = []int{http.StatusConflict}
	Register(reg, channels, reg.listIPTVChannels)
	guide := Operation{
		Operation: humaOp(http.MethodGet, pathIPTVGuide, "getIPTVGuide", tagIPTV,
			"Get the programme guide of the given channels from the start of the current hour."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}
	guide.Errors = []int{http.StatusConflict}
	Register(reg, guide, reg.getIPTVGuide)
	tune := Operation{
		Operation: humaOp(http.MethodGet, pathIPTVChannelTune, "getIPTVChannelStream", tagIPTV,
			"Get playable same-origin URLs (HLS and MPEG-TS) for a channel. The URLs carry their own short-lived authorization, so native players can open them directly."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}
	tune.Errors = []int{http.StatusNotFound, http.StatusConflict}
	Register(reg, tune, reg.getIPTVChannelStream)

	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, pathIPTVFavorites, "listIPTVFavorites", tagIPTV,
			"List the acting profile's favorite Live TV channels, oldest first. Web and Android read the same list, so a favorite set on one shows on the other."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}, reg.listIPTVFavorites)
	addFav := viewerNoContentMutation(humaOp(http.MethodPut, pathIPTVFavorite, "addIPTVFavorite", tagIPTV,
		"Mark a channel of the acting profile's lineup as a favorite. Marking one twice changes nothing."))
	addFav.Errors = []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity}
	Register(reg, addFav, reg.addIPTVFavorite)
	Register(reg, viewerNoContentMutation(humaOp(http.MethodDelete, pathIPTVFavorite, "deleteIPTVFavorite", tagIPTV,
		"Unmark a favorite channel. Unmarking one that is not a favorite changes nothing.")),
		reg.deleteIPTVFavorite)

	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, pathIPTVRecents, "listIPTVRecents", tagIPTV,
			"List the Live TV channels the acting profile watched recently, newest first. Web and Android share the list."),
		Class: ClassProfileScoped, ServiceBacked: true,
	}, reg.listIPTVRecents)
	addRecent := viewerNoContentMutation(humaOp(http.MethodPut, pathIPTVRecent, "addIPTVRecent", tagIPTV,
		"Record that the acting profile watched a channel of its lineup: it moves to the front of the recently watched channels. Clients call this once a channel has played for a few seconds, so zapping past a channel does not count."))
	addRecent.Errors = []int{http.StatusNotFound, http.StatusConflict}
	Register(reg, addRecent, reg.addIPTVRecent)
	Register(reg, viewerNoContentMutation(humaOp(http.MethodDelete, pathIPTVRecents, "clearIPTVRecents", tagIPTV,
		"Forget the acting profile's recently watched channels.")),
		reg.clearIPTVRecents)

	registerIPTVRaw(reg)
}

func registerIPTVRaw(reg *Registry) {
	tokenParam := &huma.Param{Name: "token", In: paramInPath, Required: true,
		Description: "Opaque stream token from getIPTVChannelStream or a rewritten playlist, with a container suffix such as .m3u8 or .ts.",
		Schema:      &huma.Schema{Type: huma.TypeString}}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		id := "playIPTVStream"
		if method == http.MethodHead {
			id = "headIPTVStream"
		}
		op := Operation{Operation: humaOp(method, pathIPTVPlay, id, tagIPTV,
			"Relay a Live TV stream from the profile's provider. HLS playlists are rewritten so every child playlist, key and segment is served by this route; MPEG-TS and segments stream through."),
			Class: ClassPublic, ServiceBacked: true}
		op.Parameters = []*huma.Param{tokenParam, {Name: "Range", In: paramInHeader, Schema: &huma.Schema{Type: huma.TypeString}}}
		media := map[string]*huma.MediaType{
			"application/vnd.apple.mpegurl": {Schema: &huma.Schema{Type: huma.TypeString}},
			"video/mp2t":                    {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
		}
		ok := &huma.Response{Description: "Playlist or media bytes"}
		partial := &huma.Response{Description: "Partial media bytes"}
		if method == http.MethodGet {
			ok.Content, partial.Content = media, media
		}
		op.Responses = map[string]*huma.Response{
			"200": ok, "206": partial,
			"404": {Description: "Unknown or expired token, or the provider has no such stream"},
			"502": {Description: "The provider failed"},
			"503": {Description: "Live TV is not available"},
		}
		RegisterRaw(reg, RawOperation{Operation: op, Protocol: "iptv-stream",
			Reason: "Live media and HLS playlists are byte streams relayed as they arrive; the sealed path token authorizes players that send no Authorization header."},
			http.HandlerFunc(reg.serveIPTVPlay))
	}
	logo := Operation{Operation: humaOp(http.MethodGet, pathIPTVLogo, "getIPTVLogo", tagIPTV,
		"Read a channel logo from the provider through the server, so http logos load on an https page."),
		Class: ClassPublic, ServiceBacked: true}
	logo.Parameters = []*huma.Param{{Name: "token", In: paramInPath, Required: true, Description: "Signed logo token from listIPTVChannels.", Schema: &huma.Schema{Type: huma.TypeString}}}
	logo.Responses = map[string]*huma.Response{
		"200": {Description: "Logo image", Content: map[string]*huma.MediaType{"image/*": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}}},
		"404": {Description: "Unknown token or logo unavailable"},
		"503": {Description: "Live TV is not available"},
	}
	RegisterRaw(reg, RawOperation{Operation: logo, Protocol: "iptv-logo", Reason: "Image bytes bypass JSON encoding; the signed path token authorizes image elements."},
		http.HandlerFunc(reg.serveIPTVLogo))
}

func (reg *Registry) serveIPTVPlay(w http.ResponseWriter, r *http.Request) {
	if reg.deps.IPTV == nil {
		writeProblem(w, r, unavailable("Live TV"))
		return
	}
	reg.deps.IPTV.ServePlay(w, r, strings.TrimPrefix(r.URL.Path, iptvPlayPrefix))
}

func (reg *Registry) serveIPTVLogo(w http.ResponseWriter, r *http.Request) {
	if reg.deps.IPTV == nil {
		writeProblem(w, r, unavailable("Live TV"))
		return
	}
	reg.deps.IPTV.ServeLogo(w, r, strings.TrimPrefix(r.URL.Path, iptvLogoPrefix))
}

// iptvOwner resolves the acting profile.
func (reg *Registry) iptvOwner(ctx context.Context) (iptv.Owner, *Problem) {
	if reg.deps.IPTV == nil {
		return iptv.Owner{}, unavailable("Live TV")
	}
	claims := claimsFrom(ctx)
	profileID := profileFrom(ctx)
	if claims == nil || profileID == "" {
		return iptv.Owner{}, NewProblem(TypeAuthenticationRequired, "Authentication is required.")
	}
	return iptv.Owner{UserID: claims.UserID, ProfileID: profileID}, nil
}

// iptvProblem maps service failures. Provider errors never carry the
// provider URL, which can embed the profile's credentials.
func iptvProblem(err error) *Problem {
	switch {
	case errors.Is(err, iptv.ErrNotConfigured):
		return NewProblem(TypeCapabilityNotConfigured, "No Live TV provider is set up for this profile.")
	case errors.Is(err, iptv.ErrChannelNotFound):
		return NewProblem(TypeNotFound, "Channel not found.")
	case errors.Is(err, iptv.ErrTooManyFavorites):
		return NewProblem(TypeValidationFailed, "This profile already has the maximum number of favorite channels.")
	case errors.Is(err, iptv.ErrInvalidSource):
		return NewProblem(TypeValidationFailed, strings.TrimPrefix(err.Error(), "iptv: "))
	case errors.Is(err, iptv.ErrUpstream):
		return NewProblem(TypeDependencyUnavailable, "The Live TV provider is not reachable right now.").WithRetryAfter(30).withCause(err)
	}
	return serviceProblem(err)
}

func iptvSourceBody(v iptv.SourceView) IPTVSource {
	out := IPTVSource{
		Configured: v.Configured, Kind: string(v.Kind), ServerURL: v.ServerURL, Username: v.Username,
		HasPassword: v.HasPassword, HasM3UURL: v.HasM3UURL, M3UHost: v.M3UHost,
		HasXMLTVURL: v.HasXMLTVURL, XMLTVHost: v.XMLTVHost,
	}
	if v.Configured && !v.UpdatedAt.IsZero() {
		at := NewInstant(v.UpdatedAt)
		out.UpdatedAt = &at
	}
	return out
}

func (reg *Registry) getIPTVSource(ctx context.Context, _ *struct{}) (*IPTVSourceOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	view, err := reg.deps.IPTV.Source(ctx, owner)
	if err != nil {
		return nil, iptvProblem(err)
	}
	return &IPTVSourceOutput{Body: iptvSourceBody(view)}, nil
}

func (reg *Registry) updateIPTVSource(ctx context.Context, in *IPTVSourceUpdateInput) (*IPTVSourceOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	view, err := reg.deps.IPTV.SaveSource(ctx, owner, in.Body.input())
	if err != nil {
		return nil, iptvProblem(err)
	}
	return &IPTVSourceOutput{Body: iptvSourceBody(view)}, nil
}

func (reg *Registry) deleteIPTVSource(ctx context.Context, _ *struct{}) (*struct{}, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	if err := reg.deps.IPTV.DeleteSource(ctx, owner); err != nil {
		return nil, iptvProblem(err)
	}
	return &struct{}{}, nil
}

func (reg *Registry) testIPTVSource(ctx context.Context, in *IPTVSourceTestInput) (*IPTVSourceTestOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	var src *iptv.SourceInput
	if in.Body != nil {
		v := in.Body.input()
		src = &v
	}
	res, err := reg.deps.IPTV.Test(ctx, owner, src)
	if err != nil {
		return nil, iptvProblem(err)
	}
	body := IPTVSourceTestResult{
		OK: res.OK, Message: res.Message, ChannelCount: res.ChannelCount,
		CategoryCount: res.CategoryCount, HasGuide: res.HasGuide,
	}
	if a := res.Account; a != nil {
		body.AccountStatus = a.Status
		body.MaxConnections = a.MaxConnections
		body.ActiveConnections = a.ActiveCons
		if a.ExpiresAt != nil {
			at := NewInstant(*a.ExpiresAt)
			body.ExpiresAt = &at
		}
	}
	return &IPTVSourceTestOutput{Body: body}, nil
}

func (reg *Registry) listIPTVCategories(ctx context.Context, _ *struct{}) (*IPTVCategoryCollectionOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	lineup, _, p := reg.liveLineup(ctx, owner)
	if p != nil {
		return nil, p
	}
	items := make([]IPTVCategory, 0, len(lineup.Categories))
	for _, c := range lineup.Categories {
		items = append(items, IPTVCategory{ID: c.ID, Name: c.Name, Region: c.Region, ChannelCount: c.Count})
	}
	return &IPTVCategoryCollectionOutput{Body: IPTVCategoryCollection{
		Collection: NewCollection(items), Regions: NonNil(lineup.Regions()),
	}}, nil
}

func iptvProgramme(p *iptv.Programme) *IPTVProgramme {
	if p == nil {
		return nil
	}
	return &IPTVProgramme{
		Title: p.Title, Subtitle: p.Subtitle, Description: p.Description, Category: p.Category,
		Start: NewInstant(p.Start), End: NewInstant(p.Stop),
		ContentID: p.ContentID, ImageURL: p.ImageURL,
	}
}

func (reg *Registry) iptvLogoPath(logoURL string) string {
	if tok := reg.deps.IPTV.LogoToken(logoURL); tok != "" {
		return iptvLogoPrefix + tok
	}
	return ""
}

func (reg *Registry) listIPTVChannels(ctx context.Context, in *IPTVChannelListInput) (*IPTVChannelCollectionOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	now := time.Now()
	lineup, providerDown, p := reg.liveLineup(ctx, owner)
	if p != nil {
		return nil, p
	}
	guide, p := reg.liveGuide(ctx, owner, lineup, now, now.Add(24*time.Hour), true)
	if p != nil {
		return nil, p
	}
	inRegion := map[string]bool{}
	if in.Region != "" {
		for _, c := range lineup.Categories {
			if strings.EqualFold(c.Region, in.Region) {
				inRegion[c.ID] = true
			}
		}
	}
	favIDs, err := reg.deps.IPTV.Favorites(ctx, owner)
	if err != nil {
		return nil, iptvProblem(err)
	}
	favorite := make(map[string]bool, len(favIDs))
	for _, id := range favIDs {
		favorite[id] = true
	}
	var recentRank map[string]int
	if in.Recent {
		recentIDs, err := reg.deps.IPTV.Recents(ctx, owner)
		if err != nil {
			return nil, iptvProblem(err)
		}
		recentRank = make(map[string]int, len(recentIDs))
		for i, id := range recentIDs {
			recentRank[id] = i
		}
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	items := make([]IPTVChannel, 0, len(lineup.Channels))
	for _, ch := range lineup.Channels {
		if in.CategoryID != "" && ch.CategoryID != in.CategoryID {
			continue
		}
		if in.Region != "" && !inRegion[ch.CategoryID] {
			continue
		}
		if in.Favorites && !favorite[ch.ID] {
			continue
		}
		if _, ok := recentRank[ch.ID]; in.Recent && !ok {
			continue
		}
		progs := guide[ch.ID]
		cur, next := iptv.NowNext(progs, now)
		if query != "" && !strings.Contains(strings.ToLower(ch.Name), query) &&
			(cur == nil || !strings.Contains(strings.ToLower(cur.Title), query)) {
			continue
		}
		kind := "iptv"
		if ch.Library {
			kind = "library"
		}
		items = append(items, IPTVChannel{
			Kind: kind, Color: ch.Color,
			ID: ch.ID, Number: ch.Number, Name: ch.Name, LogoURL: reg.iptvLogoPath(ch.LogoURL),
			CategoryID: ch.CategoryID, HasGuide: len(progs) > 0, IsFavorite: favorite[ch.ID],
			Now: iptvProgramme(cur), Next: iptvProgramme(next),
		})
	}
	if in.Recent {
		sort.SliceStable(items, func(i, j int) bool { return recentRank[items[i].ID] < recentRank[items[j].ID] })
	}
	return &IPTVChannelCollectionOutput{Body: IPTVChannelCollection{Collection: NewCollection(items), ProviderUnavailable: providerDown}}, nil
}

func (reg *Registry) getIPTVGuide(ctx context.Context, in *IPTVGuideInput) (*IPTVGuideOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	ids := strings.FieldsFunc(in.ChannelIDs, func(r rune) bool { return r == ',' || r == ' ' })
	if len(ids) == 0 || len(ids) > iptvMaxGuideChannels {
		return nil, NewProblem(TypeValidationFailed, "channel_ids must name between 1 and 300 channels.").
			WithErrors(ProblemError{Location: "query.channel_ids", Code: "out_of_range", Detail: "expected 1 to 300 comma-separated channel ids"})
	}
	hours := in.Hours
	if hours <= 0 {
		hours = 6
	}
	from := time.Now().UTC().Truncate(time.Hour)
	to := from.Add(time.Duration(hours) * time.Hour)
	lineup, _, p := reg.liveLineup(ctx, owner)
	if p != nil {
		return nil, p
	}
	guide, p := reg.liveGuide(ctx, owner, lineup, from, to, false)
	if p != nil {
		return nil, p
	}
	seen := map[string]bool{}
	rows := make([]IPTVGuideRow, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		window := iptv.Window(guide[id], from, to)
		progs := make([]IPTVProgramme, 0, len(window))
		for i := range window {
			progs = append(progs, *iptvProgramme(&window[i]))
		}
		rows = append(rows, IPTVGuideRow{ChannelID: id, Programmes: progs})
	}
	return &IPTVGuideOutput{Body: IPTVGuide{Collection: NewCollection(rows), Start: NewInstant(from), End: NewInstant(to)}}, nil
}

func (reg *Registry) getIPTVChannelStream(ctx context.Context, in *IPTVStreamInput) (*IPTVStreamOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	if p := reg.ownChannelVisible(ctx, owner, in.ChannelID); p != nil {
		return nil, p
	}
	device := in.DeviceID
	if claims := claimsFrom(ctx); device == "" && claims != nil {
		device = claims.SessionID
	}
	stream, err := reg.deps.IPTV.Tune(ctx, owner, in.ChannelID, device)
	if err != nil {
		return nil, iptvProblem(err)
	}
	body := IPTVStream{ChannelID: in.ChannelID, ExpiresAt: NewInstant(stream.ExpiresAt)}
	if stream.HLSToken != "" {
		body.HLSURL = iptvPlayPrefix + stream.HLSToken
	}
	if stream.TSToken != "" {
		body.TSURL = iptvPlayPrefix + stream.TSToken
	}
	if stream.ShiftToken != "" {
		body.TimeshiftURL = iptvPlayPrefix + stream.ShiftToken
		body.TimeshiftSeconds = int(stream.ShiftWindow.Seconds())
	}
	return &IPTVStreamOutput{Body: body}, nil
}

func (reg *Registry) listIPTVFavorites(ctx context.Context, _ *struct{}) (*IPTVFavoriteCollectionOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	ids, err := reg.deps.IPTV.Favorites(ctx, owner)
	if err != nil {
		return nil, iptvProblem(err)
	}
	items := make([]IPTVFavorite, 0, len(ids))
	for _, id := range ids {
		items = append(items, IPTVFavorite{ChannelID: id})
	}
	return &IPTVFavoriteCollectionOutput{Body: IPTVFavoriteCollection{Collection: NewCollection(items)}}, nil
}

func (reg *Registry) addIPTVFavorite(ctx context.Context, in *IPTVChannelInput) (*struct{}, error) {
	return reg.setIPTVFavorite(ctx, in.ChannelID, true)
}

func (reg *Registry) deleteIPTVFavorite(ctx context.Context, in *IPTVChannelInput) (*struct{}, error) {
	return reg.setIPTVFavorite(ctx, in.ChannelID, false)
}

func (reg *Registry) setIPTVFavorite(ctx context.Context, channelID string, favorite bool) (*struct{}, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	set := reg.deps.IPTV.SetFavorite
	if favorite && davyflixlive.IsChannelID(channelID) {
		if p := reg.libraryChannelVisible(ctx, owner, channelID); p != nil {
			return nil, p
		}
		set = func(ctx context.Context, o iptv.Owner, id string, _ bool) error {
			return reg.deps.IPTV.AddLibraryFavorite(ctx, o, id)
		}
	} else if favorite {
		if p := reg.ownChannelVisible(ctx, owner, channelID); p != nil {
			return nil, p
		}
	}
	if err := set(ctx, owner, channelID, favorite); err != nil {
		return nil, iptvProblem(err)
	}
	return nil, nil
}

func (reg *Registry) listIPTVRecents(ctx context.Context, _ *struct{}) (*IPTVRecentCollectionOutput, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	ids, err := reg.deps.IPTV.Recents(ctx, owner)
	if err != nil {
		return nil, iptvProblem(err)
	}
	items := make([]IPTVRecent, 0, len(ids))
	for _, id := range ids {
		items = append(items, IPTVRecent{ChannelID: id})
	}
	return &IPTVRecentCollectionOutput{Body: IPTVRecentCollection{Collection: NewCollection(items)}}, nil
}

func (reg *Registry) addIPTVRecent(ctx context.Context, in *IPTVChannelInput) (*struct{}, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	mark := reg.deps.IPTV.MarkWatched
	if davyflixlive.IsChannelID(in.ChannelID) {
		if p := reg.libraryChannelVisible(ctx, owner, in.ChannelID); p != nil {
			return nil, p
		}
		mark = reg.deps.IPTV.MarkLibraryWatched
	} else if p := reg.ownChannelVisible(ctx, owner, in.ChannelID); p != nil {
		return nil, p
	}
	if err := mark(ctx, owner, in.ChannelID); err != nil {
		return nil, iptvProblem(err)
	}
	return nil, nil
}

func (reg *Registry) clearIPTVRecents(ctx context.Context, _ *struct{}) (*struct{}, error) {
	owner, p := reg.iptvOwner(ctx)
	if p != nil {
		return nil, p
	}
	if err := reg.deps.IPTV.ClearRecents(ctx, owner); err != nil {
		return nil, iptvProblem(err)
	}
	return nil, nil
}
