package iptv

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Cache lifetimes. Providers change lineups rarely and guides a few times a
// day; a source change gets a new cache key at once (Source.fingerprint).
// After lineupTTL or guideTTL a copy is still served at once while a fresh
// one is built in the background; keepTTL is how long the shared cache keeps
// a copy at all, and staleRetry how soon a failed rebuild is tried again.
const (
	lineupTTL    = time.Hour
	guideTTL     = 4 * time.Hour
	staleRetry   = 10 * time.Minute
	keepTTL      = 24 * time.Hour
	buildTimeout = 3 * time.Minute
	warmTimeout  = 5 * time.Minute
)

// SourceStore is the persistence the service needs; *Store implements it.
type SourceStore interface {
	Get(ctx context.Context, o Owner) (*Source, error)
	Put(ctx context.Context, o Owner, src Source) (*Source, error)
	Delete(ctx context.Context, o Owner) error
}

// FavoriteStore keeps each profile's favourite channels; *Store implements it.
type FavoriteStore interface {
	Favorites(ctx context.Context, o Owner) ([]string, error)
	AddFavorite(ctx context.Context, o Owner, channelID string) error
	RemoveFavorite(ctx context.Context, o Owner, channelID string) error
	ClearFavorites(ctx context.Context, o Owner) error
}

// MaxFavorites caps a profile's favourite channels, so one profile cannot
// grow the table without bound.
const MaxFavorites = 1000

// RecentStore keeps the channels each profile watched last; *Store
// implements it.
type RecentStore interface {
	Recents(ctx context.Context, o Owner) ([]string, error)
	AddRecent(ctx context.Context, o Owner, channelID string) error
	ClearRecents(ctx context.Context, o Owner) error
	ClearSourceRecents(ctx context.Context, o Owner) error
}

// MaxRecents is how many recently watched channels a profile keeps.
const MaxRecents = 50

// Service is DavyFlix's Live TV backend for one server.
type Service struct {
	store   SourceStore
	favs    FavoriteStore
	recents RecentStore
	cache   Cache
	memo    *memo
	fetch   *fetcher
	tokens  tokenCodec
	now     func() time.Time
	builds  singleflight.Group
	// refreshing holds the cache keys being rebuilt in the background.
	refreshing sync.Map
	// noWarm turns off background warm-ups (tests that count provider calls).
	noWarm bool
	// shift buffers the live channels being watched; nil when off.
	shift *timeshift
}

// Config wires a Service.
type Config struct {
	Store SourceStore
	// Favorites keeps favourite channels; nil turns favourites off.
	Favorites FavoriteStore
	// Recents keeps recently watched channels; nil turns them off.
	Recents RecentStore
	Cache   Cache
	// Tokens seals play tokens; required.
	Tokens Sealer
	// LogoKey signs logo URLs; required, and the same on every API node.
	LogoKey []byte
	// Client overrides the provider HTTP client (tests); nil uses the
	// SSRF-safe remote stream client.
	Client *http.Client
	// TimeshiftWindow is how far back a live channel can be rewound and
	// TimeshiftDir the scratch directory it is kept in; zero or nil is off.
	TimeshiftWindow time.Duration
	TimeshiftDir    func() string
}

// NewService builds the Live TV service.
func NewService(cfg Config) *Service {
	cache := cfg.Cache
	if cache == nil {
		cache = NewCache(nil)
	}
	s := &Service{
		store:   cfg.Store,
		favs:    cfg.Favorites,
		recents: cfg.Recents,
		cache:   cache,
		memo:    newMemo(),
		fetch:   newFetcher(cfg.Client),
		tokens:  tokenCodec{cipher: cfg.Tokens, logoKey: cfg.LogoKey},
		now:     time.Now,
	}
	s.shift = newTimeshift(cfg.TimeshiftWindow, cfg.TimeshiftDir, s.fetch)
	return s
}

// Source returns the profile's source description.
func (s *Service) Source(ctx context.Context, o Owner) (SourceView, error) {
	src, err := s.source(ctx, o)
	if errors.Is(err, ErrNotConfigured) {
		return SourceView{}, nil
	}
	if err != nil {
		return SourceView{}, err
	}
	return src.View(), nil
}

