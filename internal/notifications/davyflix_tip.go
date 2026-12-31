package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Silo-Server/silo-server/internal/davyflixtips"
	"github.com/oklog/ulid/v2"
)

// DeliveryTypeDavyFlixTip tells a profile that another one recommended it a
// title (DavyFlix fork, internal/davyflixtips).
const DeliveryTypeDavyFlixTip = "davyflix.tip"

// DavyFlixTipFlags is the reason_flags shape of a tip.
type DavyFlixTipFlags struct {
	From     string `json:"tip_from"`
	Message  string `json:"tip_message,omitempty"`
	Language string `json:"tip_language,omitempty"`
}

var _ davyflixtips.Notifier = (*System)(nil)

// DavyFlixCanOpen reports whether the catalog shows the title to the profile.
func (s *System) DavyFlixCanOpen(ctx context.Context, userID int, profileID, contentID string) (bool, error) {
	recipient := newRecipientAccess(s.scopes)
	// The resolver reads through the pool: resolve before a transaction holds
	// a connection.
	if scope, err := recipient.scope(ctx, userID, profileID); err != nil || scope == nil {
		return false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin tip access tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return recipient.canOpen(ctx, tx, userID, profileID, contentID, 0)
}

// DavyFlixNotifyTip posts a tip to the recipient's inbox and devices, unless
// the profile has notifications off. Webhooks do not carry it.
func (s *System) DavyFlixNotifyTip(ctx context.Context, n davyflixtips.Notice) error {
	enabled, err := s.notificationsEnabled(ctx, n.To.UserID, n.To.ProfileID)
	if err != nil || !enabled {
		return err
	}
	flags, err := json.Marshal(DavyFlixTipFlags{From: n.FromName, Message: n.Message, Language: n.Language})
	if err != nil {
		return err
	}
	_, err = s.DispatchOperational(ctx, Delivery{
		ID:          ulid.Make().String(),
		UserID:      n.To.UserID,
		ProfileID:   n.To.ProfileID,
		SeriesID:    &n.ItemID,
		Type:        DeliveryTypeDavyFlixTip,
		ReasonFlags: flags,
	}, OperationalDispatch{})
	return err
}

// davyFlixTipDisplay reads "Tip van Davy" over "Heat: Deze moet je zien!".
func davyFlixTipDisplay(row DeliveryRow, display NotificationDisplay) NotificationDisplay {
	var flags DavyFlixTipFlags
	_ = json.Unmarshal(row.ReasonFlags, &flags)
	display.Category = "davyflix_tip"
	display.Title = "Tip from " + flags.From
	if davyflixtips.Dutch(flags.Language) {
		display.Title = "Tip van " + flags.From
	}
	parts := make([]string, 0, 2)
	for _, part := range []string{row.SeriesTitle, flags.Message} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	display.Body = truncateDisplayText(strings.Join(parts, ": "), displayBodyMaxLen)
	if row.SeriesID != nil && *row.SeriesID != "" {
		display.ThreadID = "item:" + *row.SeriesID
		display.URL = "/item/" + *row.SeriesID
	}
	return display
}
