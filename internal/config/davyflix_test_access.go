package config

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DavyFlixTestAccessSettingKey lists the profiles that are beta testers, as
// comma-separated account:profile ids (Admin -> Users -> an account ->
// Access). The other profiles of the account stay on the normal server.
const DavyFlixTestAccessSettingKey = "access.davyflix_test_profiles"

// DavyFlixTestProfile is one beta tester.
type DavyFlixTestProfile struct {
	UserID    int
	ProfileID string
}

// ParseDavyFlixTestAccess reads the stored list.
func ParseDavyFlixTestAccess(value string) ([]DavyFlixTestProfile, error) {
	testers := []DavyFlixTestProfile{}
	for part := range strings.SplitSeq(value, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		user, profile, _ := strings.Cut(part, ":")
		id, err := strconv.Atoi(user)
		if err != nil || id <= 0 || profile == "" {
			return nil, fmt.Errorf("%s must be account:profile ids separated by commas", DavyFlixTestAccessSettingKey)
		}
		testers = append(testers, DavyFlixTestProfile{UserID: id, ProfileID: profile})
	}
	slices.SortFunc(testers, func(a, b DavyFlixTestProfile) int {
		return cmp.Or(cmp.Compare(a.UserID, b.UserID), cmp.Compare(a.ProfileID, b.ProfileID))
	})
	return slices.Compact(testers), nil
}

func normalizeDavyFlixTestAccess(value string) (string, error) {
	testers, err := ParseDavyFlixTestAccess(value)
	if err != nil {
		return "", err
	}
	out := make([]string, len(testers))
	for i, t := range testers {
		out[i] = strconv.Itoa(t.UserID) + ":" + t.ProfileID
	}
	return strings.Join(out, ","), nil
}
