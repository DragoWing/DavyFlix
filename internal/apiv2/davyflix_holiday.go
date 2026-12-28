package apiv2

import (
	"context"
	"net/http"
	"time"

	"github.com/Silo-Server/silo-server/internal/branding"
)

// DavyFlix fork: the holiday theme mode for the web client and the DavyFlix
// Android apps (see internal/branding/davyflix_holiday.go). Public, like the
// rest of the branding, so the login screen dresses up too.

type davyFlixHolidayModeReader interface {
	DavyFlixHolidayMode(context.Context) string
}

// DavyFlixHolidayTheme is the administrator's holiday mode and the holiday it
// resolves to on the server's date. Clients resolve auto on their own date
// with the same windows, so the theme changes at the viewer's midnight.
type DavyFlixHolidayTheme struct {
	Mode   string `json:"mode" enum:"auto,off,christmas,new-year,valentine,easter,halloween" doc:"auto follows the calendar, off never shows a holiday, a holiday id forces that holiday."`
	Active string `json:"active" enum:",christmas,new-year,valentine,easter,halloween" doc:"The holiday the mode resolves to on the server's date, or empty for none."`
}

type DavyFlixHolidayThemeOutput struct{ Body DavyFlixHolidayTheme }

func registerDavyFlixHoliday(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/davyflix/holiday-theme", "getDavyFlixHolidayTheme", "branding",
			"Read the holiday theme mode (DavyFlix)."),
		Class: ClassPublic, ServiceBacked: true,
	}, func(ctx context.Context, _ *struct{}) (*DavyFlixHolidayThemeOutput, error) {
		mode := reg.davyFlixHolidayMode(ctx)
		return &DavyFlixHolidayThemeOutput{Body: DavyFlixHolidayTheme{Mode: mode, Active: branding.ActiveHoliday(mode, time.Now())}}, nil
	})
}

// davyFlixHolidayMode is the administrator's holiday mode, also returned by
// getBranding so the web client needs no extra request at boot.
func (reg *Registry) davyFlixHolidayMode(ctx context.Context) string {
	if reader, ok := reg.deps.Branding.(davyFlixHolidayModeReader); ok && reader != nil {
		return reader.DavyFlixHolidayMode(ctx)
	}
	return branding.DefaultHolidayMode
}
