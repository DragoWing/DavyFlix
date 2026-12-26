package iptv

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/secret"
)

const table = "iptv_sources"

// Store persists each profile's source in iptv_sources, sealing the password
// and the M3U and XMLTV URLs with SECRET_KEY. The AAD binds each value to its
// column and owner, so a value moved to another row does not decrypt.
type Store struct {
	pool   *pgxpool.Pool
	cipher *secret.Cipher
}

// NewStore builds a store; both arguments are required.
func NewStore(pool *pgxpool.Pool, cipher *secret.Cipher) *Store {
	return &Store{pool: pool, cipher: cipher}
}

func rowAAD(column string, o Owner) string {
	return secret.RowAAD(table, column, strconv.Itoa(o.UserID)+"/"+o.ProfileID)
}

// Get returns the profile's source, or nil when it has none.
func (s *Store) Get(ctx context.Context, o Owner) (*Source, error) {
	var (
		src                  Source
		kind                 string
		password, m3u, xmltv string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT kind, server_url, username, password_enc, m3u_url_enc, xmltv_url_enc, updated_at
		FROM iptv_sources WHERE user_id = $1 AND profile_id = $2`, o.UserID, o.ProfileID,
	).Scan(&kind, &src.ServerURL, &src.Username, &password, &m3u, &xmltv, &src.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("iptv: read source: %w", err)
	}
	src.Kind = Kind(kind)
	for _, field := range []struct {
		column string
		enc    string
		dst    *string
	}{
		{"password_enc", password, &src.Password},
		{"m3u_url_enc", m3u, &src.M3UURL},
		{"xmltv_url_enc", xmltv, &src.XMLTVURL},
	} {
		plain, err := s.cipher.Decrypt(field.enc, rowAAD(field.column, o))
		if field.enc == "" {
			plain, err = "", nil
		}
		if err != nil {
			return nil, fmt.Errorf("iptv: decrypt %s: %w", field.column, err)
		}
		*field.dst = plain
	}
	return &src, nil
}

// Put replaces the profile's source and returns it as stored.
func (s *Store) Put(ctx context.Context, o Owner, src Source) (*Source, error) {
	seal := func(column, plain string) (string, error) {
		return s.cipher.Encrypt(plain, rowAAD(column, o))
	}
	password, err := seal("password_enc", src.Password)
	if err != nil {
		return nil, err
	}
	m3u, err := seal("m3u_url_enc", src.M3UURL)
	if err != nil {
		return nil, err
	}
	xmltv, err := seal("xmltv_url_enc", src.XMLTVURL)
	if err != nil {
		return nil, err
	}
	var updated time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO iptv_sources (user_id, profile_id, kind, server_url, username, password_enc, m3u_url_enc, xmltv_url_enc)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id, profile_id) DO UPDATE SET
			kind = EXCLUDED.kind, server_url = EXCLUDED.server_url, username = EXCLUDED.username,
			password_enc = EXCLUDED.password_enc, m3u_url_enc = EXCLUDED.m3u_url_enc,
			xmltv_url_enc = EXCLUDED.xmltv_url_enc, updated_at = clock_timestamp()
		RETURNING updated_at`,
		o.UserID, o.ProfileID, string(src.Kind), src.ServerURL, src.Username, password, m3u, xmltv,
	).Scan(&updated)
	if err != nil {
		return nil, fmt.Errorf("iptv: save source: %w", err)
	}
	src.UpdatedAt = updated
	return &src, nil
}

// Delete removes the profile's source; deleting none is not an error.
func (s *Store) Delete(ctx context.Context, o Owner) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM iptv_sources WHERE user_id = $1 AND profile_id = $2`, o.UserID, o.ProfileID); err != nil {
		return fmt.Errorf("iptv: delete source: %w", err)
	}
	return nil
}

// Favorites returns the profile's favourite channel ids, oldest first.
func (s *Store) Favorites(ctx context.Context, o Owner) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT channel_id FROM iptv_favorites
		WHERE user_id = $1 AND profile_id = $2
		ORDER BY created_at, channel_id`, o.UserID, o.ProfileID)
	if err != nil {
		return nil, fmt.Errorf("iptv: read favorites: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("iptv: read favorites: %w", err)
	}
	return ids, nil
}

