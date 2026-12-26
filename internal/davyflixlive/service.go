package davyflixlive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// Service stores the library channels, lays out their timelines and answers
// what a profile may see of them.
type Service struct {
	pool        *pgxpool.Pool
	collections *catalog.LibraryCollectionRepository
	now         func() time.Time
}

// NewService builds the service on the server's database.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, collections: catalog.NewLibraryCollectionRepository(pool), now: time.Now}
}

const channelColumns = `id, number, name, color, logo_url, enabled, rule, ordering, episodes_per_turn, balance, show_start, seed, anchor_at, progress, access_mode, updated_at`

func scanChannel(row pgx.CollectableRow) (Channel, error) {
	var c Channel
	err := row.Scan(&c.ID, &c.Number, &c.Name, &c.Color, &c.LogoURL, &c.Enabled, &c.Rule, &c.Ordering,
		&c.EpisodesPerTurn, &c.Balance, &c.Start, &c.seed, &c.anchor, &c.progress, &c.AccessMode, &c.UpdatedAt)
	return c, err
}

// Channels lists every channel for the administrator, by number.
func (s *Service) Channels(ctx context.Context) ([]Channel, error) {
	rows, _ := s.pool.Query(ctx, `SELECT `+channelColumns+` FROM davyflix_live_channels ORDER BY number, name, id`)
	channels, err := pgx.CollectRows(rows, scanChannel)
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read channels: %w", err)
	}
	at := make(map[string]*Channel, len(channels))
	for i := range channels {
		at[channels[i].ID] = &channels[i]
	}
	accessRows, err := s.pool.Query(ctx, `SELECT channel_id, user_id, profile_id, allowed
		FROM davyflix_live_channel_access ORDER BY channel_id, user_id, profile_id`)
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read channel access: %w", err)
	}
	defer accessRows.Close()
	for accessRows.Next() {
		var id string
		var a ProfileAccess
		if err := accessRows.Scan(&id, &a.UserID, &a.ProfileID, &a.Allowed); err != nil {
			return nil, fmt.Errorf("davyflixlive: read channel access: %w", err)
		}
		if c := at[id]; c != nil {
			c.Access = append(c.Access, a)
		}
	}
	return channels, accessRows.Err()
}

func (s *Service) channel(ctx context.Context, id string) (Channel, error) {
	channels, err := s.Channels(ctx)
	if err != nil {
		return Channel{}, err
	}
	for _, c := range channels {
		if c.ID == id {
			return c, nil
		}
	}
	return Channel{}, ErrNotFound
}

// Create stores a new channel and lays out its timeline.
func (s *Service) Create(ctx context.Context, c Channel) (Channel, error) {
	c, err := c.validate()
	if err != nil {
		return Channel{}, err
	}
	c.ID = ChannelIDPrefix + strings.ReplaceAll(uuid.NewString(), "-", "")
	c.seed = rand.Int64() //nolint:gosec // G404: the seed only shuffles a TV schedule
	c.anchor = s.now().UTC().Truncate(5 * time.Minute)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// One create at a time, so two never take the same free number.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('davyflix_live_channels'))`); err != nil {
			return err
		}
		var count, next int
		if err := tx.QueryRow(ctx, `SELECT count(*), GREATEST(COALESCE(max(number), 0) + 1, $1) FROM davyflix_live_channels`, firstNumber).Scan(&count, &next); err != nil {
			return err
		}
		if count >= MaxChannels {
			return fmt.Errorf("%w: at most %d channels", ErrInvalid, MaxChannels)
		}
		if c.Number == 0 {
			c.Number = min(next, MaxNumber)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO davyflix_live_channels
			(id, number, name, color, logo_url, enabled, rule, ordering, episodes_per_turn, seed, anchor_at, access_mode, balance, show_start)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			c.ID, c.Number, c.Name, c.Color, c.LogoURL, c.Enabled, c.Rule, c.Ordering, c.EpisodesPerTurn, c.seed, c.anchor, c.AccessMode, c.Balance, c.Start); err != nil {
			return err
		}
		return putChannelAccess(ctx, tx, c)
	})
	if err != nil {
		return Channel{}, storeError("save channel", err)
	}
	return s.built(ctx, c.ID)
}

