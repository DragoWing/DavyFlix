package catalog

import (
	"reflect"
	"testing"
	"time"
)

func TestDavyFlixPreparedVersionsStayBelowHigherResolutions(t *testing.T) {
	probed := time.Now()
	for _, tc := range []struct {
		name     string
		versions []FileVersion
		want     []int
	}{
		{"a read 720p stays behind 1080p", []FileVersion{
			{FileID: 1, Resolution: "1080p"},
			{FileID: 2, Resolution: "720p"},
			{FileID: 3, Resolution: "720p", ProbedAt: &probed},
		}, []int{1, 3, 2}},
		{"a read 1080p goes first", []FileVersion{
			{FileID: 1, Resolution: "1080p"},
			{FileID: 2, Resolution: "720p", ProbedAt: &probed},
			{FileID: 3, Resolution: "1080p", ProbedAt: &probed},
		}, []int{3, 1, 2}},
		{"a failed 1080p holds nothing back", []FileVersion{
			{FileID: 1, Resolution: "1080p", Failed: true},
			{FileID: 2, Resolution: "720p", ProbedAt: &probed},
		}, []int{2, 1}},
		{"read versions keep the provider's order", []FileVersion{
			{FileID: 1, Resolution: "720p", ProbedAt: &probed},
			{FileID: 2, Resolution: "1080p", ProbedAt: &probed},
		}, []int{1, 2}},
	} {
		if got := versionIDs(davyflixPreparedVersionsFirst(tc.versions)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: order = %v, want %v", tc.name, got, tc.want)
		}
	}
}
