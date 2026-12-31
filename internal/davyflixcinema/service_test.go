package davyflixcinema

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDavyFlixCinemaReadsScreensDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO users (id, username, email, password_hash, role) VALUES (1, 'one', 'one@example.test', 'x', 'admin');
		INSERT INTO user_profiles (id, user_id, name, is_primary) VALUES ('a', 1, 'Ann', true), ('b', 1, 'Bob', false);
		INSERT INTO user_devices (user_id, profile_id, device_id, device_name, device_platform, last_seen_at) VALUES
			(1, 'a', 'tv', 'Shield', 'Android TV', now() - interval '1 hour'), (1, 'b', 'tv', 'Shield', 'Android TV', now()),
			(1, 'a', 'old', 'Old', 'Web', now() - interval '1 year');
		INSERT INTO media_folders (id, type, name) VALUES (7, 'series', 'Series'), (8, 'movies', 'Movies');
		INSERT INTO media_items (content_id, type, title, sort_title) VALUES ('film', 'movie', 'Film', 'film'), ('show', 'series', 'Show', 'show');
		INSERT INTO episodes (content_id, series_id, season_number, episode_number, title) VALUES ('show-1', 'show', 1, 1, 'One');
		INSERT INTO media_files (id, media_folder_id, file_path, content_id, episode_id, container, duration, credits_start) VALUES
			(1, 7, '/s/1.mkv', 'show', 'show-1', 'mkv', 1500, 1400), (2, 8, '/m/1.mkv', 'film', NULL, 'mkv', 6000, NULL);
		INSERT INTO playback_sessions_sync (session_id, user_id, profile_id, media_file_id, device_id, is_paused, position_seconds, position_updated_at, started_at, updated_at) VALUES
			('earlier', 1, 'a', 1, 'tv', false, 10, now(), now() - interval '1 hour', now()),
			('now', 1, 'a', 2, 'tv', true, 20, now(), now(), now()),
			('episode', 1, 'a', 1, 'phone', false, 30, now(), now(), now()),
			('silent', 1, 'a', 1, 'gone', false, 30, now(), now(), now() - interval '5 minutes'),
			('neighbour', 1, 'a', 1, 'other', false, 30, now(), now(), now())`); err != nil {
		t.Fatal(err)
	}
	s := NewService(pool, nil)
	got, err := s.playing(t.Context(), []string{"tv", "phone", "gone"})
	if err != nil || len(got) != 2 {
		t.Fatalf("playing = %+v, %v: only reporting, chosen screens count", got, err)
	}
	if tv := got["tv"]; tv.Title != "Film" || tv.Type != "movie" || !tv.Paused || tv.Position != 20 || tv.Duration != 6000 || tv.CreditsStart != 0 {
		t.Fatalf("tv = %+v", tv)
	}
	if phone := got["phone"]; phone.Title != "Show" || phone.Type != "episode" || phone.Paused || phone.CreditsStart != 1400 {
		t.Fatalf("phone = %+v", phone)
	}
	devices, err := s.Devices(t.Context())
	if err != nil || len(devices) != 1 || devices[0].Name != "Shield" || strings.Join(devices[0].Profiles, ",") != "Bob,Ann" {
		t.Fatalf("devices = %+v, %v", devices, err)
	}
}

func TestSendKeepsTheWebhookToItself(t *testing.T) {
	var body string
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = r.Header.Get("Content-Type") + " " + string(b)
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
	}))
	s := NewService(nil, nil)
	webhook := server.URL + "/api/webhook/secret-id"
	send := func() error {
		return s.send(context.Background(), webhook, Event{Name: EventPause, Playing: Playing{DeviceID: "tv", Type: "movie", Title: "Film"}})
	}
	if err := send(); err != nil || body != `application/json {"event":"pause","device":"tv","type":"movie","title":"Film"}` {
		t.Fatalf("%q, %v", body, err)
	}
	status = http.StatusFound
	if err := send(); err == nil {
		t.Fatal("a redirect counts as sent")
	}
	server.Close()
	if err := send(); err == nil || strings.Contains(err.Error(), "secret-id") {
		t.Fatalf("error = %v", err)
	}
}
