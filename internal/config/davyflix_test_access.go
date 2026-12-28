package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DavyFlixTestAccessSettingKey lists the accounts, as comma-separated ids,
// that may use the DavyFlix test server besides administrators (Admin ->
// Users -> an account -> Access). The live server ignores it.
const DavyFlixTestAccessSettingKey = "access.davyflix_test_user_ids"

// ParseDavyFlixTestAccess reads the stored list.
func ParseDavyFlixTestAccess(value string) ([]int, error) {
	ids := []int{}
	for part := range strings.SplitSeq(value, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		id, err := strconv.Atoi(part)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("%s must be account ids separated by commas", DavyFlixTestAccessSettingKey)
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func normalizeDavyFlixTestAccess(value string) (string, error) {
	ids, err := ParseDavyFlixTestAccess(value)
	if err != nil {
		return "", err
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.Itoa(id)
	}
	return strings.Join(out, ","), nil
}
