// Package davyflixtips is DavyFlix's "Tip voor jou": a profile sends a title
// with a short message to another profile, which gets a notification and a row
// on its home screen until it watched or dismissed the title. See CLAUDE.md.
package davyflixtips

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
)

const (
	// MaxMessage bounds the message, in characters.
	MaxMessage = 200
	// MaxRecipients bounds the profiles one request sends to.
	MaxRecipients = 20
	// dailyLimit bounds the tips a profile sends in 24 hours.
	dailyLimit = 50
	// shown is how long a tip stays without being watched or dismissed.
	shown = "90 days"
	// again is how old an earlier tip must be before sending the same title
	// to the same profile notifies it once more. A first message sent after a
	// tip without one always does: the earlier notification lacks it.
	again = "1 day"
)

var (
	ErrItemNotFound      = errors.New("davyflixtips: title not found")
	ErrRecipientNotFound = errors.New("davyflixtips: recipient not found")
	ErrTooMany           = errors.New("davyflixtips: daily limit reached")
	ErrInvalid           = errors.New("davyflixtips: invalid tip")
)

// Profile names a profile of an account.
type Profile struct {
	UserID    int
	ProfileID string
}

// Sender is the profile that sends, and whether it acts as the server's
// administrator, who may send to every profile.
type Sender struct {
	Profile
	Admin bool
}

// Recipient is a profile a sender may send to. Household says that it is on
// the sender's own account.
type Recipient struct {
	Profile
	Name      string
	Household bool
}

// Tip is one received tip.
type Tip struct {
	ItemID    string
	FromName  string
	Message   string
	CreatedAt time.Time
}

// Notice is what a new tip tells its recipient.
type Notice struct {
	To       Profile
	ItemID   string
	FromName string
	Message  string
	Language string
}

// Notifier checks what a profile may open and tells it about a new tip
// (*notifications.System).
type Notifier interface {
	DavyFlixCanOpen(ctx context.Context, userID int, profileID, contentID string) (bool, error)
	DavyFlixNotifyTip(ctx context.Context, n Notice) error
}

// Service stores and reads tips.
type Service struct {
	pool     *pgxpool.Pool
	notifier Notifier
	// betweenAccounts reports whether profiles may also send to other accounts.
	betweenAccounts func(context.Context) bool
	// language is a profile's app language.
	language func(ctx context.Context, userID int, profileID string) string
}

func NewService(pool *pgxpool.Pool, notifier Notifier, betweenAccounts func(context.Context) bool, language func(context.Context, int, string) string) *Service {
	return &Service{pool: pool, notifier: notifier, betweenAccounts: betweenAccounts, language: language}
}

// recipientsSQL selects whom $1/$2 may send to: every other profile of its
// account; with $3 (an administrator) every profile; with $4 (the setting) the
// profiles of other accounts too, unless either side is a child.
const recipientsSQL = `SELECT p.user_id, p.id, p.name, p.user_id = $1
	FROM user_profiles p JOIN users u ON u.id = p.user_id
	WHERE NOT (p.user_id = $1 AND p.id = $2) AND u.enabled IS NOT FALSE
	  AND (p.user_id = $1 OR $3 OR ($4 AND NOT p.is_child AND EXISTS (
		SELECT 1 FROM user_profiles me WHERE me.user_id = $1 AND me.id = $2 AND NOT me.is_child)))
	ORDER BY p.user_id <> $1, lower(p.name), p.user_id, p.id`

// Recipients lists whom the sender may send to, its own household first.
func (s *Service) Recipients(ctx context.Context, from Sender) ([]Recipient, error) {
	rows, _ := s.pool.Query(ctx, recipientsSQL, from.UserID, from.ProfileID, from.Admin, s.betweenAccounts(ctx))
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Recipient, error) {
		var r Recipient
		err := row.Scan(&r.UserID, &r.ProfileID, &r.Name, &r.Household)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("davyflixtips: read recipients: %w", err)
	}
	return out, nil
}

