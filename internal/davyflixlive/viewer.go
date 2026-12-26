package davyflixlive

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// visibleSQL is who sees a channel c, for profile p: the profile's own answer
// when it has one, else everyone but child profiles when the channel is open
// to everyone. A disabled channel is seen by nobody.
const visibleSQL = `c.enabled AND COALESCE(
	(SELECT a.allowed FROM davyflix_live_channel_access a
		WHERE a.channel_id = c.id AND a.user_id = p.user_id AND a.profile_id = p.id),
	c.access_mode = 'everyone' AND NOT p.is_child)`

// VisibleChannels lists the channels the viewer may see, by number.
func (s *Service) VisibleChannels(ctx context.Context, v Viewer) ([]VisibleChannel, error) {
	rows, _ := s.pool.Query(ctx, `SELECT c.id, c.number, c.name, c.color, c.logo_url
		FROM davyflix_live_channels c JOIN user_profiles p ON p.user_id = $1 AND p.id = $2
		WHERE `+visibleSQL+` ORDER BY c.number, c.name, c.id`, v.UserID, v.ProfileID)
	channels, err := pgx.CollectRows(rows, pgx.RowToStructByPos[VisibleChannel])
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read visible channels: %w", err)
	}
	return channels, nil
}

// HiddenGroups are the groups of the profile's own IPTV source that an
// administrator hid from it.
func (s *Service) HiddenGroups(ctx context.Context, userID int, profileID string) (map[string]bool, error) {
	rows, _ := s.pool.Query(ctx, `SELECT category_id FROM davyflix_live_hidden_groups WHERE user_id = $1 AND profile_id = $2`, userID, profileID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read hidden groups: %w", err)
	}
	hidden := make(map[string]bool, len(ids))
	for _, id := range ids {
		hidden[id] = true
	}
	return hidden, nil
}

// Guide returns what the given channels play between from and to, in start
// order. The caller passes channels the viewer sees. A programme the viewer
// may not watch (its library, rating or age limits) is left out, so the guide
// shows that time as empty.
func (s *Service) Guide(ctx context.Context, v Viewer, channelIDs []string, from, to time.Time) (map[string][]Programme, error) {
	out := make(map[string][]Programme, len(channelIDs))
	if len(channelIDs) == 0 || (v.Filter.AllowedLibraryIDs != nil && len(v.Filter.AllowedLibraryIDs) == 0) {
		return out, nil
	}
	language := strings.TrimSpace(v.Filter.PresentationLanguage)
	if language == "" {
		language = strings.TrimSpace(v.Filter.ProfilePreferredLanguage)
	}
	conditions := []string{"s.channel_id = ANY($1::text[])", "s.end_at > $2", "s.start_at < $3"}
	args := []any{channelIDs, from, to, language}
	index := len(args) + 1
	catalog.ApplyLibraryAccessFilter("mi.content_id", v.Filter, &conditions, &args, &index)
	catalog.ApplySectionAccessFilter("mi", v.Filter, &conditions, &args, &index)
	const localized = `LEFT JOIN LATERAL (
			SELECT NULLIF(l.title, '') AS title, NULLIF(l.overview, '') AS overview FROM %s l
			WHERE $4 <> '' AND %s AND split_part(l.language, '-', 1) = split_part($4, '-', 1)
			ORDER BY l.language = $4 DESC LIMIT 1) %s ON true `
	rows, err := s.pool.Query(ctx, `
		SELECT s.channel_id, s.content_id, s.item_id, s.start_at, s.end_at,
			COALESCE(ml.title, mi.title), COALESCE(e.season_number, 0), COALESCE(e.episode_number, 0),
			COALESCE(el.title, e.title, ''),
			COALESCE(el.overview, NULLIF(e.overview, ''), ml.overview, mi.overview, ''),
			COALESCE(mi.genres[1], ''), mi.year,
			COALESCE(mi.backdrop_path, ''), COALESCE(e.still_path, ''), COALESCE(mi.poster_path, '')
		FROM davyflix_live_slots s
		JOIN media_items mi ON mi.content_id = s.item_id
		LEFT JOIN episodes e ON e.content_id = s.content_id AND s.content_id <> s.item_id
		`+fmt.Sprintf(localized, "media_item_localizations", "l.content_id = mi.content_id", "ml")+
		fmt.Sprintf(localized, "episode_localizations", "l.episode_content_id = e.content_id", "el")+`
		WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY s.channel_id, s.start_at`, args...)
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read guide: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			channel, episode        string
			p                       Programme
			season, number, year    int
			backdrop, still, poster string
		)
		if err := rows.Scan(&channel, &p.ContentID, &p.ItemID, &p.Start, &p.End, &p.Title, &season, &number,
			&episode, &p.Description, &p.Category, &year, &backdrop, &still, &poster); err != nil {
			return nil, fmt.Errorf("davyflixlive: read programme: %w", err)
		}
		if p.ContentID != p.ItemID {
			p.Subtitle = episodeLabel(season, number, episode)
		} else if year > 0 {
			p.Subtitle = strconv.Itoa(year)
		}
		switch {
		case still != "":
			p.ImagePath, p.ImageType = still, "still"
		case backdrop != "":
			p.ImagePath, p.ImageType = backdrop, "backdrop"
		case poster != "":
			p.ImagePath, p.ImageType = poster, "poster"
		}
		out[channel] = append(out[channel], p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("davyflixlive: read guide: %w", err)
	}
	return out, nil
}

