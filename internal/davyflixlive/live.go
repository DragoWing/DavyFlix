// Package davyflixlive is DavyFlix Live: 24/7 TV channels made from the
// library. An administrator says what a channel plays (genres, series,
// collections); the package lays its movies and episodes out back to back on
// a real timeline, which the Live TV guide shows beside each profile's own
// IPTV channels. Tuning in is ordinary playback started partway.
//
// It follows Silo's TV channels (docs/architecture/tv-channels.md upstream).
// The timeline names movies and episodes instead of files, because the
// streams of a virtual library (AIOStreams) come and go.
//
// See docs/architecture/live-tv.md.
package davyflixlive

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// ChannelIDPrefix starts every library channel's id, so ids never meet those
// of an IPTV source ("x…" and "m…") in favorites, recents and the guide.
const ChannelIDPrefix = "dfl-"

// CategoryID and CategoryName are the guide group library channels are in.
const (
	CategoryID   = "davyflix-live"
	CategoryName = "DavyFlix Live"
)

// IsChannelID reports a library channel's id.
func IsChannelID(id string) bool { return strings.HasPrefix(id, ChannelIDPrefix) }

// The orders a channel can play in.
const (
	// OrderShuffleShows mixes titles while each series runs in episode order.
	OrderShuffleShows = "shuffle_shows"
	OrderShuffle      = "shuffle"
	OrderOldest       = "oldest"
	OrderNewest       = "newest"
	OrderAdded        = "added"
	// OrderCollection follows the order of the rule's one collection.
	OrderCollection = "collection_order"
)

// How often a series comes up in OrderShuffleShows.
const (
	// BalanceEqual gives every series one turn a round, and the movies
	// together one.
	BalanceEqual = "equal"
	// BalanceByLength gives a series turns in proportion to its episodes, so
	// that everything plays about once a round.
	BalanceByLength = "by_length"
)

// Where a series that has not been on the channel yet starts.
const (
	StartFirst  = "first"
	StartRandom = "random"
)

// The access modes of a channel.
const (
	AccessEveryone = "everyone"
	AccessSelected = "selected"
)

// What of the selected titles a channel plays.
const (
	MediaAll    = "all"
	MediaMovies = "movies"
	MediaSeries = "series"
)

// The catalog's types of titles.
const (
	typeMovie  = "movie"
	typeSeries = "series"
)

// Bounds of a channel.
const (
	MaxChannels        = 200
	MaxNameLen         = 80
	MaxNumber          = 99999
	MaxEpisodesPerTurn = 10
	maxRuleEntries     = 100
	maxFilterGroups    = 10
	maxFilterRules     = 30
	maxMentions        = 10
	maxMentionLen      = 100
	firstNumber        = 9001
)

var (
	// ErrNotFound reports a channel that does not exist or that the profile
	// may not see; the two are not told apart.
	ErrNotFound = errors.New("davyflixlive: channel not found")
	// ErrInvalid reports a channel that cannot be saved.
	ErrInvalid = errors.New("davyflixlive: invalid channel")
	// ErrProfileNotFound reports a profile that does not exist.
	ErrProfileNotFound = errors.New("davyflixlive: profile not found")
)

// Rule says what a channel plays. Series and collections are its sources;
// without any, the whole library is. The other fields narrow the sources.
type Rule struct {
	Media         string   `json:"media"`
	Genres        []string `json:"genres,omitempty"`
	SeriesIDs     []string `json:"series_ids,omitempty"`
	CollectionIDs []string `json:"collection_ids,omitempty"`
	LibraryIDs    []int    `json:"library_ids,omitempty"`
	YearMin       int      `json:"year_min,omitempty"`
	YearMax       int      `json:"year_max,omitempty"`
	// SourcesAll keeps only the titles every series and collection named has.
	SourcesAll bool `json:"sources_all,omitempty"`
	// Match and Groups are a filter in the catalog's own rule language, the
	// one smart collections use: actor, studio, decade, rating and so on.
	Match  string               `json:"match,omitempty"`
	Groups []catalog.QueryGroup `json:"groups,omitempty"`
	// Seasons keeps only these seasons of a series named in SeriesIDs.
	Seasons map[string][]int `json:"seasons,omitempty"`
	// Specials plays season 0 too.
	Specials bool `json:"specials,omitempty"`
	// Mentions keeps the episodes whose title or description has one of
	// these words or phrases.
	Mentions []string `json:"mentions,omitempty"`
}

