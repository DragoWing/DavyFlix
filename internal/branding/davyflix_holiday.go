package branding

import (
	"context"
	"strings"
	"time"
)

// DavyFlix fork: holiday themes. An administrator chooses how the web client
// and the DavyFlix Android apps dress up for Christmas, New Year and
// Halloween: by date (the default), never, or one holiday forced on to try it
// out. While a holiday is active every profile shows its theme; afterwards
// each profile is back on its own `ui.davyflix_theme`.

// KeyDavyFlixHolidayTheme is the server setting that holds the mode.
const KeyDavyFlixHolidayTheme = "branding.davyflix_holiday_theme"

// Holiday modes. Auto follows the calendar; Off never shows a holiday; a
// holiday id forces that holiday regardless of the date.
const (
	HolidayModeAuto      = "auto"
	HolidayModeOff       = "off"
	HolidayChristmas     = "christmas"
	HolidayNewYear       = "new-year"
	HolidayHalloween     = "halloween"
	DefaultHolidayMode   = HolidayModeAuto
	holidayModeListShown = "auto, off, christmas, new-year or halloween"
)

// HolidayModes lists every valid mode, in the order Admin shows them.
var HolidayModes = []string{HolidayModeAuto, HolidayModeOff, HolidayChristmas, HolidayNewYear, HolidayHalloween}

// HolidayModeHint names the valid modes for an error message.
func HolidayModeHint() string { return holidayModeListShown }

// ParseHolidayMode returns the mode a stored value means; anything unknown,
// including an empty value, is the default.
func ParseHolidayMode(raw string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	for _, mode := range HolidayModes {
		if value == mode {
			return mode, true
		}
	}
	return DefaultHolidayMode, value == ""
}

// ActiveHoliday resolves a mode on a date: the forced holiday, the holiday
// whose window holds the date in auto mode, or "" for none. The windows are
// inclusive and the same in every client:
//
//   - Halloween: 25 October to 1 November
//   - Christmas: 6 to 27 December
//   - New Year: 28 December to 2 January
func ActiveHoliday(mode string, on time.Time) string {
	switch mode {
	case HolidayChristmas, HolidayNewYear, HolidayHalloween:
		return mode
	case HolidayModeOff:
		return ""
	}
	month, day := on.Month(), on.Day()
	switch {
	case month == time.October && day >= 25, month == time.November && day <= 1:
		return HolidayHalloween
	case month == time.December && day >= 6 && day <= 27:
		return HolidayChristmas
	case month == time.December && day >= 28, month == time.January && day <= 2:
		return HolidayNewYear
	}
	return ""
}

// DavyFlixHolidayMode reads the administrator's holiday mode. A read error
// falls back to the default, as Load does for the rest of the branding.
func (s *Service) DavyFlixHolidayMode(ctx context.Context) string {
	if s == nil || s.settings == nil {
		return DefaultHolidayMode
	}
	raw, err := s.settings.Get(ctx, KeyDavyFlixHolidayTheme)
	if err != nil {
		return DefaultHolidayMode
	}
	mode, _ := ParseHolidayMode(raw)
	return mode
}
