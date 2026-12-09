package handlers

import "testing"

func TestDavyFlixClientLabel(t *testing.T) {
	for _, tc := range []struct{ name, channel, wantName, wantChannel string }{
		{"Silo Android TV", "sideload", "DavyFlix Android TV", ""},
		{"Vio Android", "release", "DavyFlix Android", "release"},
		{"DavyFlix Android TV", "dev", "DavyFlix Android TV", "dev"},
		{"Infuse-Direct", "", "Infuse-Direct", ""},
		{"Silo", "", "Silo", ""},
	} {
		if got := davyflixClientName(tc.name); got != tc.wantName {
			t.Errorf("davyflixClientName(%q) = %q, want %q", tc.name, got, tc.wantName)
		}
		if got := davyflixClientChannel(tc.channel); got != tc.wantChannel {
			t.Errorf("davyflixClientChannel(%q) = %q, want %q", tc.channel, got, tc.wantChannel)
		}
	}
	if !davyflixIsWebClient(davyflixClientName("Vio Web")) {
		t.Error("Vio Web should read as DavyFlix Web")
	}
}