// Update replaces a channel. What is on air stays on air; what comes after it
// follows the new rule.
func (s *Service) Update(ctx context.Context, c Channel) (Channel, error) {
	c, err := c.validate()
	if err != nil {
		return Channel{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE davyflix_live_channels SET number = COALESCE(NULLIF($2, 0), number), name = $3, color = $4,
			logo_url = $5, enabled = $6, rule = $7, ordering = $8, episodes_per_turn = $9, access_mode = $10,
			balance = $11, show_start = $12, seed = CASE WHEN $13::boolean THEN $14 ELSE seed END, updated_at = now()
			WHERE id = $1`,
			c.ID, c.Number, c.Name, c.Color, c.LogoURL, c.Enabled, c.Rule, c.Ordering, c.EpisodesPerTurn, c.AccessMode,
			c.Balance, c.Start, c.Reshuffle, rand.Int64()) //nolint:gosec // G404: the seed only shuffles a TV schedule
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return putChannelAccess(ctx, tx, c)
	})
	if err != nil {
		return Channel{}, storeError("save channel", err)
	}
	return s.built(ctx, c.ID)
}

// Delete removes a channel, its timeline and its access rows, and drops it
// from every profile's favorites and recents.
func (s *Service) Delete(ctx context.Context, id string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if !IsChannelID(id) {
			return nil
		}
		for _, sql := range []string{
			`DELETE FROM davyflix_live_channels WHERE id = $1`,
			`DELETE FROM iptv_favorites WHERE channel_id = $1`,
			`DELETE FROM iptv_recents WHERE channel_id = $1`,
		} {
			if _, err := tx.Exec(ctx, sql, id); err != nil {
				return err
			}
		}
		return nil
	})
	return storeError("delete channel", err)
}

func putChannelAccess(ctx context.Context, tx pgx.Tx, c Channel) error {
	if _, err := tx.Exec(ctx, `DELETE FROM davyflix_live_channel_access WHERE channel_id = $1`, c.ID); err != nil {
		return err
	}
	for _, a := range c.Access {
		// A profile deleted while the editor was open is passed over.
		if _, err := tx.Exec(ctx, `INSERT INTO davyflix_live_channel_access (channel_id, user_id, profile_id, allowed)
			SELECT $1, p.user_id, p.id, $4 FROM user_profiles p WHERE p.user_id = $2 AND p.id = $3
			ON CONFLICT (channel_id, user_id, profile_id) DO UPDATE SET allowed = EXCLUDED.allowed`,
			c.ID, a.UserID, a.ProfileID, a.Allowed); err != nil {
			return err
		}
	}
	return nil
}

// built lays out the channel's timeline and returns the channel as stored. A
// timeline that cannot be built now is left to the hourly run.
func (s *Service) built(ctx context.Context, id string) (Channel, error) {
	c, err := s.channel(ctx, id)
	if err != nil {
		return Channel{}, err
	}
	if err := s.build(ctx, c); err != nil {
		slog.WarnContext(ctx, "davyflix live: channel saved, but its programme could not be laid out yet", "channel", id, "error", err)
	}
	return c, nil
}

// BuildAll brings every channel's timeline up to date. It runs at startup and
// every hour, and builds what it can when one channel fails.
func (s *Service) BuildAll(ctx context.Context) (channels int, err error) {
	all, err := s.Channels(ctx)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, c := range all {
		if ctx.Err() != nil {
			return channels, ctx.Err()
		}
		if err := s.build(ctx, c); err != nil {
			failures = append(failures, fmt.Errorf("channel %s: %w", c.ID, err))
			continue
		}
		channels++
	}
	return channels, errors.Join(failures...)
}

func (s *Service) build(ctx context.Context, c Channel) error {
	found, err := s.candidates(ctx, c.Rule)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The row lock keeps two servers from laying out one channel at once.
		rows, _ := tx.Query(ctx, `SELECT `+channelColumns+` FROM davyflix_live_channels WHERE id = $1 FOR UPDATE`, c.ID)
		current, err := pgx.CollectExactlyOneRow(rows, scanChannel)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !current.UpdatedAt.Equal(c.UpdatedAt) {
			return nil // edited meanwhile; that edit builds its own
		}
		now := s.now()
		rows, _ = tx.Query(ctx, `SELECT content_id, item_id, start_at, end_at, turn_round, turn_place FROM davyflix_live_slots WHERE channel_id = $1 ORDER BY start_at`, c.ID)
		stored, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (slot, error) {
			var sl slot
			err := row.Scan(&sl.ContentID, &sl.ItemID, &sl.Start, &sl.End, &sl.Turn.Round, &sl.Turn.Place)
			return sl, err
		})
		if err != nil {
			return err
		}
		timeline, reached := rebuild(current, found, stored, now)
		if !reached.Through.Equal(current.progress.Through) {
			if _, err := tx.Exec(ctx, `UPDATE davyflix_live_channels SET progress = $2 WHERE id = $1`, c.ID, reached); err != nil {
				return err
			}
		}
		same := slices.EqualFunc(timeline, stored, func(a, b slot) bool {
			return a.ContentID == b.ContentID && a.Start.Equal(b.Start) && a.End.Equal(b.End) && a.Turn == b.Turn
		})
		if same {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM davyflix_live_slots WHERE channel_id = $1`, c.ID); err != nil {
			return err
		}
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"davyflix_live_slots"}, []string{"channel_id", "start_at", "end_at", "content_id", "item_id", "turn_round", "turn_place"},
			pgx.CopyFromSlice(len(timeline), func(i int) ([]any, error) {
				sl := timeline[i]
				return []any{c.ID, sl.Start, sl.End, sl.ContentID, sl.ItemID, sl.Turn.Round, sl.Turn.Place}, nil
			}))
		return err
	})
}

func storeError(what string, err error) error {
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid) || errors.Is(err, ErrProfileNotFound) {
		return err
	}
	return fmt.Errorf("davyflixlive: %s: %w", what, err)
}
