package apiv2

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/davyflixcinema"
)

// DavyFlix fork, "Bioscoopstand": the lamps in Home Assistant follow what a
// chosen screen plays. The webhook and the screens are server settings
// (internal/config/davyflix_cinema_settings.go).

// DavyFlixCinemaService lists screens and sends the test (*davyflixcinema.Service).
type DavyFlixCinemaService interface {
	Devices(ctx context.Context) ([]davyflixcinema.Device, error)
	Test(ctx context.Context) error
}

// AdminDavyFlixCinemaDevice is a screen that can be followed.
type AdminDavyFlixCinemaDevice struct {
	ID         string   `json:"id" example:"8d2f6a4e-3c1b-4e5f-9a7d-0b1c2d3e4f50"`
	Name       string   `json:"name" doc:"Empty when the device has none" example:"SHIELD Android TV"`
	Platform   string   `json:"platform" example:"Android TV"`
	Profiles   []string `json:"profiles" nullable:"false" doc:"Names of the profiles that used it, the last one first" example:"[\"Davy\"]"`
	LastSeenAt Instant  `json:"last_seen_at"`
}

type AdminDavyFlixCinemaDevicesOutput struct {
	Body Collection[AdminDavyFlixCinemaDevice]
}

func registerDavyFlixCinema(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/admin/davyflix/cinema/devices", "listAdminDavyFlixCinemaDevices", tagDavyFlixPresence,
			"List the screens used in the last 90 days, to choose which ones the lamps follow (DavyFlix)."),
		Class: ClassActingAdmin, ServiceBacked: true,
	}, reg.listAdminDavyFlixCinemaDevices)
	test := humaOp(http.MethodPost, Prefix+"/admin/davyflix/cinema/test", "testAdminDavyFlixCinema", tagDavyFlixPresence,
		"Send a test event to the saved Home Assistant webhook (DavyFlix). Home Assistant answers success for an unknown webhook too, so only the lamps show that the automation works.")
	test.DefaultStatus = http.StatusNoContent
	Register(reg, Operation{
		Operation: test, Class: ClassActingAdmin, DemoRestricted: true, ServiceBacked: true, RetrySafety: RetrySafetyNonRetryable,
	}, reg.testAdminDavyFlixCinema)
}

func (reg *Registry) listAdminDavyFlixCinemaDevices(ctx context.Context, _ *struct{}) (*AdminDavyFlixCinemaDevicesOutput, error) {
	if reg.deps.DavyFlixCinema == nil {
		return nil, unavailable("cinema mode")
	}
	devices, err := reg.deps.DavyFlixCinema.Devices(ctx)
	if err != nil {
		return nil, serviceProblem(err)
	}
	items := make([]AdminDavyFlixCinemaDevice, 0, len(devices))
	for _, d := range devices {
		items = append(items, AdminDavyFlixCinemaDevice{ID: d.ID, Name: d.Name, Platform: d.Platform, Profiles: d.Profiles, LastSeenAt: NewInstant(d.LastSeenAt)})
	}
	return &AdminDavyFlixCinemaDevicesOutput{Body: NewCollection(items)}, nil
}

func (reg *Registry) testAdminDavyFlixCinema(ctx context.Context, _ *struct{}) (*struct{}, error) {
	if reg.deps.DavyFlixCinema == nil {
		return nil, unavailable("cinema mode")
	}
	err := reg.deps.DavyFlixCinema.Test(ctx)
	switch {
	case errors.Is(err, davyflixcinema.ErrNotConfigured):
		return nil, NewProblem(TypeCapabilityNotConfigured, "Save the Home Assistant webhook first.")
	case err != nil:
		slog.WarnContext(ctx, "davyflix cinema: test failed", "error", err)
		return nil, NewProblem(TypeDependencyUnavailable, "Home Assistant could not be reached: "+err.Error()+".")
	}
	return nil, nil
}
