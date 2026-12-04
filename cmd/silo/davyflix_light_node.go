package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/logfilter"
	"github.com/Silo-Server/silo-server/internal/logstream"
	"github.com/Silo-Server/silo-server/internal/netadmin"
	"github.com/Silo-Server/silo-server/internal/nodeconfig"
	"github.com/Silo-Server/silo-server/internal/nodecontrol"
	"github.com/Silo-Server/silo-server/internal/nodedeclare"
	"github.com/Silo-Server/silo-server/internal/nodepool"
	"github.com/Silo-Server/silo-server/internal/nodesessions"
	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/opslog"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/streamtelemetry"
	"github.com/Silo-Server/silo-server/internal/tcpcongestion"
	"github.com/Silo-Server/silo-server/internal/telemetry"
	"github.com/Silo-Server/silo-server/internal/transcodenode"
	"github.com/Silo-Server/silo-server/internal/tuning"
)

// DavyFlix light transcode node: MODE=transcode with SILO_CORE_URL and
// SILO_NODE_KEY. It reads no settings and holds no database, Redis, cipher or
// shared secret: its configuration, its sources and the record of its
// sessions all go through the main server's node control routes
// (internal/nodecontrol). A transcode node started with DATABASE_URL and
// without SILO_NODE_KEY still runs the database-backed node in main.go.
// See docs/architecture/transcode-nodes.md, "DavyFlix light nodes".

// lightNodeIgnoredEnv are variables a light node does not use. Shared env
// files still set them, so they are warned about rather than refused.
var lightNodeIgnoredEnv = []string{"DATABASE_URL", "REDIS_URL", "SECRET_KEY", "NODE_URL", "NODE_NAME"}

// lightNodeLogInterval flushes a partial batch of the node's log entries to
// the main server.
const lightNodeLogInterval = 2 * time.Second

// lightNodeHealthNotifyTimeout bounds telling the main server about a drain
// change.
const lightNodeHealthNotifyTimeout = 5 * time.Second

// lightTranscodeNodeMode reports whether this process runs as a light
// transcode node: MODE=transcode and SILO_NODE_KEY set, in the environment or
// the .env file, which it loads as the bootstrap would.
func lightTranscodeNodeMode(args []string) bool {
	envFile := ".env"
	for i, arg := range args {
		switch {
		case arg == "-env" || arg == "--env":
			if i+1 < len(args) {
				envFile = args[i+1]
			}
		case strings.HasPrefix(arg, "-env=") || strings.HasPrefix(arg, "--env="):
			envFile = arg[strings.Index(arg, "=")+1:]
		}
	}
	if envFile != "" {
		_ = godotenv.Load(envFile)
	}
	return strings.TrimSpace(os.Getenv("MODE")) == transcodenode.Mode &&
		(strings.TrimSpace(os.Getenv(transcodenode.EnvNodeKey)) != "" || strings.TrimSpace(os.Getenv(transcodenode.EnvNodeKey+"_FILE")) != "")
}

// lightNodeEnv is what a light node reads from its environment.
type lightNodeEnv struct {
	coreURL         string
	nodeKey         string
	listen          string
	ignored         []string
	insecureCoreURL bool
	declaration     nodepool.UpdateNodeInput
}

