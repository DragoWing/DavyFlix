package auth

import (
	"context"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlixTestAccessReader returns the profiles an administrator made a beta
// tester.
type DavyFlixTestAccessReader func(context.Context) ([]config.DavyFlixTestProfile, error)

var davyflixTestAccess atomic.Pointer[DavyFlixTestAccessReader]

// SetDavyFlixTestAccess makes this process a DavyFlix test server: from then
// on only administrators and accounts with a beta tester profile may sign in
// or send requests. The live server never calls it, so it admits everyone.
func SetDavyFlixTestAccess(read DavyFlixTestAccessReader) { davyflixTestAccess.Store(&read) }

// DavyFlixTestAccessAllowed reports whether the account may use this server.
// A list that cannot be read admits administrators only.
func DavyFlixTestAccessAllowed(ctx context.Context, userID int, role string) bool {
	return davyflixTestAllowed(ctx, role, func(t config.DavyFlixTestProfile) bool { return t.UserID == userID })
}

// DavyFlixTestProfileAllowed reports whether the profile belongs on this
// server. An account signs in as a whole, so on the test server its other
// profiles are sent back to the normal one by the clients.
func DavyFlixTestProfileAllowed(ctx context.Context, userID int, profileID, role string) bool {
	tester := config.DavyFlixTestProfile{UserID: userID, ProfileID: profileID}
	return davyflixTestAllowed(ctx, role, func(t config.DavyFlixTestProfile) bool { return t == tester })
}

func davyflixTestAllowed(ctx context.Context, role string, match func(config.DavyFlixTestProfile) bool) bool {
	read := davyflixTestAccess.Load()
	if read == nil || role == models.RoleAdmin {
		return true
	}
	testers, err := (*read)(ctx)
	if err != nil {
		slog.WarnContext(ctx, "davyflix test server: reading who has access failed", "error", err)
		return false
	}
	return slices.ContainsFunc(testers, match)
}
