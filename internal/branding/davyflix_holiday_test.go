package branding

import (
	"testing"
	"time"
)

func TestDavyFlixActiveHoliday(t *testing.T) {
	on := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 12, 0, 0, 0, time.UTC)
	}
	day := func(month time.Month, d int) time.Time { return on(2026, month, d) }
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
		{HolidayModeAuto, day(time.February, 6), ""},
		{HolidayModeAuto, day(time.February, 7), HolidayValentine},
		{HolidayModeAuto, day(time.February, 14), HolidayValentine},
		{HolidayModeAuto, day(time.February, 15), ""},
		// Easter Sunday: 5 April 2026, 28 March 2027, 16 April 2028 (a leap year).
		{HolidayModeAuto, on(2026, time.March, 28), ""},
		{HolidayModeAuto, on(2026, time.March, 29), HolidayEaster},
		{HolidayModeAuto, on(2026, time.April, 6), HolidayEaster},
		{HolidayModeAuto, on(2026, time.April, 7), ""},
		{HolidayModeAuto, on(2027, time.March, 21), HolidayEaster},
		{HolidayModeAuto, on(2027, time.March, 30), ""},
		{HolidayModeAuto, on(2028, time.April, 17), HolidayEaster},
		{HolidayModeAuto, on(2028, time.April, 18), ""},
		{HolidayModeOff, day(time.December, 24), ""},
		{HolidayChristmas, day(time.July, 1), HolidayChristmas},
		{HolidayHalloween, day(time.December, 24), HolidayHalloween},
	}
	for _, tc := range cases {
		if got := ActiveHoliday(tc.mode, tc.on); got != tc.want {
			t.Errorf("ActiveHoliday(%q, %s) = %q, want %q", tc.mode, tc.on.Format("2006-01-02"), got, tc.want)
		}
	}
	if mode, ok := ParseHolidayMode(" Christmas "); mode != HolidayChristmas || !ok {
		t.Errorf("ParseHolidayMode trims and lowercases, got %q %v", mode, ok)
	}
	if mode, ok := ParseHolidayMode("carnival"); mode != DefaultHolidayMode || ok {
		t.Errorf("ParseHolidayMode rejects unknown modes, got %q %v", mode, ok)
	}
}