func (s *Service) source(ctx context.Context, o Owner) (*Source, error) {
	if !o.valid() {
		return nil, ErrNotConfigured
	}
	src, err := s.store.Get(ctx, o)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return nil, ErrNotConfigured
	}
	return src, nil
}

// SaveSource validates and stores the profile's source.
func (s *Service) SaveSource(ctx context.Context, o Owner, in SourceInput) (SourceView, error) {
	if !o.valid() {
		return SourceView{}, ErrNotConfigured
	}
	stored, err := s.store.Get(ctx, o)
	if err != nil {
		return SourceView{}, err
	}
	merged, err := merge(stored, in)
	if err != nil {
		return SourceView{}, err
	}
	saved, err := s.store.Put(ctx, o, merged)
	if err != nil {
		return SourceView{}, err
	}
	s.shift.forget(o)
	// Load the new lineup and guide now, so Live TV opens without waiting.
	s.warm(o)
	return saved.View(), nil
}

// DeleteSource forgets the profile's source.
func (s *Service) DeleteSource(ctx context.Context, o Owner) error {
	if !o.valid() {
		return ErrNotConfigured
	}
	if err := s.store.Delete(ctx, o); err != nil {
		return err
	}
	s.shift.forget(o)
	// Channel ids belong to the provider: another source would reuse them
	// for other channels.
	if s.favs != nil {
		if err := s.favs.ClearFavorites(ctx, o); err != nil {
			return err
		}
	}
	if s.recents != nil {
		return s.recents.ClearSourceRecents(ctx, o)
	}
	return nil
}

// warm builds the profile's lineup and guide in the background.
func (s *Service) warm(o Owner) {
	if s.noWarm {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), warmTimeout)
		defer cancel()
		_, _ = s.Guide(ctx, o)
	}()
}