// Send tips itemID to every recipient and returns those that cannot open the
// title: they get nothing, and the sender is told. An episode or season is
// sent as its series.
func (s *Service) Send(ctx context.Context, from Sender, itemID string, to []Profile, message string) (skipped []Recipient, err error) {
	message = strings.Join(strings.Fields(message), " ")
	if utf8.RuneCountInString(message) > MaxMessage || len(to) == 0 || len(to) > MaxRecipients {
		return nil, ErrInvalid
	}
	itemID, err = s.title(ctx, itemID)
	if err != nil {
		return nil, err
	}
	allowed, err := s.notifier.DavyFlixCanOpen(ctx, from.UserID, from.ProfileID, itemID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrItemNotFound
	}
	known, err := s.Recipients(ctx, from)
	if err != nil {
		return nil, err
	}
	byProfile := make(map[Profile]Recipient, len(known))
	for _, r := range known {
		byProfile[r.Profile] = r
	}
	var send []Recipient
	for _, p := range to {
		r, ok := byProfile[p]
		if !ok {
			return nil, ErrRecipientNotFound
		}
		delete(byProfile, p) // Named twice counts as unknown the second time.
		if allowed, err = s.notifier.DavyFlixCanOpen(ctx, p.UserID, p.ProfileID, itemID); err != nil {
			return nil, err
		}
		if allowed {
			send = append(send, r)
		} else {
			skipped = append(skipped, r)
		}
	}
	name, notify, err := s.store(ctx, from.Profile, itemID, send, message)
	if err != nil {
		return nil, err
	}
	for _, p := range notify {
		notice := Notice{To: p, ItemID: itemID, FromName: name, Message: message, Language: s.language(ctx, p.UserID, p.ProfileID)}
		if err := s.notifier.DavyFlixNotifyTip(ctx, notice); err != nil {
			// The tip is on the recipient's home screen all the same.
			slog.WarnContext(ctx, "davyflix tips: notification failed", "error", err)
		}
	}
	return skipped, nil
}

// title resolves an episode or season to its series, and anything else to
// itself.
func (s *Service) title(ctx context.Context, id string) (string, error) {
	var title string
	err := s.pool.QueryRow(ctx, `SELECT content_id FROM media_items WHERE content_id = $1
		UNION ALL SELECT series_id FROM episodes WHERE content_id = $1
		UNION ALL SELECT series_id FROM seasons WHERE content_id = $1 LIMIT 1`, id).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrItemNotFound
	}
	if err != nil {
		return "", fmt.Errorf("davyflixtips: read title: %w", err)
	}
	return title, nil
}