// filter is the rule's filter as the catalog runs it.
func (r Rule) filter() catalog.QueryDefinition {
	scope := map[string]string{MediaMovies: typeMovie, MediaSeries: typeSeries}[r.Media]
	return catalog.QueryDefinition{LibraryIDs: r.LibraryIDs, MediaScope: cmp.Or(scope, catalog.MediaScopeVideo), Match: r.Match, Groups: r.Groups}
}

// empty reports a rule that names nothing. It never means the whole library.
func (r Rule) empty() bool {
	return len(r.Genres) == 0 && len(r.SeriesIDs) == 0 && len(r.CollectionIDs) == 0 &&
		len(r.LibraryIDs) == 0 && r.YearMin == 0 && r.YearMax == 0 && !r.filter().HasCompleteRule()
}

func (r Rule) validateFilter() (Rule, error) {
	if len(r.Groups) == 0 {
		r.Match, r.Groups = "", nil
		return r, nil
	}
	rules := 0
	for _, group := range r.Groups {
		rules += len(group.Rules)
	}
	if len(r.Groups) > maxFilterGroups || rules > maxFilterRules {
		return r, fmt.Errorf("%w: at most %d groups and %d rules", ErrInvalid, maxFilterGroups, maxFilterRules)
	}
	filter := r.filter().Normalize()
	// What is different for each viewer (watched, favorite) cannot decide
	// what a channel plays for all of them.
	if err := filter.ValidateWithOptions(false, false); err != nil {
		return r, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	r.Match, r.Groups = filter.Match, filter.Groups
	return r, nil
}

func (r Rule) validateEpisodes() (Rule, error) {
	kept := map[string][]int{}
	for id, seasons := range r.Seasons {
		if !slices.Contains(r.SeriesIDs, id) || len(seasons) == 0 {
			continue
		}
		if len(seasons) > maxRuleEntries || slices.Min(seasons) < 0 {
			return r, fmt.Errorf("%w: unknown seasons", ErrInvalid)
		}
		seasons = slices.Sorted(slices.Values(seasons))
		kept[id] = slices.Compact(seasons)
	}
	r.Seasons = kept
	var mentions []string
	for _, words := range r.Mentions {
		if words = strings.TrimSpace(words); words != "" && !slices.Contains(mentions, words) {
			mentions = append(mentions, words)
		}
		if len(words) > maxMentionLen || strings.ContainsRune(words, 0) {
			return r, fmt.Errorf("%w: words of at most %d characters", ErrInvalid, maxMentionLen)
		}
	}
	if len(mentions) > maxMentions {
		return r, fmt.Errorf("%w: at most %d words or phrases", ErrInvalid, maxMentions)
	}
	r.Mentions = mentions
	return r, nil
}

func (r Rule) validate() (Rule, error) {
	if r.Media == "" {
		r.Media = MediaAll
	}
	if !slices.Contains([]string{MediaAll, MediaMovies, MediaSeries}, r.Media) {
		return r, fmt.Errorf("%w: unknown media", ErrInvalid)
	}
	for _, list := range []*[]string{&r.Genres, &r.SeriesIDs, &r.CollectionIDs} {
		kept := []string{}
		for _, v := range *list {
			if v = strings.TrimSpace(v); v != "" && !strings.ContainsRune(v, 0) && !slices.Contains(kept, v) {
				kept = append(kept, v)
			}
		}
		if len(kept) > maxRuleEntries {
			return r, fmt.Errorf("%w: at most %d genres, series or collections", ErrInvalid, maxRuleEntries)
		}
		*list = kept
	}
	if len(r.LibraryIDs) > maxRuleEntries {
		return r, fmt.Errorf("%w: too many libraries", ErrInvalid)
	}
	if r.YearMin < 0 || r.YearMax < 0 || r.YearMin > 9999 || r.YearMax > 9999 || (r.YearMax > 0 && r.YearMin > r.YearMax) {
		return r, fmt.Errorf("%w: the years are not a range", ErrInvalid)
	}
	var err error
	if r, err = r.validateFilter(); err != nil {
		return r, err
	}
	if r, err = r.validateEpisodes(); err != nil {
		return r, err
	}
	if r.empty() {
		return r, fmt.Errorf("%w: choose at least one genre, series, collection, library, year or filter", ErrInvalid)
	}
	return r, nil
}

// Channel is a library channel as an administrator edits it.
type Channel struct {
	ID              string
	Number          int
	Name            string
	Color           string
	LogoURL         string
	Enabled         bool
	Rule            Rule
	Ordering        string
	EpisodesPerTurn int
	// Balance and Start apply to OrderShuffleShows.
	Balance    string
	Start      string
	AccessMode string
	// Access are the profiles with their own answer over the access mode.
	Access    []ProfileAccess
	UpdatedAt time.Time

	// Reshuffle, on an update, draws a new order.
	Reshuffle bool

	seed     int64
	anchor   time.Time
	progress rotationState
}

// ProfileAccess is one profile's own answer for a channel.
type ProfileAccess struct {
	UserID    int
	ProfileID string
	Allowed   bool
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (c Channel) validate() (Channel, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len([]rune(c.Name)) > MaxNameLen || strings.ContainsRune(c.Name, 0) {
		return c, fmt.Errorf("%w: a name of at most %d characters is required", ErrInvalid, MaxNameLen)
	}
	if c.Number < 0 || c.Number > MaxNumber {
		return c, fmt.Errorf("%w: the number must be between 1 and %d", ErrInvalid, MaxNumber)
	}
	if c.Color != "" && !hexColor.MatchString(c.Color) {
		return c, fmt.Errorf("%w: the color must look like #10b981", ErrInvalid)
	}
	if c.LogoURL = strings.TrimSpace(c.LogoURL); c.LogoURL != "" {
		u, err := url.Parse(c.LogoURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(c.LogoURL) > 2048 {
			return c, fmt.Errorf("%w: the logo must be an http(s) address", ErrInvalid)
		}
	}
	if c.Ordering == "" {
		c.Ordering = OrderShuffleShows
	}
	if !slices.Contains([]string{OrderShuffleShows, OrderShuffle, OrderOldest, OrderNewest, OrderAdded, OrderCollection}, c.Ordering) {
		return c, fmt.Errorf("%w: unknown order", ErrInvalid)
	}
	if c.EpisodesPerTurn == 0 {
		c.EpisodesPerTurn = 1
	}
	if c.EpisodesPerTurn < 1 || c.EpisodesPerTurn > MaxEpisodesPerTurn {
		return c, fmt.Errorf("%w: between 1 and %d episodes in a row", ErrInvalid, MaxEpisodesPerTurn)
	}
	c.Balance, c.Start = cmp.Or(c.Balance, BalanceEqual), cmp.Or(c.Start, StartFirst)
	if c.Balance != BalanceEqual && c.Balance != BalanceByLength || c.Start != StartFirst && c.Start != StartRandom {
		return c, fmt.Errorf("%w: unknown way to take turns", ErrInvalid)
	}
	if c.AccessMode == "" {
		c.AccessMode = AccessEveryone
	}
	if c.AccessMode != AccessEveryone && c.AccessMode != AccessSelected {
		return c, fmt.Errorf("%w: unknown access mode", ErrInvalid)
	}
	var err error
	if c.Rule, err = c.Rule.validate(); err != nil {
		return c, err
	}
	if c.Ordering == OrderCollection && (len(c.Rule.CollectionIDs) != 1 || len(c.Rule.SeriesIDs) > 0) {
		return c, fmt.Errorf("%w: the collection's order needs one collection as the only source", ErrInvalid)
	}
	return c, nil
}

// Viewer is the profile a guide or tune is for. Filter is its catalog access,
// the same one the catalog and playback use.
type Viewer struct {
	UserID    int
	ProfileID string
	Filter    catalog.AccessFilter
}

// Programme is one slot of a channel's timeline.
type Programme struct {
	ContentID   string
	ItemID      string
	Title       string
	Subtitle    string
	Description string
	Category    string
	Start, End  time.Time
	// ImagePath is the catalog path of the programme's artwork and ImageType
	// its kind; only Now fills them.
	ImagePath string
	ImageType string
}

// VisibleChannel is a channel as a viewer sees it.
type VisibleChannel struct {
	ID      string
	Number  int
	Name    string
	Color   string
	LogoURL string
}