func loadLightNodeEnv(getenv func(string) string) (lightNodeEnv, error) {
	env := lightNodeEnv{coreURL: strings.TrimSpace(getenv(transcodenode.EnvCoreURL))}
	if env.coreURL == "" {
		return lightNodeEnv{}, fmt.Errorf("%s is required: the URL this node reaches the main DavyFlix server at", transcodenode.EnvCoreURL)
	}
	parsed, ok := transcodenode.ParseCoreURL(env.coreURL)
	if !ok {
		return lightNodeEnv{}, fmt.Errorf("%s must be an absolute http or https URL", transcodenode.EnvCoreURL)
	}
	env.coreURL = strings.TrimRight(parsed.String(), "/")
	env.insecureCoreURL = parsed.Scheme == "http" && !lightLoopbackHost(parsed.Hostname())
	key := strings.TrimSpace(getenv(transcodenode.EnvNodeKey))
	if key == "" {
		if path := strings.TrimSpace(getenv(transcodenode.EnvNodeKey + "_FILE")); path != "" {
			raw, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the key file
			if err != nil {
				return lightNodeEnv{}, fmt.Errorf("read %s_FILE: %w", transcodenode.EnvNodeKey, err)
			}
			key = strings.TrimSpace(string(raw))
		}
	}
	if _, err := nodepool.ParseNodeKey(key); err != nil {
		return lightNodeEnv{}, fmt.Errorf("%s is not a node key: create one in Admin → Nodes → Generate key", transcodenode.EnvNodeKey)
	}
	env.nodeKey = key
	port := strings.TrimSpace(getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	env.listen = ":" + port
	declaration, err := nodedeclare.FromEnv(nodepool.NodeTypeTranscode, getenv)
	if err != nil {
		return lightNodeEnv{}, err
	}
	env.declaration = declaration
	for _, name := range lightNodeIgnoredEnv {
		if getenv(name) != "" {
			env.ignored = append(env.ignored, name)
		}
	}
	return env, nil
}

func lightLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// lightNodeTracker is the light node's session record: kept in memory and
// carried to the main server by every report.
type lightNodeTracker struct {
	*nodesessions.LocalTracker
	remote *nodeconfig.Remote
}

func (t lightNodeTracker) NodeURL() string  { return t.remote.NodeURL() }
func (t lightNodeTracker) NodeName() string { return t.remote.NodeName() }

// startLightNodeServer builds the light node's HTTP server and starts its
// background samplers.
func startLightNodeServer(appCtx context.Context, env lightNodeEnv, client *nodecontrol.Client, remote *nodeconfig.Remote,
	opener *nodesource.Opener, local *nodesessions.LocalTracker, streamTelemetry *streamtelemetry.Registry,
) *transcodenode.Server {
	srv := transcodenode.NewLightServer(remote, lightNodeTracker{LocalTracker: local, remote: remote})
	srv.SetLightNode(opener, env.coreURL, env.nodeKey, remote.NodeRowID)
	if env.declaration.MaxJobs != nil {
		srv.SetJobCap(*env.declaration.MaxJobs)
	}
	srv.SetFFmpegLogSink(playback.NewSlogFFmpegLogSink(slog.Default(), remote.NodeName()))
	srv.SetStreamTelemetry(streamTelemetry)
	srv.StartCapabilitySnapshots(appCtx, srv.StartHardwareEncoderWarmup(appCtx))
	srv.StartMetricsSampler(appCtx)
	srv.StartOrphanSweeper(appCtx)
	srv.SetDrainAnnouncer(lightNodeHealthNotifier(appCtx, client))
	return srv
}

// runLightTranscodeNode runs this process as a light transcode node. It
// returns when the node has shut down; a broken environment exits.
func runLightTranscodeNode() {
	env, err := loadLightNodeEnv(os.Getenv)
	if err != nil {
		slog.Error("transcode node cannot start", "error", err)
		os.Exit(1)
	}
	if len(env.ignored) > 0 {
		slog.Warn("light transcode nodes ignore these variables; the main server supplies their configuration", "variables", env.ignored)
	}
	if env.insecureCoreURL {
		slog.Warn("this node reaches the main server over plain HTTP: it takes its FFmpeg path, directories and sources from the answers, "+
			"so the network between them must be trusted (LAN, VPN, Tailscale), or the URL must use HTTPS", "core_url", env.coreURL)
	}
	client, err := nodecontrol.NewClient(env.coreURL, env.nodeKey)
	if err != nil {
		slog.Error("transcode node cannot start", "error", err)
		os.Exit(1)
	}
	stopDebugListener, err := startBootstrapDebugListener(true)
	if err != nil {
		slog.Error("local profiling configuration", "error", err)
		os.Exit(1)
	}
	defer stopDebugListener()

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()

	remote := nodeconfig.NewRemote(client, env.listen)
	remote.SetDeclared(nodecontrol.RegistrationFrom(env.declaration))
	remote.OnLoad(normalizeLoadedConfig)
	client.SetOnUnauthorized(remote.ReportUnauthorized)
	loadCtx, stopLoadSignals := signal.NotifyContext(appCtx, syscall.SIGTERM, syscall.SIGINT)
	if !declareLightNode(loadCtx, appCtx, client, remote, env.declaration) {
		stopLoadSignals()
		slog.Info("transcode node stopped before it declared its configuration", "reason", context.Cause(loadCtx))
		return
	}
	slog.Info("reading this node's configuration from the main server", "core_url", env.coreURL, "node_id", client.NodeID())
	err = remote.Load(loadCtx)
	stopLoadSignals()
	if err != nil {
		slog.Info("transcode node stopped before it read its configuration", "reason", context.Cause(loadCtx))
		return
	}
	cfg := remote.Config()
	nodeName := remote.NodeName()

	stopLogging := configureLightNodeLogging(appCtx, cfg, remote, client, nodeName)
	defer stopLogging()
	slog.Info("davyflix transcode node starting", "mode", transcodenode.Mode, "listen", cfg.Server.Listen, "log_level", cfg.Server.LogLevel,
		"node_id", client.NodeID(), "node_name", nodeName)

	// Every local file opens through the main server with the grant its job
	// carries: on this node's own mount, or with source access "core" over
	// HTTP from the main server through a loopback relay. The mode is read at
	// each open, so a change in Admin → Nodes applies to new jobs.
	opener := nodesource.NewOpener(client.OpenSource, nil)
	opener.EnableCoreAccess(nodesource.CoreAccess{Fetch: client.ReadSource, Mode: remote.SourceAccess})
	defer func() { _ = opener.Close() }()

	local := nodesessions.NewLocalTracker()
	streamTelemetry := newLightNodeStreamTelemetry(nodeName)
	srv := startLightNodeServer(appCtx, env, client, remote, opener, local, streamTelemetry)

	go remote.Run(appCtx)
	var telemetrySweep func() streamtelemetry.Snapshot
	if streamTelemetry.Enabled() {
		telemetrySweep = streamTelemetry.Sweep
	}
	reporter := nodecontrol.NewReporter(client, local.Snapshot, telemetrySweep)
	reporting := make(chan struct{})
	go func() {
		defer close(reporting)
		reporter.Run(appCtx)
	}()

	shutdown := func(ctx context.Context) error {
		err := srv.Shutdown(ctx)
		select {
		case <-reporting:
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		}
		local.Cleanup(ctx)
		if flushErr := reporter.Flush(ctx); flushErr != nil {
			slog.WarnContext(ctx, "final report to the main server failed; this node's sessions expire from the admin views within a minute",
				"component", "transcodenode", "error", flushErr)
		}
		return err
	}
	tuningCfg, adjustments := tuning.Parse(os.Getenv)
	tuning.LogAdjustments(appCtx, adjustments)
	netadmin.LogState(appCtx)
	opts := tcpcongestion.Options{
		Congestion: tuningCfg.TCPCongestion == tuning.TCPCongestionBBR,
		SendBuffer: tuningCfg.TCPSendBuffer,
	}
	startStandaloneServer(transcodenode.Mode, cfg.Server.Listen, srv.Handler(), appCancel, shutdown,
		standaloneServerHooks{drain: newTranscodeNodeDrain(srv)}, opts)
}

// declareLightNode sends the node's declaration (SILO_NODE_URL, SILO_NODE_NAME
// and the other nodedeclare variables) to the main server and keeps it in
// line. It reports false when ctx ended first.
func declareLightNode(ctx, appCtx context.Context, client *nodecontrol.Client, remote *nodeconfig.Remote, declaration nodepool.UpdateNodeInput) bool {
	if len(declaration.SetFields()) == 0 {
		nodeconfig.Release(ctx, appCtx, client)
		return ctx.Err() == nil
	}
	registration := nodecontrol.RegistrationFrom(declaration)
	result, err := nodeconfig.Declare(ctx, client, registration)
	switch {
	case err == nil:
		slog.InfoContext(ctx, "the main server applied this node's declaration", "node_id", client.NodeID(), "env_managed", result.EnvManaged)
		go nodeconfig.MaintainDeclaration(appCtx, client, registration, false, nil)
		return true
	case errors.Is(err, nodeconfig.ErrRegistrationUnsupported):
		slog.WarnContext(ctx, "the main server does not accept node declarations; starting without them and offering them again every poll",
			"route", "PUT "+nodecontrol.PathRegistration)
		go nodeconfig.MaintainDeclaration(appCtx, client, registration, true, func(*nodecontrol.RegistrationResult) {
			remote.RequestReload()
		})
		return true
	}
	if refused, ok := errors.AsType[*nodecontrol.RegistrationError](err); ok {
		variable := nodedeclare.VariableFor(nodepool.NodeTypeTranscode, refused.Field)
		if variable == "" {
			variable = refused.Field
		}
		slog.ErrorContext(ctx, "transcode node cannot start: the main server refused its declaration", "variable", variable, "reason", refused.Reason, "detail", refused.Detail)
		os.Exit(1)
	}
	return false
}

// configureLightNodeLogging installs the node's slog default: stderr, and the
// operational log shipped to the main server instead of written to Postgres.
func configureLightNodeLogging(ctx context.Context, cfg *config.Config, remote *nodeconfig.Remote, client *nodecontrol.Client, nodeName string) (stop func()) {
	logLevelVar := new(slog.LevelVar)
	logLevelVar.Set(parseLogLevel(cfg.Server.LogLevel))

	telemetryCfg := telemetry.LoadConfig(nodeName)
	telemetryProviders, telemetryShutdown, err := telemetry.Setup(ctx, telemetryCfg)
	if err != nil {
		slog.ErrorContext(ctx, "telemetry setup failed; continuing with telemetry disabled", "component", "app", "error", err)
		telemetryCfg.Enabled = false
	}
	var otelLogHandler slog.Handler
	if telemetryCfg.Enabled {
		otelLogHandler = telemetry.NewOTelHandler(telemetryProviders.LoggerProvider)
	}
	quietFilter := logfilter.New(buildBaseHandler(cfg.Server.LogFormat, logLevelVar, otelLogHandler), cfg.Server.LogQuiet)
	remote.OnChange(func(_, updated *config.Config) {
		logLevelVar.Set(parseLogLevel(updated.Server.LogLevel))
		quietFilter.SetQuiet(updated.Server.LogQuiet)
	})

	buffer := logstream.NewBuffer[opslog.Entry](logstream.StreamApp, logBufferSize)
	stopShipping := startLogDrain(func(ctx context.Context) {
		opslog.Ship(ctx, buffer.Chan(), nodecontrol.MaxLogBatchEntries, lightNodeLogInterval, client.ShipLogs)
	})
	// Outermost, so stderr and the shipped log see relay URLs, which are
	// capabilities on this host, replaced by the name of their source.
	slog.SetDefault(slog.New(nodesource.RedactingHandler(opslog.NewHandler(quietFilter, buffer, parseLogLevel(remote.CaptureLevel()), nodeName))))
	return func() {
		stopShipping()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := telemetryShutdown(shutdownCtx); err != nil {
			slog.WarnContext(shutdownCtx, "telemetry shutdown error", "component", "app", "error", err)
		}
	}
}

// newLightNodeStreamTelemetry observes the node's media routes in process;
// each report carries a snapshot to the main server.
func newLightNodeStreamTelemetry(nodeName string) *streamtelemetry.Registry {
	cfg := streamtelemetry.ConfigFromEnv(nodeName)
	cfg.Distributed, cfg.DistributedExplicit = false, true
	return streamtelemetry.NewRegistry(cfg, streamtelemetry.NewLocalStore(), slog.Default())
}

// lightNodeHealthNotifier tells the main server every time this node starts
// or stops draining, so placement reacts before its next health sweep.
func lightNodeHealthNotifier(ctx context.Context, client *nodecontrol.Client) func() {
	return func() {
		go func() {
			callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lightNodeHealthNotifyTimeout)
			defer cancel()
			if err := client.NotifyHealthChanged(callCtx); err != nil {
				slog.WarnContext(callCtx, "tell the main server about a drain change; it sees it at its next health sweep",
					"component", "transcodenode", "error", err)
			}
		}()
	}
}
