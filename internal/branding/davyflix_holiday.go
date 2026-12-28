package branding

import (
	"context"
	"strings"
	"time"
)

// DavyFlix fork: holiday themes. An administrator chooses how the web client
// and the DavyFlix Android apps dress up for Christmas, New Year,
// Valentine's Day, Easter and Halloween: by date (the default), never, or one holiday forced on to try it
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
	HolidayValentine     = "valentine"
	HolidayEaster        = "easter"
	HolidayHalloween     = "halloween"
	DefaultHolidayMode   = HolidayModeAuto
	holidayModeListShown = "auto, off, christmas, new-year, valentine, easter or halloween"
)

// HolidayModes lists every valid mode, in the order Admin shows them.
var HolidayModes = []string{
	HolidayModeAuto, HolidayModeOff,
	HolidayChristmas, HolidayNewYear, HolidayValentine, HolidayEaster, HolidayHalloween,
}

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
//   - Valentine's Day: 7 to 14 February
//   - Easter: Palm Sunday to Easter Monday (moves every year)
func ActiveHoliday(mode string, on time.Time) string {
	switch mode {
	case HolidayChristmas, HolidayNewYear, HolidayValentine, HolidayEaster, HolidayHalloween:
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
	case month == time.February && day >= 7 && day <= 14:
		return HolidayValentine
	}
	easter := easterSunday(on.Year()).YearDay()
	if today := on.YearDay(); today >= easter-7 && today <= easter+1 {
		return HolidayEaster
	}
	return ""
}

// easterSunday is Western (Gregorian) Easter, by the anonymous Gregorian
// algorithm.
func easterSunday(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	h := (19*a + b - b/4 - (b-(b+8)/25+1)/3 + 15) % 30
	l := (32 + 2*(b%4) + 2*(c/4) - h - c%4) % 7
	m := (a + 11*h + 22*l) / 451
	n := h + l - 7*m + 114
	return time.Date(year, time.Month(n/31), n%31+1, 0, 0, 0, 0, time.UTC)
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