// OnAir is what a channel plays for the viewer now, and next.
type OnAir struct {
	Channel VisibleChannel
	// Now is nil while nothing the viewer may watch is on.
	Now  *Programme
	Next *Programme
	// Until is when to ask again: the end of what is on, or the start of the
	// next programme.
	Until time.Time
	// ServerTime is the clock the positions are measured on.
	ServerTime time.Time
}

// OnAir answers a tune-in.
func (s *Service) OnAir(ctx context.Context, v Viewer, channelID string) (OnAir, error) {
	channels, err := s.VisibleChannels(ctx, v)
	if err != nil {
		return OnAir{}, err
	}
	out := OnAir{ServerTime: s.now().UTC()}
	found := false
	for _, c := range channels {
		if c.ID == channelID {
			out.Channel, found = c, true
		}
	}
	if !found {
		return OnAir{}, ErrNotFound
	}
	guide, err := s.Guide(ctx, v, []string{channelID}, out.ServerTime, out.ServerTime.Add(24*time.Hour))
	if err != nil {
		return OnAir{}, err
	}
	out.Now, out.Next = NowNext(guide[channelID], out.ServerTime)
	switch {
	case out.Now != nil:
		out.Until = out.Now.End
	case out.Next != nil:
		out.Until = out.Next.Start
	default:
		out.Until = out.ServerTime.Add(5 * time.Minute)
	}
	return out, nil
}

// NowNext picks the programme on at now and the one after it.
func NowNext(programmes []Programme, now time.Time) (current, next *Programme) {
	for i := range programmes {
		p := &programmes[i]
		switch {
		case p.Start.After(now):
			return current, p
		case p.End.After(now):
			current = p
		}
	}
	return current, nil
}

// ProfileView is a profile and what it sees, for the administrator.
type ProfileView struct {
	UserID      int
	Username    string
	ProfileID   string
	Name        string
	IsChild     bool
	HasIPTV     bool
	ChannelIDs  []string
	HiddenCount int
}

// Profiles lists every profile with the library channels it sees.
func (s *Service) Profiles(ctx context.Context) ([]ProfileView, error) {
	rows, _ := s.pool.Query(ctx, `SELECT p.user_id, u.username, p.id, p.name, p.is_child,
			EXISTS (SELECT 1 FROM iptv_sources i WHERE i.user_id = p.user_id AND i.profile_id = p.id),
			ARRAY(SELECT c.id FROM davyflix_live_channels c WHERE `+strings.Replace(visibleSQL, "c.enabled AND ", "", 1)+` ORDER BY c.number, c.id),
			(SELECT count(*)::int FROM davyflix_live_hidden_groups h WHERE h.user_id = p.user_id AND h.profile_id = p.id)
		FROM user_profiles p JOIN users u ON u.id = p.user_id
		ORDER BY lower(u.username), p.is_primary DESC, p.created_at, p.id`)
	profiles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ProfileView])
	if err != nil {
		return nil, fmt.Errorf("davyflixlive: read profiles: %w", err)
	}
	return profiles, nil
}

// SetProfileAccess replaces what one profile sees: the library channels in
// channels, by id, and the hidden groups of its own IPTV source. A channel
// the map does not name keeps its answer.
func (s *Service) SetProfileAccess(ctx context.Context, userID int, profileID string, channels map[string]bool, hiddenGroups []string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var isChild bool
		err := tx.QueryRow(ctx, `SELECT is_child FROM user_profiles WHERE user_id = $1 AND id = $2 FOR SHARE`, userID, profileID).Scan(&isChild)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProfileNotFound
		}
		if err != nil {
			return err
		}
		for id, allowed := range channels {
			// The answer the access mode already gives needs no row, so a
			// later change of the mode still reaches the profile.
			if _, err := tx.Exec(ctx, `DELETE FROM davyflix_live_channel_access WHERE channel_id = $1 AND user_id = $2 AND profile_id = $3`, id, userID, profileID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO davyflix_live_channel_access (channel_id, user_id, profile_id, allowed)
				SELECT c.id, $2, $3, $4 FROM davyflix_live_channels c
				WHERE c.id = $1 AND (c.access_mode = 'everyone' AND NOT $5::boolean) <> $4`, id, userID, profileID, allowed, isChild); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM davyflix_live_hidden_groups WHERE user_id = $1 AND profile_id = $2`, userID, profileID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO davyflix_live_hidden_groups (user_id, profile_id, category_id)
			SELECT $1, $2, g FROM unnest($3::text[]) g WHERE g <> '' ON CONFLICT DO NOTHING`, userID, profileID, hiddenGroups)
		return err
	})
	return storeError("save profile access", err)
}

// episodeLabel names an episode under its series' title.
func episodeLabel(season, number int, title string) string {
	label := fmt.Sprintf("S%02dE%02d", season, number)
	if title == "" {
		return label
	}
	return label + " · " + title
}