// store saves the tips and returns the sender's name and the profiles for
// which this one is new, or old enough to be told about again.
func (s *Service) store(ctx context.Context, from Profile, itemID string, to []Recipient, message string) (name string, notify []Profile, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock makes requests of one sender count each other's tips.
		err := tx.QueryRow(ctx, `SELECT name FROM user_profiles WHERE user_id = $1 AND id = $2 FOR NO KEY UPDATE`, from.UserID, from.ProfileID).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRecipientNotFound
		}
		if err != nil {
			return err
		}
		var sent int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM davyflix_tips
			WHERE from_user_id = $1 AND from_profile_id = $2 AND created_at > now() - interval '1 day'`, from.UserID, from.ProfileID).Scan(&sent); err != nil {
			return err
		}
		if sent+len(to) > dailyLimit {
			return ErrTooMany
		}
		for _, r := range to {
			var isNew bool
			err := tx.QueryRow(ctx, `WITH before AS (
				SELECT created_at, dismissed_at, message FROM davyflix_tips
				WHERE to_user_id = $2 AND to_profile_id = $3 AND from_user_id = $4 AND from_profile_id = $5 AND media_item_id = $7
			), saved AS (
				INSERT INTO davyflix_tips (id, to_user_id, to_profile_id, from_user_id, from_profile_id, from_name, media_item_id, message)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT ON CONSTRAINT davyflix_tips_once DO UPDATE
				SET from_name = EXCLUDED.from_name, message = EXCLUDED.message, created_at = now(), dismissed_at = NULL
			)
			SELECT NOT EXISTS (SELECT 1 FROM before WHERE dismissed_at IS NULL AND created_at > now() - interval '`+again+`'
				AND (message <> '' OR $8 = ''))`,
				ulid.Make().String(), r.UserID, r.ProfileID, from.UserID, from.ProfileID, name, itemID, message).Scan(&isNew)
			if err != nil {
				return err
			}
			if isNew {
				notify = append(notify, r.Profile)
			}
		}
		return nil
	})
	if errors.Is(err, ErrTooMany) || errors.Is(err, ErrRecipientNotFound) {
		return "", nil, err
	}
	if err != nil {
		return "", nil, fmt.Errorf("davyflixtips: save tips: %w", err)
	}
	return name, notify, nil
}

// Received lists the profile's tips, newest first, or only those for itemID
// when it is set. A tip is gone once it is dismissed, 90 days old, or
// followed by a completed play: of the film, or of any episode of the series.
func (s *Service) Received(ctx context.Context, p Profile, itemID string) ([]Tip, error) {
	rows, _ := s.pool.Query(ctx, `SELECT t.media_item_id, t.from_name, t.message, t.created_at
		FROM davyflix_tips t
		WHERE t.to_user_id = $1 AND t.to_profile_id = $2 AND t.dismissed_at IS NULL
		  AND t.created_at > now() - interval '`+shown+`'
		  AND ($3 = '' OR t.media_item_id = $3)
		  AND NOT EXISTS (
			SELECT 1 FROM user_watch_history h
			WHERE h.user_id = t.to_user_id AND h.profile_id = t.to_profile_id AND h.completed AND h.watched_at > t.created_at
			  AND (h.media_item_id = t.media_item_id
			    OR h.media_item_id IN (SELECT e.content_id FROM episodes e WHERE e.series_id = t.media_item_id)))
		ORDER BY t.created_at DESC, t.id DESC`, p.UserID, p.ProfileID, itemID)
	tips, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Tip])
	if err != nil {
		return nil, fmt.Errorf("davyflixtips: read tips: %w", err)
	}
	return tips, nil
}

// Dismiss removes every tip for itemID from the profile's home screen.
func (s *Service) Dismiss(ctx context.Context, p Profile, itemID string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE davyflix_tips SET dismissed_at = now()
		WHERE to_user_id = $1 AND to_profile_id = $2 AND media_item_id = $3 AND dismissed_at IS NULL`, p.UserID, p.ProfileID, itemID); err != nil {
		return fmt.Errorf("davyflixtips: dismiss: %w", err)
	}
	return nil
}

// Row is the home row of the profile's tips: the titles, newest first, under
// the sender's name when they all come from one. No titles, no row.
func (s *Service) Row(ctx context.Context, p Profile) (title string, itemIDs []string, err error) {
	tips, err := s.Received(ctx, p, "")
	if err != nil || len(tips) == 0 {
		return "", nil, err
	}
	seen := map[string]bool{}
	oneSender := true
	for _, t := range tips {
		oneSender = oneSender && t.FromName == tips[0].FromName
		if !seen[t.ItemID] {
			seen[t.ItemID] = true
			itemIDs = append(itemIDs, t.ItemID)
		}
	}
	dutch := Dutch(s.language(ctx, p.UserID, p.ProfileID))
	switch {
	case oneSender && dutch:
		title = "Getipt door " + tips[0].FromName
	case oneSender:
		title = "Tipped by " + tips[0].FromName
	case dutch:
		title = "Tips voor jou"
	default:
		title = "Tips for you"
	}
	return title, itemIDs, nil
}

// Dutch reports whether text for an app language is written in Dutch, which
// it also is when the profile chose none.
func Dutch(language string) bool {
	return language == "" || strings.HasPrefix(strings.ToLower(language), "nl")
}
