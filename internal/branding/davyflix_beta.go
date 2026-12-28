package branding

import (
	"context"
	"slices"

	"github.com/Silo-Server/silo-server/internal/config"
)

// DavyFlixDeviceProfiles returns the profiles that recently watched on a
// device.
type DavyFlixDeviceProfiles func(ctx context.Context, deviceID string) ([]config.DavyFlixTestProfile, error)

// SetDavyFlixDeviceProfiles lets DavyFlixBetaTester see who shares a device.
func (s *Service) SetDavyFlixDeviceProfiles(read DavyFlixDeviceProfiles) {
	s.davyflixDeviceProfiles = read
}

// DavyFlixBetaTester reports whether the app on this device becomes the beta
// for the profile. That takes an administrator who made the profile a beta
// tester (Admin -> Users -> an account -> Access). A device has one app for
// all its profiles, so one that somebody else watches on stays on the normal
// app and server.
func (s *Service) DavyFlixBetaTester(ctx context.Context, userID int, profileID, deviceID string) (bool, error) {
	if s == nil || s.settings == nil || profileID == "" {
		return false, nil
	}
	value, err := s.settings.Get(ctx, config.DavyFlixTestAccessSettingKey)
	if err != nil {
		return false, err
	}
	testers, err := config.ParseDavyFlixTestAccess(value)
	if err != nil || !slices.Contains(testers, config.DavyFlixTestProfile{UserID: userID, ProfileID: profileID}) {
		return false, err
	}
	if s.davyflixDeviceProfiles == nil || deviceID == "" {
		return true, nil
	}
	viewers, err := s.davyflixDeviceProfiles(ctx, deviceID)
	if err != nil {
		return false, err
	}
	shared := slices.ContainsFunc(viewers, func(p config.DavyFlixTestProfile) bool { return !slices.Contains(testers, p) })
	return !shared, nil
}
