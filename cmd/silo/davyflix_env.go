package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/davyflixpaths"
	"github.com/Silo-Server/silo-server/internal/envutil"
	"github.com/Silo-Server/silo-server/internal/plugins"
)

// logBrandEnvOverrides reports, once logging is set up, each SILO_/VIO_
// variable whose value a DAVYFLIX_ or VIO_ name replaced (see
// envutil.AlignBrandEnv). Values stay out of the log.
func logBrandEnvOverrides() {
	for _, o := range envutil.BrandEnvOverrides() {
		slog.Warn("environment variable overridden by a higher-priority name",
			"used", o.Winner, "ignored", o.Loser)
	}
}

// resolvePluginCacheDir returns the plugin cache root. DavyFlix: the
// variable may be DAVYFLIX_, VIO_ or SILO_PLUGIN_CACHE_DIR (envutil aligns
// them). A configured directory this process cannot create or write is
// skipped with a warning, so a compose file that names an unmounted
// directory the container user cannot write still starts; installed plugins
// are rehydrated from plugin_archives wherever the cache lives.
//
// The default sits in the shared temp dir, where another local account could
// create it first and plant plugin binaries, so it must be a private
// directory this user owns. /tmp/davyflix-plugins is the default; a vio- or
// silo-plugins directory an older version left keeps being used.
func resolvePluginCacheDir() (string, error) {
	if v := envutil.GetenvFirst("DAVYFLIX_PLUGIN_CACHE_DIR", "VIO_PLUGIN_CACHE_DIR", "SILO_PLUGIN_CACHE_DIR"); v != "" {
		if err := ensureWritableDir(v); err == nil {
			return v, nil
		} else {
			slog.Warn("plugin cache dir from the environment is not usable; using the default",
				"dir", v, "error", err)
		}
	}
	dir := davyflixpaths.SiblingDir(os.TempDir(), "plugins")
	if err := plugins.EnsurePrivateCacheRoot(dir); err != nil {
		return "", fmt.Errorf("%w; set DAVYFLIX_PLUGIN_CACHE_DIR to a directory only the DavyFlix user can write", err)
	}
	return dir, nil
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".davyflix-write-probe-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	return os.Remove(filepath.Clean(name))
}

// settingsSetter is the part of the settings repository the DavyFlix path
// rewrite needs.
type settingsSetter interface {
	Set(ctx context.Context, key, value string) error
}

// applyDavyFlixPathSettings stores the DavyFlix name for path settings that
// still hold an old vio or silo default (config.DavyFlixPathSettingRewrites)
// and updates settings in place. A failed write only logs: the server already
// resolves the old value to the same directory.
func applyDavyFlixPathSettings(ctx context.Context, repo settingsSetter, settings map[string]string) {
	for key, value := range config.DavyFlixPathSettingRewrites(settings) {
		if err := repo.Set(ctx, key, value); err != nil {
			slog.WarnContext(ctx, "could not store the DavyFlix path for a setting", "key", key, "error", err)
			continue
		}
		slog.InfoContext(ctx, "stored the DavyFlix path for a setting", "key", key, "old", settings[key], "new", value)
		settings[key] = value
	}
}
