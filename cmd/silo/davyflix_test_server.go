package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/branding"
	"github.com/Silo-Server/silo-server/internal/cache"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/database"
	"github.com/Silo-Server/silo-server/internal/davyflixpresence"
	"github.com/Silo-Server/silo-server/migrations"
)

// davyflixTestServer reports whether this process is the DavyFlix test
// server: a second server, on the :dev image, that shares the live server's
// database, Redis, SECRET_KEY and artwork, so every account and all history
// are the real ones. Two rules keep a test build away from the live server:
// it never changes the schema or the stored settings at startup, and it
// starts no background work (scans, the virtual library monitor, scheduled
// tasks, admin jobs, notifications). The live server does that work, also for
// what is requested through the test server.
func davyflixTestServer() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DAVYFLIX_TEST_SERVER"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// checkDavyFlixTestSchema refuses to start a test build whose migrations the
// live database does not have. Applying them here would change the database
// under the live server; running without them would fail halfway a request.
func checkDavyFlixTestSchema(ctx context.Context, pool *pgxpool.Pool) error {
	statuses, err := database.MigrationStatuses(ctx, pool, migrations.FS, "sql")
	if err != nil {
		return err
	}
	return missingTestMigrations(statuses)
}

func requireDavyFlixTestSchema(ctx context.Context, pool *pgxpool.Pool) {
	if err := checkDavyFlixTestSchema(ctx, pool); err != nil {
		log.Fatalf("davyflix test server: %v", err)
	}
	slog.InfoContext(ctx, "davyflix test server: sharing the live database without migrations or background work")
}

func missingTestMigrations(statuses []database.MigrationStatus) error {
	var missing []string
	for _, s := range statuses {
		if s.State != "applied" {
			missing = append(missing, strconv.FormatInt(s.Version, 10))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	total := len(missing)
	if total > 5 {
		missing = append(missing[:5], "...")
	}
	return fmt.Errorf("this test build needs %d database migration(s) the live server has not applied (%s); "+
		"a test server never changes the shared database", total, strings.Join(missing, ", "))
}

// limitDavyFlixTestAccess admits administrators and accounts with a profile
// that is a beta tester (Admin -> Users) to this test server. The list is read on every check, so a
// change on either server applies at once.
func limitDavyFlixTestAccess(settings interface {
	Get(ctx context.Context, key string) (string, error)
}) {
	auth.SetDavyFlixTestAccess(func(ctx context.Context) ([]config.DavyFlixTestProfile, error) {
		value, err := settings.Get(ctx, config.DavyFlixTestAccessSettingKey)
		if err != nil {
			return nil, err
		}
		return config.ParseDavyFlixTestAccess(value)
	})
}

// davyflixDeviceProfiles reads who watched on a device in the last two weeks.
func davyflixDeviceProfiles(pool *pgxpool.Pool) branding.DavyFlixDeviceProfiles {
	return func(ctx context.Context, deviceID string) ([]config.DavyFlixTestProfile, error) {
		rows, err := pool.Query(ctx, `SELECT DISTINCT user_id, profile_id FROM admin_playback_history
			WHERE device_id = $1 AND ended_at > now() - interval '14 days' AND profile_id <> ''`, deviceID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[config.DavyFlixTestProfile])
	}
}

// davyflixPresenceChannel carries heartbeats between servers that share Redis.
const davyflixPresenceChannel = "davyflix:presence"

// shareDavyFlixPresence passes every heartbeat on to the other servers on the
// same Redis, so Admin shows who is online on the live and the test server
// alike. Without Redis the event bus does nothing.
func shareDavyFlixPresence(ctx context.Context, bus cache.EventBus, store *davyflixpresence.Store) {
	err := bus.Subscribe(ctx, davyflixPresenceChannel, func(event cache.Event) {
		var e davyflixpresence.Entry
		if json.Unmarshal([]byte(event.Payload), &e) == nil {
			store.Merge(e)
		}
	})
	if err != nil {
		slog.WarnContext(ctx, "davyflix: online status of other servers unavailable", "error", err)
	}
	store.OnChange(func(e davyflixpresence.Entry) {
		payload, err := json.Marshal(e)
		if err != nil {
			return
		}
		// Off the request path: a slow Redis must not hold up a heartbeat.
		go func() {
			publishCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_ = bus.Publish(publishCtx, davyflixPresenceChannel, cache.Event{Type: "presence", Payload: string(payload)})
		}()
	})
}
