package virtuallibrary

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/virtuallibrary/resolver"
)

// catalogCheckTimeout bounds one reachability check of the catalog addon.
const catalogCheckTimeout = 10 * time.Second

// CatalogChecker reports whether the catalog addon behind the virtual
// libraries can be reached. The scanner and the admin mount check use it for
// virtual:// roots instead of probing the filesystem: a virtual library is
// healthy exactly when its addon answers. DavyFlix fork.
type CatalogChecker struct {
	Settings SettingsReader
}

// Check returns nil when the virtual library is enabled, has a manifest URL
// and the addon answers its manifest; otherwise an error that names what is
// wrong.
func (c CatalogChecker) Check(ctx context.Context) error {
	if c.Settings == nil {
		return nil
	}
	settings, err := c.Settings.GetAll(ctx)
	if err != nil {
		return fmt.Errorf("reading virtual library settings: %w", err)
	}
	cfg := ConfigFromSettings(settings)
	if !cfg.Enabled {
		return errors.New("the virtual library is disabled")
	}
	manifestURL := strings.TrimSpace(cfg.ManifestURL)
	if manifestURL == "" {
		return errors.New("no catalog addon manifest URL is configured")
	}
	checkCtx, cancel := context.WithTimeout(ctx, catalogCheckTimeout)
	defer cancel()
	r := resolver.New(resolver.Config{
		ManifestURL:   manifestURL,
		AllowInsecure: cfg.AllowInsecureHTTP,
		TMDBAPIKey:    cfg.TMDBAPIKey,
	})
	if err := r.ValidateConnection(checkCtx); err != nil {
		return fmt.Errorf("catalog addon unreachable: %w", err)
	}
	return nil
}
