package envutil

import (
	"os"
	"strings"
)

// DavyFlix: every SILO_* and VIO_* environment variable can also be set as
// DAVYFLIX_*. Upstream code reads a mix of SILO_ names, VIO_ names and pairs
// of both, so instead of touching each reader, the process environment is
// made consistent once, before anything reads it: for each variable name
// after the prefix, the first non-empty value in the order DAVYFLIX_, VIO_,
// SILO_ is copied to all three names. A compose file with only VIO_ or only
// SILO_ names keeps working, and DAVYFLIX_ wins when names disagree.
//
// It runs in this package's init, which Go finishes before the init of any
// package that imports envutil. Child processes (plugins, ffmpeg) inherit
// the aligned environment.

// BrandEnvPrefixes lists the accepted variable prefixes, highest priority first.
var BrandEnvPrefixes = []string{"DAVYFLIX_", "VIO_", "SILO_"}

// BrandEnvOverride records a variable whose value was replaced because a
// higher-priority name carried another value.
type BrandEnvOverride struct {
	Winner, Loser string
}

var brandEnvOverrides []BrandEnvOverride

func init() { brandEnvOverrides = AlignBrandEnv() }

// BrandEnvOverrides returns the conflicts the startup alignment resolved, so
// the server can log them once logging is configured. Values are never
// included: some of these variables hold secrets.
func BrandEnvOverrides() []BrandEnvOverride {
	return append([]BrandEnvOverride(nil), brandEnvOverrides...)
}

// AlignBrandEnv applies the DAVYFLIX_ > VIO_ > SILO_ rule to the current
// process environment and returns the names it overrode.
func AlignBrandEnv() []BrandEnvOverride {
	suffixes := map[string]struct{}{}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		for _, prefix := range BrandEnvPrefixes {
			if suffix, ok := strings.CutPrefix(name, prefix); ok && suffix != "" {
				suffixes[suffix] = struct{}{}
			}
		}
	}
	var overrides []BrandEnvOverride
	for suffix := range suffixes {
		winner, value := "", ""
		for _, prefix := range BrandEnvPrefixes {
			if v := os.Getenv(prefix + suffix); strings.TrimSpace(v) != "" {
				winner, value = prefix+suffix, v
				break
			}
		}
		if winner == "" {
			continue
		}
		for _, prefix := range BrandEnvPrefixes {
			name := prefix + suffix
			current, set := os.LookupEnv(name)
			if set && current == value {
				continue
			}
			if set && strings.TrimSpace(current) != "" {
				overrides = append(overrides, BrandEnvOverride{Winner: winner, Loser: name})
			}
			_ = os.Setenv(name, value)
		}
	}
	return overrides
}
