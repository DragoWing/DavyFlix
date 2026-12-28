package apiv2

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Silo-Server/silo-server/internal/auth"
)

// DavyFlix fork: tells the Android apps whether this profile is a beta tester.
// A tester's app updates to the beta build and connects to the test server.
// Every server answers it, so an app also learns that it is over.

type davyFlixBetaReader interface {
	DavyFlixBetaTester(ctx context.Context, userID int, profileID, deviceID string) (bool, error)
}

// DavyFlixBeta is the active profile's beta access.
type DavyFlixBeta struct {
	Tester  bool `json:"tester" doc:"True when the app on this device becomes the beta: an administrator made the active profile a beta tester, and nobody else watched on this device in the last two weeks. False without an active profile."`
	Blocked bool `json:"blocked" doc:"True when this is the test server and the active profile is not a beta tester, so it belongs on the normal server. Never true for an administrator."`
}

// DavyFlixBetaInput is the getDavyFlixBeta request.
type DavyFlixBetaInput struct {
	DeviceID string `header:"X-Silo-Device-Id" maxLength:"128" doc:"The stable device identifier; without it only the profile counts" example:"tv-1"`
}

type DavyFlixBetaOutput struct{ Body DavyFlixBeta }

func registerDavyFlixBeta(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/davyflix/beta", "getDavyFlixBeta", "branding",
			"Read whether the active profile is a beta tester (DavyFlix)."),
		Class: ClassProfileScoped, ProfileOptional: true, ServiceBacked: true,
	}, func(ctx context.Context, in *DavyFlixBetaInput) (*DavyFlixBetaOutput, error) {
		out := &DavyFlixBetaOutput{}
		claims := claimsFrom(ctx)
		reader, ok := reg.deps.Branding.(davyFlixBetaReader)
		if claims == nil || !ok || reader == nil {
			return out, nil
		}
		profile := profileFrom(ctx)
		tester, err := reader.DavyFlixBetaTester(ctx, claims.UserID, profile, in.DeviceID)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("beta access could not be read")
		}
		out.Body.Tester = tester
		out.Body.Blocked = profile != "" && claims.ImpersonatorUserID == nil &&
			!auth.DavyFlixTestProfileAllowed(ctx, claims.UserID, profile, claims.Role)
		return out, nil
	})
}
