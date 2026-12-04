package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/nodecontrol"
	"github.com/Silo-Server/silo-server/internal/noderecipe"
	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/opslog"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/remotestream"
	"github.com/Silo-Server/silo-server/internal/serversettings"
	"github.com/Silo-Server/silo-server/internal/streamtelemetry"
	"github.com/Silo-Server/silo-server/internal/themesongs"
)

// mountLightNodeRoutes serves the routes DavyFlix light transcode nodes call
// with their own key: configuration, reports, logs, drain changes, source
// grants and source bytes (internal/nodecontrol), and the relay route they
// read virtual (AIOStreams) streams through. They sit outside every user auth
// group and rate limit; the node signature authenticates them. Without the
// credential registry (no node pools) nothing is mounted.
func mountLightNodeRoutes(r chi.Router, deps Dependencies, settingsRepo serversettings.SettingsStore, nodeHandler *handlers.NodeHandler) {
	if deps.NodeKeyRegistry == nil || deps.NodeRepo == nil || settingsRepo == nil {
		return
	}
	opts := nodecontrol.Options{
		Nodes:      deps.NodeRepo,
		Identities: deps.NodeKeyRegistry,
		Settings:   lightNodeConfigSettings(settingsRepo),
		Redis:      deps.RedisClient,
		Telemetry:  streamtelemetry.NodeSnapshotStore(deps.StreamTelemetry),
		Events:     deps.EventBus,
		Deny:       playback.NewStreamDeny(deps.RedisClient),
		Lifetime:   deps.AppContext,
		StreamSecret: func() string {
			if cfg := deps.CurrentConfig(); cfg != nil {
				return cfg.Auth.JWTSecret
			}
			return ""
		},
	}
	if deps.DB != nil {
		opts.Logs = opslog.NewConsumer(deps.DB, deps.LogStreamHub)
		opts.Themes = themesongs.NewRepository(deps.DB)
	}
	recipes := noderecipe.NewStore(deps.RedisClient, 0)
	opts.Recipes, opts.Revocations = recipes, recipes
	if deps.SourceGrants != nil {
		opts.Grants = deps.SourceGrants
	}
	if deps.FileRepo != nil {
		opts.Files = deps.FileRepo
	}
	if nodeHandler != nil {
		opts.Registrar = nodeHandler
	}
	control := nodecontrol.NewServer(opts)
	requireNode := nodecontrol.RequireNode(deps.NodeKeyRegistry)
	r.Route("/api/internal/nodes/self", func(r chi.Router) {
		r.Use(requireNode)
		r.Group(func(r chi.Router) {
			r.Use(control.LimitNodePlayback)
			r.Post("/resolve", control.HandleResolve)
			r.Post("/sources/open", control.HandleSourceOpen)
		})
		r.With(control.LimitNodeRegistration).Put("/registration", control.HandleRegistration)
		r.Group(func(r chi.Router) {
			r.Use(control.LimitNode)
			r.Get("/config", control.HandleConfig)
			r.Post("/report", control.HandleReport)
			r.Post("/logs", control.HandleLogs)
			r.Post("/health-changed", control.HandleHealthChanged)
			r.Post("/revoke-recipes", control.HandleRevokeRecipes)
		})
	})
	// Source bytes for nodes with source access "core": each request streams
	// for as long as FFmpeg reads, so the signature, the grant and the grant's
	// whole life bound them instead of the per-node request budgets.
	r.With(requireNode).Get("/api/internal/nodes/sources", control.HandleSource)
	r.With(requireNode).Head("/api/internal/nodes/sources", control.HandleSource)

	// Virtual streams: FFmpeg on the node cannot sign a request, so the URL
	// carries the node's signature (nodesource.RelayURL), checked here with
	// the node's key before the API server's own relay serves the bytes.
	registry := deps.NodeKeyRegistry
	relay := func(w http.ResponseWriter, req *http.Request) {
		sourcePath := strings.TrimPrefix(req.URL.EscapedPath(), nodesource.PathVirtualRelay)
		nodeID, ok := nodesource.VerifyRelayRequest(sourcePath, req.URL.Query(), registry.NodeKey, time.Now())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slog.DebugContext(req.Context(), "light transcode node reads a virtual stream", "component", "api", "node_id", nodeID)
		remotestream.ServeToNode(w, req, sourcePath)
	}
	r.Get("/api/internal/nodes/relay/source/*", relay)
	r.Head("/api/internal/nodes/relay/source/*", relay)
}

func lightNodeConfigSettings(settings serversettings.SettingsStore) func(context.Context) (map[string]string, error) {
	return func(ctx context.Context) (map[string]string, error) {
		all, err := settings.GetAll(ctx)
		if err != nil {
			return nil, err
		}
		delete(all, config.StorageTransitionTargetKey)
		return all, nil
	}
}