// AddFavorite marks a channel as a favourite; adding one twice is not an
// error. It fails with ErrTooManyFavorites once the profile has MaxFavorites.
func (s *Store) AddFavorite(ctx context.Context, o Owner, channelID string) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO iptv_favorites (user_id, profile_id, channel_id)
		SELECT $1, $2, $3
		WHERE (SELECT count(*) FROM iptv_favorites WHERE user_id = $1 AND profile_id = $2) < $4
		ON CONFLICT (user_id, profile_id, channel_id) DO NOTHING`,
		o.UserID, o.ProfileID, channelID, MaxFavorites)
	if err != nil {
		return fmt.Errorf("iptv: save favorite: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	// Either it already was a favourite, or the cap stopped it.
	var exists bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM iptv_favorites WHERE user_id = $1 AND profile_id = $2 AND channel_id = $3)`,
		o.UserID, o.ProfileID, channelID).Scan(&exists); err != nil {
		return fmt.Errorf("iptv: save favorite: %w", err)
	}
	if !exists {
		return ErrTooManyFavorites
	}
	return nil
}

// RemoveFavorite unmarks a channel; removing one that is not a favourite is
// not an error.
func (s *Store) RemoveFavorite(ctx context.Context, o Owner, channelID string) error {
	if _, err := s.pool.Exec(ctx, `
		DELETE FROM iptv_favorites WHERE user_id = $1 AND profile_id = $2 AND channel_id = $3`,
		o.UserID, o.ProfileID, channelID); err != nil {
		return fmt.Errorf("iptv: delete favorite: %w", err)
	}
	return nil
}

// ClearFavorites forgets the profile's favourites of its own source. The
// DavyFlix Live channels it marked do not belong to the source and stay.
func (s *Store) ClearFavorites(ctx context.Context, o Owner) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM iptv_favorites WHERE user_id = $1 AND profile_id = $2 AND NOT starts_with(channel_id, 'dfl-')`, o.UserID, o.ProfileID); err != nil {
		return fmt.Errorf("iptv: delete favorites: %w", err)
	}
	return nil
}

// Recents returns the profile's recently watched channel ids, newest first.
func (s *Store) Recents(ctx context.Context, o Owner) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT channel_id FROM iptv_recents
		WHERE user_id = $1 AND profile_id = $2
		ORDER BY watched_at DESC, channel_id
		LIMIT $3`, o.UserID, o.ProfileID, MaxRecents)
	if err != nil {
		return nil, fmt.Errorf("iptv: read recents: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("iptv: read recents: %w", err)
	}
	return ids, nil
}

// AddRecent moves a channel to the front of the profile's recents and drops
// the oldest beyond MaxRecents.
func (s *Store) AddRecent(ctx context.Context, o Owner, channelID string) error {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO iptv_recents (user_id, profile_id, channel_id, watched_at)
		VALUES ($1, $2, $3, clock_timestamp())
		ON CONFLICT (user_id, profile_id, channel_id) DO UPDATE SET watched_at = EXCLUDED.watched_at`,
		o.UserID, o.ProfileID, channelID); err != nil {
		return fmt.Errorf("iptv: save recent: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
		DELETE FROM iptv_recents
		WHERE user_id = $1 AND profile_id = $2 AND channel_id NOT IN (
			SELECT channel_id FROM iptv_recents
			WHERE user_id = $1 AND profile_id = $2
			ORDER BY watched_at DESC, channel_id
			LIMIT $3)`, o.UserID, o.ProfileID, MaxRecents); err != nil {
		return fmt.Errorf("iptv: trim recents: %w", err)
	}
	return nil
}

// ClearSourceRecents forgets the recently watched channels of the profile's
// own source and keeps its DavyFlix Live channels.
func (s *Store) ClearSourceRecents(ctx context.Context, o Owner) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM iptv_recents WHERE user_id = $1 AND profile_id = $2 AND NOT starts_with(channel_id, 'dfl-')`, o.UserID, o.ProfileID); err != nil {
		return fmt.Errorf("iptv: delete source recents: %w", err)
	}
	return nil
}

// ClearRecents forgets the profile's recently watched channels.
func (s *Store) ClearRecents(ctx context.Context, o Owner) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM iptv_recents WHERE user_id = $1 AND profile_id = $2`, o.UserID, o.ProfileID); err != nil {
		return fmt.Errorf("iptv: delete recents: %w", err)
	}
	return nil
}
