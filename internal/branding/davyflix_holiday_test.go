package branding

import (
	"testing"
	"time"
)

func TestDavyFlixActiveHoliday(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 12, 0, 0, 0, time.UTC) }
	cases := []struct {
		mode string
		on   time.Time
		want string
	}{
		{HolidayModeAuto, day(time.October, 24), ""},
		{HolidayModeAuto, day(time.October, 25), HolidayHalloween},
		{HolidayModeAuto, day(time.November, 1), HolidayHalloween},
		{HolidayModeAuto, day(time.November, 2), ""},
		{HolidayModeAuto, day(time.December, 5), ""},
		{HolidayModeAuto, day(time.December, 6), HolidayChristmas},
		{HolidayModeAuto, day(time.December, 27), HolidayChristmas},
		{HolidayModeAuto, day(time.December, 28), HolidayNewYear},
		{HolidayModeAuto, day(time.January, 2), HolidayNewYear},
		{HolidayModeAuto, day(time.January, 3), ""},
		{HolidayModeOff, day(time.December, 24), ""},
		{HolidayChristmas, day(time.July, 1), HolidayChristmas},
		{HolidayHalloween, day(time.December, 24), HolidayHalloween},
	}
	for _, tc := range cases {
		if got := ActiveHoliday(tc.mode, tc.on); got != tc.want {
			t.Errorf("ActiveHoliday(%q, %s) = %q, want %q", tc.mode, tc.on.Format("01-02"), got, tc.want)
		}
	}
	if mode, ok := ParseHolidayMode(" Christmas "); mode != HolidayChristmas || !ok {
		t.Errorf("ParseHolidayMode trims and lowercases, got %q %v", mode, ok)
	}
	if mode, ok := ParseHolidayMode("easter"); mode != DefaultHolidayMode || ok {
		t.Errorf("ParseHolidayMode rejects unknown modes, got %q %v", mode, ok)
	}
}
