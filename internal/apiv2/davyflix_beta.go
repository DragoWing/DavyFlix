package apiv2

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// DavyFlix fork: tells the Android apps whether this account is a beta tester.
// A tester's app updates to the beta build and connects to the test server.
// Every server answers it, so an app also learns that it is over.

type davyFlixBetaReader interface {
	DavyFlixBetaTester(ctx context.Context, userID int) (bool, error)
}

// DavyFlixBeta is the signed-in account's beta access.
type DavyFlixBeta struct {
	Tester bool `json:"tester" doc:"True when an administrator turned on Beta Tester for this account. False for an administrator who did not turn it on for their own account."`
}

type DavyFlixBetaOutput struct{ Body DavyFlixBeta }

func registerDavyFlixBeta(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/davyflix/beta", "getDavyFlixBeta", "branding",
			"Read whether the signed-in account is a beta tester (DavyFlix)."),
		Class: ClassProfileScoped, ProfileOptional: true, ServiceBacked: true,
	}, func(ctx context.Context, _ *struct{}) (*DavyFlixBetaOutput, error) {
		out := &DavyFlixBetaOutput{}
		claims := claimsFrom(ctx)
		reader, ok := reg.deps.Branding.(davyFlixBetaReader)
		if claims == nil || !ok || reader == nil {
			return out, nil
		}
		tester, err := reader.DavyFlixBetaTester(ctx, claims.UserID)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("beta access could not be read")
		}
		out.Body.Tester = tester
		return out, nil
	})
}
