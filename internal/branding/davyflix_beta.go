package branding

import (
	"context"
	"slices"

	"github.com/Silo-Server/silo-server/internal/config"
)

// DavyFlixBetaTester reports whether an administrator turned on Beta Tester
// for the account (Admin -> Users -> an account -> Access).
func (s *Service) DavyFlixBetaTester(ctx context.Context, userID int) (bool, error) {
	if s == nil || s.settings == nil {
		return false, nil
	}
	value, err := s.settings.Get(ctx, config.DavyFlixTestAccessSettingKey)
	if err != nil {
		return false, err
	}
	ids, err := config.ParseDavyFlixTestAccess(value)
	return slices.Contains(ids, userID), err
}
