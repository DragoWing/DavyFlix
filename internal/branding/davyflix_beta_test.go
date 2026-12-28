package branding

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/config"
)

type davyflixBetaSettings struct{ SettingsStore }

func (davyflixBetaSettings) Get(context.Context, string) (string, error) {
	return "3:daughter,4:guest", nil
}

func TestDavyFlixBetaTesterIsPerProfileAndNeverOnASharedDevice(t *testing.T) {
	service := NewService(davyflixBetaSettings{}, nil)
	service.SetDavyFlixDeviceProfiles(func(_ context.Context, device string) ([]config.DavyFlixTestProfile, error) {
		viewers := []config.DavyFlixTestProfile{{UserID: 3, ProfileID: "daughter"}, {UserID: 4, ProfileID: "guest"}}
		if device == "family-tv" {
			viewers = append(viewers, config.DavyFlixTestProfile{UserID: 3, ProfileID: "parents"})
		}
		return viewers, nil
	})
	for _, tc := range []struct {
		profile, device string
		want            bool
	}{
		{"daughter", "her-phone", true},
		{"daughter", "", true},
		{"daughter", "family-tv", false},
		{"parents", "her-phone", false},
		{"guest", "her-phone", false}, // the profile of another account
		{"", "her-phone", false},
	} {
		got, err := service.DavyFlixBetaTester(t.Context(), 3, tc.profile, tc.device)
		if err != nil || got != tc.want {
			t.Errorf("profile %q on %q = %v, %v; want %v", tc.profile, tc.device, got, err, tc.want)
		}
	}
}
