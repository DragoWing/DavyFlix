package davyflixcinema

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/netguard"
)

const (
	// pollEvery is how often the playing screens are read; positions reach
	// the database every 3 seconds, and a pause at once.
	pollEvery = time.Second
	// settingsEvery is how often the settings are read again.
	settingsEvery = 5 * time.Second
	// sendTimeout bounds one request to Home Assistant.
	sendTimeout = 5 * time.Second
	// silentAfter is when a player that stopped reporting no longer counts.
	silentAfter = "90 seconds"
	// deviceDays is how long ago a screen may have been used to be offered.
	deviceDays = "90 days"
)

// ErrNotConfigured means that no webhook is set.
var ErrNotConfigured = errors.New("davyflixcinema: no webhook configured")

// Settings reads server settings, decrypted.
type Settings interface {
	Get(ctx context.Context, key string) (string, error)
}

// Service reports screens to Home Assistant.
type Service struct {
	pool     *pgxpool.Pool
	settings Settings
	client   *http.Client
}

func NewService(pool *pgxpool.Pool, settings Settings) *Service {
	client := netguard.NewClient(sendTimeout)
	// The address is a secret; a redirect would hand the event elsewhere.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Service{pool: pool, settings: settings, client: client}
}

// Run follows the chosen screens until ctx ends. One process runs it.
func (s *Service) Run(ctx context.Context) {
	var (
		t       tracker
		webhook string
		devices []string
		readAt  time.Time
	)
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if time.Since(readAt) >= settingsEvery {
			readAt = time.Now()
			w, d, err := s.configured(ctx)
			if err != nil {
				slog.DebugContext(ctx, "davyflix cinema: settings not read", "error", err)
			} else {
				webhook, devices = w, d
			}
		}
		if webhook == "" || len(devices) == 0 {
			t = tracker{}
			continue
		}
		playing, err := s.playing(ctx, devices)
		if err != nil {
			// A database that is briefly away says nothing about the screens.
			slog.DebugContext(ctx, "davyflix cinema: screens not read", "error", err)
			continue
		}
		for _, e := range t.observe(time.Now(), devices, playing) {
			if err := s.sendRetry(ctx, webhook, e); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "davyflix cinema: Home Assistant not reached", "event", e.Name, "error", err)
			}
		}
	}
}

func (s *Service) configured(ctx context.Context) (webhook string, devices []string, err error) {
	if webhook, err = s.settings.Get(ctx, config.DavyFlixCinemaWebhookSettingKey); err != nil {
		return "", nil, err
	}
	value, err := s.settings.Get(ctx, config.DavyFlixCinemaDevicesSettingKey)
	if err != nil {
		return "", nil, err
	}
	list, err := config.ParseDavyFlixCinemaDevices(value)
	if err != nil {
		return "", nil, err
	}
	for _, d := range list {
		devices = append(devices, d.ID)
	}
	return webhook, devices, nil
}

// playing reads what the devices play, the latest session of each.
func (s *Service) playing(ctx context.Context, devices []string) (map[string]Playing, error) {
	//nolint:rowserrcheck // pgx.ForEachRow returns rows.Err
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (ps.device_id)
			ps.device_id,
			CASE WHEN e.content_id IS NULL THEN 'movie' ELSE 'episode' END,
			COALESCE(series.title, item.title, ''),
			COALESCE(ps.is_paused, false),
			COALESCE(ps.position_seconds, 0)::float8,
			COALESCE(ps.position_updated_at, ps.updated_at),
			COALESCE(NULLIF(ps.timeline_duration_seconds, 0), f.duration, 0)::float8,
			COALESCE(f.credits_start, 0)::float8
		FROM playback_sessions_sync ps
		LEFT JOIN media_files f ON f.id = ps.media_file_id
		LEFT JOIN episodes e ON e.content_id = f.episode_id
		LEFT JOIN media_items series ON series.content_id = e.series_id
		LEFT JOIN media_items item ON item.content_id = f.content_id
		WHERE ps.device_id = ANY($1) AND ps.updated_at > now() - interval '`+silentAfter+`'
		ORDER BY ps.device_id, ps.started_at DESC, ps.session_id`, devices)
	if err != nil {
		return nil, fmt.Errorf("davyflixcinema: query sessions: %w", err)
	}
	out := make(map[string]Playing)
	var p Playing
	_, err = pgx.ForEachRow(rows, []any{&p.DeviceID, &p.Type, &p.Title, &p.Paused, &p.Position, &p.PositionAt, &p.Duration, &p.CreditsStart}, func() error {
		out[p.DeviceID] = p
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("davyflixcinema: read sessions: %w", err)
	}
	return out, nil
}

// Device is a screen that can be chosen.
type Device struct {
	ID       string
	Name     string
	Platform string
	// Profiles are the names of the profiles that watched on it.
	Profiles   []string
	LastSeenAt time.Time
}

// Devices lists the screens used lately, the last used first.
func (s *Service) Devices(ctx context.Context) ([]Device, error) {
	rows, _ := s.pool.Query(ctx, `SELECT d.device_id,
			(array_agg(d.device_name ORDER BY d.last_seen_at DESC))[1],
			(array_agg(d.device_platform ORDER BY d.last_seen_at DESC))[1],
			array_agg(p.name ORDER BY d.last_seen_at DESC),
			max(d.last_seen_at)
		FROM user_devices d JOIN user_profiles p ON p.user_id = d.user_id AND p.id = d.profile_id
		WHERE d.last_seen_at > now() - interval '`+deviceDays+`'
		GROUP BY d.device_id ORDER BY max(d.last_seen_at) DESC, d.device_id LIMIT 200`)
	devices, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Device])
	if err != nil {
		return nil, fmt.Errorf("davyflixcinema: read devices: %w", err)
	}
	return devices, nil
}

// Test sends the test event, for which the blueprint dims the lamps briefly.
func (s *Service) Test(ctx context.Context) error {
	webhook, _, err := s.configured(ctx)
	if err != nil {
		return err
	}
	if webhook == "" {
		return ErrNotConfigured
	}
	return s.send(ctx, webhook, Event{Name: EventTest})
}

// payload is what Home Assistant receives as trigger.json.
type payload struct {
	Event  string `json:"event"`
	Device string `json:"device,omitempty"`
	Type   string `json:"type,omitempty"`
	Title  string `json:"title,omitempty"`
}

// sendRetry tries once more, so one lost request does not leave the lamps as
// they are.
func (s *Service) sendRetry(ctx context.Context, webhook string, e Event) error {
	err := s.send(ctx, webhook, e)
	if err == nil || ctx.Err() != nil {
		return err
	}
	return s.send(ctx, webhook, e)
}

// send posts one event. Its errors never name the address.
func (s *Service) send(ctx context.Context, webhook string, e Event) error {
	body, _ := json.Marshal(payload{Event: e.Name, Device: e.Playing.DeviceID, Type: e.Playing.Type, Title: e.Playing.Title}) // plain strings always encode
	// The administrator's own Home Assistant is usually on the local network.
	req, err := http.NewRequestWithContext(netguard.WithPrivateAccess(ctx), http.MethodPost, webhook, bytes.NewReader(body))
	if err != nil {
		return errors.New("the webhook address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("home assistant answered %d", resp.StatusCode)
	}
	return nil
}