// Recents returns the profile's recently watched channel ids, newest first.
func (s *Service) Recents(ctx context.Context, o Owner) ([]string, error) {
	if !o.valid() {
		return nil, ErrNotConfigured
	}
	if s.recents == nil {
		return []string{}, nil
	}
	ids, err := s.recents.Recents(ctx, o)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

// MarkWatched puts a channel of the profile's lineup at the front of its
// recently watched channels.
func (s *Service) MarkWatched(ctx context.Context, o Owner, channelID string) error {
	if !o.valid() || s.recents == nil {
		return ErrNotConfigured
	}
	lineup, err := s.Lineup(ctx, o)
	if err != nil {
		return err
	}
	if _, ok := lineup.Find(channelID); !ok {
		return ErrChannelNotFound
	}
	return s.recents.AddRecent(ctx, o, channelID)
}

// ClearRecents forgets the profile's recently watched channels.
func (s *Service) ClearRecents(ctx context.Context, o Owner) error {
	if !o.valid() || s.recents == nil {
		return ErrNotConfigured
	}
	return s.recents.ClearRecents(ctx, o)
}

// Favorites returns the profile's favourite channel ids, oldest first. Ids
// that are no longer in the lineup stay until removed, so a provider that
// briefly drops a channel does not lose the mark.
func (s *Service) Favorites(ctx context.Context, o Owner) ([]string, error) {
	if !o.valid() {
		return nil, ErrNotConfigured
	}
	if s.favs == nil {
		return []string{}, nil
	}
	ids, err := s.favs.Favorites(ctx, o)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

// SetFavorite marks or unmarks a channel of the profile's lineup. Marking
// checks the channel is in the lineup; unmarking does not, so a channel the
// provider removed can still be cleared.
func (s *Service) SetFavorite(ctx context.Context, o Owner, channelID string, favorite bool) error {
	if !o.valid() || s.favs == nil {
		return ErrNotConfigured
	}
	if !favorite {
		return s.favs.RemoveFavorite(ctx, o, channelID)
	}
	lineup, err := s.Lineup(ctx, o)
	if err != nil {
		return err
	}
	if _, ok := lineup.Find(channelID); !ok {
		return ErrChannelNotFound
	}
	return s.favs.AddFavorite(ctx, o, channelID)
}

// AddLibraryFavorite marks a DavyFlix Live channel, which is in no provider
// lineup: the caller has checked that the profile sees it.
func (s *Service) AddLibraryFavorite(ctx context.Context, o Owner, channelID string) error {
	if !o.valid() || s.favs == nil {
		return ErrNotConfigured
	}
	return s.favs.AddFavorite(ctx, o, channelID)
}

// MarkLibraryWatched is MarkWatched for a DavyFlix Live channel the caller
// has checked the profile sees.
func (s *Service) MarkLibraryWatched(ctx context.Context, o Owner, channelID string) error {
	if !o.valid() || s.recents == nil {
		return ErrNotConfigured
	}
	return s.recents.AddRecent(ctx, o, channelID)
}

// TestResult reports whether a source works.
type TestResult struct {
	OK            bool
	Message       string
	ChannelCount  int
	CategoryCount int
	HasGuide      bool
	Account       *Account
}

// Test connects to the provider with the given settings, or with the stored
// source when in is nil, and loads its lineup. Nothing is saved. A provider
// failure is a result with OK false, not an error.
func (s *Service) Test(ctx context.Context, o Owner, in *SourceInput) (TestResult, error) {
	if !o.valid() {
		return TestResult{}, ErrNotConfigured
	}
	stored, err := s.store.Get(ctx, o)
	if err != nil {
		return TestResult{}, err
	}
	var src Source
	switch {
	case in != nil:
		if src, err = merge(stored, *in); err != nil {
			return TestResult{}, err
		}
	case stored != nil:
		src = *stored
	default:
		return TestResult{}, ErrNotConfigured
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var res TestResult
	if src.Kind == KindXtream {
		acct, err := s.fetch.xtreamAccountInfo(ctx, &src)
		if acct.Status != "" || acct.ExpiresAt != nil {
			res.Account = &acct
		}
		if err != nil {
			res.Message = providerMessage(err)
			return res, nil
		}
	}
	lineup, guideURL, err := s.buildLineup(ctx, &src)
	if err != nil {
		res.Message = providerMessage(err)
		return res, nil
	}
	res.OK = true
	res.ChannelCount = len(lineup.Channels)
	res.CategoryCount = len(lineup.Categories)
	res.HasGuide = guideURL != ""
	res.Message = fmt.Sprintf("%d live channels in %d categories", res.ChannelCount, res.CategoryCount)
	return res, nil
}

// providerMessage turns a provider failure into a sentence safe to show:
// fetch errors never carry the URL (and with it the credentials).
func providerMessage(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "the provider did not answer in time"
	}
	msg := err.Error()
	msg = strings.TrimPrefix(msg, ErrUpstream.Error()+": ")
	return strings.TrimPrefix(msg, "iptv: ")
}

type cachedLineup struct {
	Lineup   Lineup `json:"l"`
	GuideURL string `json:"g,omitempty"`
}

// Lineup returns the profile's live channels, from cache when fresh.
func (s *Service) Lineup(ctx context.Context, o Owner) (*Lineup, error) {
	src, err := s.source(ctx, o)
	if err != nil {
		return nil, err
	}
	cl, err := s.lineup(ctx, o, src)
	if err != nil {
		return nil, err
	}
	return &cl.Lineup, nil
}

func (s *Service) lineup(ctx context.Context, o Owner, src *Source) (*cachedLineup, error) {
	return loadCached(s, ctx, cacheKey("lineup", o, src), lineupTTL, func(ctx context.Context) (*cachedLineup, bool, error) {
		lineup, guideURL, err := s.buildLineup(ctx, src)
		if err != nil {
			return nil, false, err
		}
		return &cachedLineup{Lineup: lineup, GuideURL: guideURL}, true, nil
	})
}

func (s *Service) buildLineup(ctx context.Context, src *Source) (Lineup, string, error) {
	switch src.Kind {
	case KindXtream:
		l, err := s.fetch.xtreamLineup(ctx, src)
		return l, src.guideURL(), err
	case KindM3U:
		resp, err := s.fetch.open(ctx, src.M3UURL, nil)
		if err != nil {
			return Lineup{}, "", err
		}
		defer func() { _ = resp.Body.Close() }()
		res, err := parseM3U(resp.Body)
		if err != nil {
			return Lineup{}, "", fmt.Errorf("%w: the playlist could not be read", ErrUpstream)
		}
		if len(res.Lineup.Channels) == 0 {
			return Lineup{}, "", fmt.Errorf("%w: the playlist has no live channels", ErrUpstream)
		}
		guide := src.guideURL()
		if guide == "" && checkHTTPURL(res.GuideURL, "url-tvg") == nil {
			guide = res.GuideURL
		}
		return res.Lineup, guide, nil
	}
	return Lineup{}, "", ErrNotConfigured
}

// Guide returns the profile's programme guide (lineup channel id → programmes).
// A missing or failing guide yields an empty guide, never an error, so the
// channel list still works without EPG.
func (s *Service) Guide(ctx context.Context, o Owner) (Guide, error) {
	src, err := s.source(ctx, o)
	if err != nil {
		return nil, err
	}
	cl, err := s.lineup(ctx, o, src)
	if err != nil {
		return nil, err
	}
	if cl.GuideURL == "" {
		return Guide{}, nil
	}
	g, err := loadCached(s, ctx, cacheKey("guide", o, src), guideTTL, func(ctx context.Context) (Guide, bool, error) {
		g := s.buildGuide(ctx, cl)
		return g, len(g) > 0, nil
	})
	if g == nil || err != nil {
		g = Guide{}
	}
	return g, nil
}

func (s *Service) buildGuide(ctx context.Context, cl *cachedLineup) Guide {
	resp, err := s.fetch.open(ctx, cl.GuideURL, nil)
	if err != nil {
		return Guide{}
	}
	defer func() { _ = resp.Body.Close() }()
	g, err := parseXMLTV(resp.Body, &cl.Lineup, s.now(), "")
	if err != nil {
		return Guide{}
	}
	return g
}

// Stream is a tune-in for one channel: play tokens for the HLS and MPEG-TS
// forms (TS may be empty), served by the play route.
type Stream struct {
	Channel  Channel
	HLSToken string
	TSToken  string
	// ShiftToken opens the playlist of the last ShiftWindow of the TS form,
	// while that is being watched; empty when the channel is not buffered.
	ShiftToken  string
	ShiftWindow time.Duration
	ExpiresAt   time.Time
}

// Tune mints play tokens for a channel of the profile's lineup. device names
// the device that tunes in, so its previous channel can be let go at once.
func (s *Service) Tune(ctx context.Context, o Owner, channelID, device string) (Stream, error) {
	lineup, err := s.Lineup(ctx, o)
	if err != nil {
		return Stream{}, err
	}
	ch, ok := lineup.Find(channelID)
	if !ok {
		return Stream{}, ErrChannelNotFound
	}
	expires := s.now().Add(streamTTL)
	mint := func(rawURL, kind string) (string, error) {
		if rawURL == "" {
			return "", nil
		}
		tok, err := s.tokens.mintPlay(playClaims{UserID: o.UserID, ProfileID: o.ProfileID, URL: rawURL, Kind: kind, Expires: expires.Unix(), Entry: true, Device: device})
		if err != nil {
			return "", err
		}
		ext := kind
		if ext == "" {
			ext = "ts"
		}
		return tok + "." + ext, nil
	}
	out := Stream{Channel: ch, ExpiresAt: expires}
	primaryKind := ch.Ext
	if out.HLSToken, err = mint(ch.URL, primaryKind); err != nil {
		return Stream{}, err
	}
	if ch.TSURL != "" {
		if out.TSToken, err = mint(ch.TSURL, "ts"); err != nil {
			return Stream{}, err
		}
	}
	if primaryKind != "m3u8" {
		// The provider's own address is not HLS: offer it as the TS form.
		out.TSToken, out.HLSToken = out.HLSToken, ""
	}
	if s.shift != nil && out.TSToken != "" {
		tsURL := ch.TSURL
		if primaryKind != "m3u8" {
			tsURL = ch.URL
		}
		tok, err := s.tokens.mintPlay(playClaims{UserID: o.UserID, ProfileID: o.ProfileID, URL: tsURL, Kind: kindShift, Expires: expires.Unix(), Device: device})
		if err != nil {
			return Stream{}, err
		}
		out.ShiftToken, out.ShiftWindow = tok+".m3u8", s.shift.window
	}
	return out, nil
}

// LogoToken signs a channel logo URL for the logo route; "" when the URL is
// not an http(s) address.
func (s *Service) LogoToken(logoURL string) string {
	if checkHTTPURL(logoURL, "logo") != nil {
		return ""
	}
	return s.tokens.mintLogo(logoURL)
}
