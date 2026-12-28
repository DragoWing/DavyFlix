package auth

import (
	"context"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlixTestAccessReader returns the accounts an administrator let onto the
// test server.
type DavyFlixTestAccessReader func(context.Context) ([]int, error)

var davyflixTestAccess atomic.Pointer[DavyFlixTestAccessReader]

// SetDavyFlixTestAccess makes this process a DavyFlix test server: from then
// on only administrators and the accounts read returns may sign in or send
// requests. The live server never calls it, so it admits everyone.
func SetDavyFlixTestAccess(read DavyFlixTestAccessReader) { davyflixTestAccess.Store(&read) }

// DavyFlixTestAccessAllowed reports whether the account may use this server.
// A list that cannot be read admits administrators only.
func DavyFlixTestAccessAllowed(ctx context.Context, userID int, role string) bool {
	read := davyflixTestAccess.Load()
	if read == nil || role == models.RoleAdmin {
		return true
	}
	ids, err := (*read)(ctx)
	if err != nil {
		slog.WarnContext(ctx, "davyflix test server: reading who has access failed", "error", err)
		return false
	}
	return slices.Contains(ids, userID)
}
