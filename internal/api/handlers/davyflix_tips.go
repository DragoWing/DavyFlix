package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/davyflixtips"
	"github.com/Silo-Server/silo-server/internal/sections"
	"github.com/Silo-Server/silo-server/internal/settingskeys"
	"github.com/Silo-Server/silo-server/internal/settingsresolve"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// DavyFlix fork: the home row of titles other profiles recommended.

// DavyFlixTipsRow answers the row's title and titles (*davyflixtips.Service).
type DavyFlixTipsRow interface {
	Row(ctx context.Context, p davyflixtips.Profile) (title string, itemIDs []string, err error)
}

// injectDavyFlixTips puts the row after the leading Continue rows, or first
// when Home does not start with one. Home does without it when it fails.
func (h *SectionHandler) injectDavyFlixTips(ctx context.Context, resolved []sections.ResolvedSection, userID int) []sections.ResolvedSection {
	profileID := apimw.GetProfileID(ctx)
	if h.DavyFlixTips == nil || userID <= 0 || profileID == "" {
		return resolved
	}
	title, itemIDs, err := h.DavyFlixTips.Row(ctx, davyflixtips.Profile{UserID: userID, ProfileID: profileID})
	if err != nil {
		slog.WarnContext(ctx, "davyflix tips: home row left out", "component", "api", "error", err)
		return resolved
	}
	if len(itemIDs) == 0 {
		return resolved
	}
	row, err := sections.DavyFlixTipsSection(title, itemIDs)
	if err != nil {
		return resolved
	}
	at := 0
	for i, s := range resolved {
		if s.SectionType == sections.SectionContinueWatching {
			at = i + 1
		} else if at > 0 {
			break
		}
	}
	return slices.Insert(slices.Clone(resolved), at, row)
}

// DavyFlixProfileLanguage is the app language a profile chose, "" when it
// chose none or it cannot be read.
func DavyFlixProfileLanguage(ctx context.Context, provider userstore.UserStoreProvider, userID int, profileID string) string {
	if provider == nil {
		return ""
	}
	store, err := provider.ForUser(ctx, userID)
	if err != nil || store == nil {
		return ""
	}
	resolver, err := dialogueSettingsResolver()
	if err != nil {
		return ""
	}
	resolved, err := resolver.Resolve(ctx, store, settingsresolve.Context{ProfileID: profileID}, []string{settingskeys.UiAppLanguage}, nil)
	if err != nil {
		return ""
	}
	for _, eff := range resolved {
		var language string
		if eff.Key == settingskeys.UiAppLanguage && json.Unmarshal(eff.Value, &language) == nil {
			return language
		}
	}
	return ""
}
