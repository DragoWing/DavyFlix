package handlers

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Silo-Server/silo-server/internal/profileavatar"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// withDavyFlixDefaultAvatar gives a profile without an avatar the built-in one
// the profile list shows for it. That one depends on the whole household, which
// is only read when the profile has no avatar.
func withDavyFlixDefaultAvatar(ctx context.Context, store userstore.UserStore, p userstore.Profile) userstore.Profile {
	if strings.TrimSpace(p.Avatar) != "" {
		return p
	}
	household, err := store.ListProfiles(ctx)
	if err != nil {
		slog.WarnContext(ctx, "davyflix: default avatar without the household", "component", "api", "profile_id", p.ID, "error", err)
	}
	for _, member := range profileavatar.WithDavyFlixDefaults(household) {
		if member.ID == p.ID {
			p.Avatar = member.Avatar
			return p
		}
	}
	return profileavatar.WithDavyFlixDefaults([]userstore.Profile{p})[0]
}
