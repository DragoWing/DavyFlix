package api

import "context"

// DavyFlixPreparesTitles reports whether the server may search streams before
// playback: on unless Admin turned it, or the virtual library, off.
func DavyFlixPreparesTitles(settings interface {
	Get(ctx context.Context, key string) (string, error)
}) func(context.Context) bool {
	const off = "false"
	return func(ctx context.Context) bool {
		enabled, err := settings.Get(ctx, "virtual_library.discover_before_playback")
		if err != nil || enabled == off {
			return false
		}
		streaming, err := settings.Get(ctx, "virtual_library.enabled")
		return err == nil && streaming != off
	}
}
