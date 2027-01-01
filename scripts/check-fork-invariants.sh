#!/usr/bin/env bash
# shellcheck disable=SC2015 # "cmd && ok || fail" is the intended one-shot check here
# Fork invariants: fail loudly when an upstream merge (or local edit) breaks a
# deliberate Vio divergence. See docs/architecture/fork-divergence.md.
# Commands assume the repository root is the cwd.
set -uo pipefail

fail=0
pass() { echo "ok   - $1"; }
reject() { echo "FAIL - $1"; fail=1; }

# 1. Web client identifies itself in the Vio header pair (as "DavyFlix Web").
grep -q '"X-Vio-Client": "DavyFlix Web"' web/src/api/v2/request.ts \
  && pass "Vio client headers" \
  || reject "Vio client headers missing from web/src/api/v2/request.ts"
grep -q '"vio web"' internal/apiv2/observe.go \
  && pass "Vio telemetry labels" \
  || reject "Vio telemetry labels missing from internal/apiv2/observe.go"

# 2. No virtual→plugin dispatch outside the plugins package itself (tests
# excluded). Virtual resolution is core-only.
dispatch=$(grep -rn --include='*.go' \
  -e 'ResolveVirtualPlaybackForInstallation' \
  -e 'ListVirtualPlaybackStreamsForInstallation' \
  -e 'RefreshVirtualPlaybackForInstallation' \
  -e 'ResolveVirtualPlaybackDetailedForInstallation' \
  -e 'ConfiguredVirtualVariants' \
  internal/ cmd/ \
  | grep -v '_test.go' \
  | grep -v 'internal/plugins/virtual_playback' \
  | grep -v -E ':[0-9]+:\s*//' \
  || true)
if [ -z "$dispatch" ]; then
  pass "core-only virtual dispatch"
else
  reject "virtual→plugin dispatch callers remain: $dispatch"
fi
if grep -Eq 'PluginHTTPProxy[[:alnum:]_.]*ResolveVirtualMedia' internal/api/router.go internal/api/virtual_media_resolver.go 2>/dev/null; then
  reject "playback still falls back to a plugin virtual resolver"
else
  pass "no plugin virtual resolver fallback"
fi

# 3. Core virtual router installation (0) validates; dormant saves are 422s.
grep -q 'id < 0' internal/apiv2/admin_requests.go \
  && pass "installation 0 validates" \
  || reject "installation 0 rejected in internal/apiv2/admin_requests.go"
# Assert each declaration itself, not any text in the file. A comment carrying
# the expected pattern must not satisfy the check, and the save and options
# bodies must be rejected independently.
grep -E '^[[:space:]]*InstallationID[[:space:]]+ID[[:space:]]+`json:"installation_id"' internal/apiv2/admin_requests.go \
  | grep -Fq 'pattern:"^(0|[1-9][0-9]*)$"' \
  && pass "installation 0 passes the v2 save schema" \
  || reject "installation 0 rejected by the v2 save schema"
grep -E '^[[:space:]]*InstallationID[[:space:]]+\*ID[[:space:]]+`json:"installation_id,omitempty"' internal/apiv2/admin_requests.go \
  | grep -Fq 'pattern:"^(0|[1-9][0-9]*)$"' \
  && pass "installation 0 passes the v2 options schema" \
  || reject "installation 0 rejected by the v2 options schema"
grep -q 'ErrProviderUnavailable' internal/apiv2/admin_collections.go \
  && pass "sync provider-unavailable mapping" \
  || reject "503 mapping missing from internal/apiv2/admin_collections.go"

# 4. Onboarding additions are wired.
grep -q 'RequestsStep' web/src/pages/SetupWizard.tsx \
  && grep -q '"requests"' web/src/pages/setup-wizard/setupStorage.ts \
  && pass "wizard requests step" \
  || reject "wizard requests step unwired"
grep -q 'MetadataProvidersSection' web/src/pages/setup-wizard/steps/LibraryStep.tsx \
  && pass "wizard metadata auto-install" \
  || reject "metadata auto-install missing from LibraryStep"

# 5. Indexer secrets use SecretField with a clear path.
grep -q 'SecretField' web/src/pages/admin-settings/StreamingSettings.tsx \
  && grep -q 'virtual_library.indexer_api_key' web/src/pages/admin-settings/StreamingSettings.tsx \
  && pass "indexer SecretField rows" \
  || reject "indexer SecretField rows missing from StreamingSettings"

# 6. New collections default virtual playback on at the creation API boundary
# (resolveVirtualPlayback: nil means on). The old adminCollectionsShared add
# forms were replaced by upstream's CollectionEditor revamp, which has no
# toggle yet — the server default is what guarantees the behavior.
grep -q 'func resolveVirtualPlayback(v \*bool) bool' internal/api/handlers/library_collections.go \
  && grep -q 'if v == nil {' internal/api/handlers/library_collections.go \
  && pass "virtual_playback creation default" \
  || reject "virtual_playback creation default flipped off"

# 7. Image build pipeline: BuildKit frontend pruning, unshadowed Go module layer caching, Go compiler cache persistence, single-runner manual frontend builds, and pinned base image versions (a floating tag bump silently invalidates the layer cache and the Go build cache).
grep -Eq 'FROM node:22(\.[0-9]+){2}-slim AS node-base' Dockerfile \
  && grep -Eq 'COPY --from=(node-base|jellyfin_web_node) /usr/local/bin/node' Dockerfile \
  && pass "Dockerfile decoupled node-base stage" \
  || reject "Dockerfile missing decoupled node-base stage for BuildKit frontend pruning"

# The build stage must use exactly the toolchain go.mod requires: a floating
# tag (golang:1.27) bumps silently and invalidates the layer and Go build
# caches, and a lagging one cannot build the module at all because the Go
# image, like setup-go, runs with GOTOOLCHAIN=local.
go_directive="$(awk '$1 == "go" { print $2; exit }' go.mod)"
grep -Eq "^FROM golang:${go_directive//./\\.} AS build$" Dockerfile \
  && pass "build stage Go toolchain pinned to the go.mod version" \
  || reject "build stage golang tag is not the patch release go.mod requires (${go_directive:-unreadable go.mod})"
grep -Eq '^FROM debian:trixie-[0-9]{8}-slim$' Dockerfile \
  && pass "runtime stage Debian image pinned" \
  || reject "runtime stage debian tag not pinned to a dated trixie snapshot"

if grep -E -q -- '--mount=type=cache.*target=/go/pkg/mod' Dockerfile; then
  reject "Dockerfile contains --mount=type=cache targeting /go/pkg/mod (shadows Go module layer cache)"
else
  pass "Dockerfile unshadowed Go module cache"
fi

grep -q 'reproducible-containers/buildkit-cache-dance' .github/workflows/docker.yml \
  && grep -q '/root/\.cache/go-build' .github/workflows/docker.yml \
  && pass "docker workflow persists Go compiler cache via buildkit-cache-dance" \
  || reject "docker workflow missing buildkit-cache-dance Go compiler cache persistence"

if awk '/^on:/{flag=1; next} /^[a-z]/{flag=0} flag {print}' .github/workflows/docker.yml | grep -q 'push:'; then
  reject "docker workflow contains stale on: push trigger"
else
  pass "docker workflow push trigger pruned"
fi

grep -q 'frontend-dist-' .github/workflows/docker.yml \
  && grep -Eq 'actions/download-artifact@([0-9a-f]{40}|v[0-9]+)' .github/workflows/docker.yml \
  && pass "docker workflow deduplicated manual frontend builds" \
  || reject "docker workflow missing deduplicated manual frontend build artifact handoff"

grep -q 'type=raw,value=dev' .github/workflows/docker.yml \
  && pass "docker workflow publishes :dev for default branch" \
  || reject "docker workflow missing :dev tag for default branch"

grep -q 'ghcr.io/dragowing/davyflix:latest' docker-compose.yml \
  && pass "docker-compose defaults to the DavyFlix image" \
  || reject "docker-compose default image overwritten from ghcr.io/dragowing/davyflix:latest"

grep -q 'ghcr.io/dragowing/davyflix:latest' .env.example \
  && pass ".env.example defaults to the DavyFlix image" \
  || reject ".env.example default image overwritten from ghcr.io/dragowing/davyflix:latest"

if grep -q '^\.github/workflows/docker\.yml merge=ours$' .gitattributes 2>/dev/null; then
  pass "docker.yml merge=ours preserved in .gitattributes"
else
  reject "docker.yml merge=ours entry missing from .gitattributes"
fi

# 8. Audio selection: MULTi trackHasLanguage and MatchRank preserved.
if grep -q 'trackHasLanguage' internal/playback/audio_select.go \
  && grep -q 'MatchRank' internal/lang/lang.go; then
  pass "audio selection MULTi trackHasLanguage and MatchRank preserved"
else
  reject "audio selection MULTi trackHasLanguage or MatchRank missing from internal/playback/audio_select.go or internal/lang/lang.go"
fi
# 9. Contribution docs keep the pre-upstream-#2016 evidence policy.
if grep -q '^### Show visible changes' CONTRIBUTING.md; then
  reject "upstream 'Show visible changes' gate reintroduced in CONTRIBUTING.md (see docs/architecture/fork-divergence.md, upstream PR #2016)"
else
  pass "no Show-visible-changes gate in CONTRIBUTING.md"
fi
if grep -q 'attach them only when explicitly requested' CONTRIBUTING.md \
  && grep -q 'Do not capture screenshots or record videos just to prepare a PR' AGENTS.md \
  && ! grep -q '## Evidence' .github/PULL_REQUEST_TEMPLATE.md \
  && ! grep -q 'Changes that alter what users see need' docs/ai-contributions.md \
  && [ ! -e .macroscope/check-run-agents/visible-change-evidence.md ]; then
  pass "pre-#2016 evidence policy (attach on request) intact"
else
  reject "pre-#2016 evidence policy altered (CONTRIBUTING.md / AGENTS.md / .github/PULL_REQUEST_TEMPLATE.md / docs/ai-contributions.md / .macroscope agent)"
fi

# 10. NewRouter must hand every virtual-library dependency to the compat
# playback handler it builds. Upstream's router copy has none of these
# assignments, so resolving a merge in its favor leaves RemoteStreamRelay nil
# and every Jellyfin /Videos/{id}/stream answers 502 after a successful
# PlaybackInfo. Assert each assignment, not surrounding prose.
missing_virtual_wiring=""
for field in \
  VirtualMediaResolver \
  VirtualMediaRefreshResolver \
  VirtualMediaDetailedResolver \
  VirtualPlaybackStreamLister \
  VirtualSourceProber \
  VirtualSourceProberWithHeaders \
  VirtualFileSaver \
  VirtualFileMetadataSaver \
  VirtualCandidateFileLookup \
  RemoteStreamRelay \
  AllowInsecureVirtual \
  AllowPrivateStreams; do
  grep -q "playbackHandler\.${field} = deps\.${field}" internal/jellycompat/router.go \
    || missing_virtual_wiring="${missing_virtual_wiring} ${field}"
done
if [ -z "$missing_virtual_wiring" ]; then
  pass "compat playback handler receives the virtual-library dependencies"
else
  reject "virtual-library dependencies not wired into internal/jellycompat/router.go:${missing_virtual_wiring}"
fi

# 11. Virtual library roots (virtual://movies, virtual:/series after
# filepath.Clean) are never probed or walked as directories. Upstream's
# rootcheck has no such case, so a merge in its favor turns every virtual
# library into a nightly "Root unreachable" warning.
if grep -q 'if IsVirtualRootPath(path)' internal/rootcheck/rootcheck.go \
  && grep -q 'splitVirtualRoots(walkRoots)' internal/scanner/scanner.go \
  && grep -q 'applyVirtualCatalogCheck(probeCtx, folder.Paths, probes)' internal/api/handlers/libraries.go \
  && grep -q 'SetVirtualCatalogCheck(' cmd/silo/main.go; then
  pass "virtual library roots skip the filesystem probe"
else
  reject "virtual root handling missing from rootcheck, scanner.scanPaths, the mount check or main.go"
fi

# 12. Admin playback history keeps one row per play: historyBatch folds a
# session into the play it continues and skips lone attempts under 30 s
# (internal/api/handlers/playback_history_merge.go). Upstream's historyBatch
# writes one row per session, so a merge in its favor brings back a dashboard
# full of duplicate plays and partial rows.
if grep -q 'queueHistoryMerge(batch, entry)' internal/api/handlers/playback_admin_store.go \
  && grep -q 'isShortPlaybackAttempt(entry)' internal/api/handlers/playback_admin_store.go \
  && grep -q 'historyPlayKeySQL' internal/api/handlers/playback_lifecycle.go \
  && grep -q 'adminTopActivityPlaysCTE' internal/api/handlers/admin_stats_top.go \
  && grep -q 'historyPlayOutcome(session' internal/api/handlers/playback.go \
  && grep -q 'mergeLivePlays(' web/src/pages/AdminPlaybackHistory.tsx; then
  pass "admin playback history merges sessions into plays"
else
  reject "play merging missing from historyBatch, RecordEnd or the top-activity plays count"
fi

# 13. Next Up and Recently Added TV episode targets COALESCE the nullable
# episode columns (internal/sections/fetcher.go, fetchEpisodeTargetsByContentIDs).
# Upstream scans them raw, so one new episode without an overview or runtime
# fails the whole row on web and Android. A merge has dropped this once.
if grep -q "COALESCE(e.title, '')," internal/sections/fetcher.go \
  && grep -q "COALESCE(e.overview, '')," internal/sections/fetcher.go \
  && grep -q "COALESCE(e.runtime, 0)," internal/sections/fetcher.go; then
  pass "episode targets tolerate NULL episode metadata (Recently Added TV, Next Up)"
else
  reject "COALESCE around episode title/overview/runtime missing in fetchEpisodeTargetsByContentIDs"
fi

# 14. Continue Watching and Next Up episode cards keep the episode's own 16:9
# still as backdrop_url (withResumeEpisodeBackdrop); web and Android both draw
# that field. Upstream prefers the season or series backdrop.
if grep -q 'withResumeEpisodeBackdrop(&card, item)' internal/apiv2/library_views.go \
  && grep -q '^func withResumeEpisodeBackdrop(' internal/apiv2/catalog_types.go; then
  pass "resume rows keep the episode still as backdrop_url"
else
  reject "withResumeEpisodeBackdrop no longer applied to Continue Watching / Next Up cards"
fi

# 15. Watch Party room sockets speak "silo.room.v2". The web player and the
# DavyFlix Android apps require that name; upstream (kipsilabs/vio) renamed it
# to "vio.room.v2", which made both report "server does not support Watch Party".
if grep -q '^const RoomSocketProtocol = "silo.room.v2"$' internal/watchtogether/room_socket_proof.go; then
  pass "Watch Party room socket protocol is silo.room.v2"
else
  reject "RoomSocketProtocol in internal/watchtogether/room_socket_proof.go is not \"silo.room.v2\""
fi

# 16. Every watched item reaches the watch providers (Simkl and other
# trackers). Watched items without a play get one before each export, a
# completion exports right away, plays without stored provider IDs take the
# catalog's, and failed exports are retried daily instead of dropped.
if grep -q 's.catchUpWatchedHistory(ctx, conn)' internal/watchsync/service.go \
  && grep -q 'local := s.localPlaysResolvingIdentity(ctx, historyRows)' internal/watchsync/service.go \
  && grep -q 'plays = davyflixPlaysForConnection(conn, provider, exporter, event, plays)' internal/watchsync/service.go \
  && grep -q 's.notifyAlreadyCompleted(ctx, userID, profileID, requested, targets)' internal/watchstate/service.go \
  && grep -q 'WithWatchedHistoryBackfill(' cmd/silo/main.go \
  && grep -q 'watchstate.CompletionObservers{deps.WatchCompletionObserver, watchProviderService}' cmd/silo/main.go \
  && [ "$(grep -c "last_attempt_at < now() - interval '24 hours'" internal/watchsync/repository.go)" -ge 2 ]; then
  pass "watched items reach watch providers (catch-up, live export, daily retry)"
else
  reject "watch-provider export catch-up wiring missing (internal/watchsync/davyflix_watched_catchup.go)"
fi

# 17. Online markers (TheIntroDB "Skip intro") work for virtual AIOStreams
# episodes: the population identity ignores a virtual file's probe-driven
# duration/size (else the lookup is discarded mid-playback), and missing
# series IDs are filled from TMDB (internal/markers/davyflix_virtual_ids.go).
if grep -q 'virtualMarkerFileIdentity(file), ids, revisions' internal/markers/population.go \
  && grep -q 'markers.NewVirtualIDResolver(' cmd/silo/main.go; then
  pass "virtual episodes keep online marker lookups (identity + TMDB ID fill)"
else
  reject "virtual marker wiring missing (internal/markers/davyflix_virtual_ids.go)"
fi

# 18. New-episode notifications for virtual series: availability in a library
# with a virtual root follows the playable file (unaired episodes are linked
# early), and the virtual library is checked hourly and after every monitor
# pass, not only by the nightly scan
# (internal/notifications/davyflix_virtual_availability.go).
if grep -q 'return r.recordVirtualAvailabilityForLibrary(ctx, libraryID, emitEvents)' internal/notifications/release_repo.go \
  && grep -q 'notifications.NewVirtualAvailabilityLoop(notificationSystem.Detector)' cmd/silo/main.go \
  && grep -q 'virtualAvailability.Nudge()' cmd/silo/main.go; then
  pass "virtual series new-episode notifications (playable-file availability, hourly loop)"
else
  reject "virtual new-episode notification wiring missing (internal/notifications/davyflix_virtual_availability.go)"
fi

# 19. Light transcode nodes (as Silo): a node starts without database, Redis
# or SECRET_KEY, the API signs with each node's key and mints source grants,
# and virtual streams reach it through the signed relay route
# (docs/architecture/transcode-nodes.md, "DavyFlix: light nodes").
if grep -q 'transcodeNodeMode(\*envFile)' cmd/silo/main.go \
  && grep -q 'SetKeyCheck(' cmd/silo/main.go \
  && grep -q 'nodesource.SetDispatchAuthority(' cmd/silo/main.go \
  && grep -q 'remotestream.ExposeToNodes(' cmd/silo/main.go \
  && grep -q 'srv.SetCoreURL(env.coreURL)' cmd/silo/transcode_node.go \
  && grep -q 'mountLightNodeRoutes(r, deps' internal/api/router.go \
  && grep -q 'nodesource.GrantForNodeURL(' internal/api/handlers/playback_transport.go \
  && ! test -e internal/transcodenode/path_authorizer.go; then
  pass "light transcode nodes wired (key signing, source grants, relay route)"
else
  reject "light transcode node wiring missing (cmd/silo/transcode_node.go, internal/api/davyflix_node_routes.go)"
fi

# 20. Real season names (American Horror Story's "Murder House") win over
# numbered stand-ins ("Season 1", "Seizoen 1") in every season merge, the
# structure provider's seasons take another provider's names, and a stand-in
# localization never hides a real base-row name.
if grep -q 'mergeSeasonTitle(source, target, mode)' internal/metadata/merge.go \
  && grep -q 'fillStructureSeasonNames(' internal/metadata/series_structure.go \
  && grep -q 'seasonTitleMissing(' internal/metadata/language_fallback.go \
  && grep -q 'mergeSeasonTitleText(&loc.Title' internal/metadata/service.go \
  && grep -q 'titleutil.IsNumberedSeasonTitle(loc.Title' internal/catalog/localize.go; then
  pass "real season names beat numbered stand-ins"
else
  reject "season name wiring missing (internal/metadata/davyflix_season_titles.go)"
fi

# 21. Watched near the end: a play counts as watched at the credits marker or,
# without one, inside the end tail, not only past the watched percentage
# (internal/userstore/davyflix_watched_rule.go).
if grep -q 'completed = IsWatchedPosition(position, duration, t)' internal/userstore/threshold.go \
  && grep -q 'WithCredits(file.CreditsStart)' internal/api/handlers/playback.go \
  && grep -q 'thresholds.BelowMinResume(' internal/watchsync/service.go \
  && grep -q 'thresholds.BelowMinResume(' internal/sections/fetcher.go \
  && ! grep -q 'WatchedFraction(thresholds.WatchedPct)' internal/watchstate/service.go; then
  pass "watched near the end (credits marker or end tail)"
else
  reject "watched-near-the-end wiring missing (internal/userstore/davyflix_watched_rule.go)"
fi

# 22. DavyFlix names: DAVYFLIX_* > VIO_* > SILO_* for every variable
# (internal/envutil/davyflix_aliases.go) and davyflix directories that fall
# back to mounted or filled vio/silo ones (internal/davyflixpaths). An upstream
# sync that puts back a hard-coded /tmp/silo-transcode or /var/lib/silo default
# strands the data an older compose file mounts.
if [ -f internal/envutil/davyflix_aliases.go ] \
  && grep -q 'davyflixpaths.TranscodeDir()' internal/config/config.go \
  && grep -q 'davyflixpaths.LibDir("artwork")' internal/config/config.go \
  && grep -q 'davyflixpaths.LibDir("compat/jellyfin-web")' internal/config/config.go \
  && grep -q 'artworkLocalPath(m)' internal/config/db_loader.go \
  && grep -q 'davyflixSameArtworkRoot' internal/blobstore/filesystem.go \
  && grep -q 'DAVYFLIX_PLUGIN_CACHE_DIR' cmd/silo/davyflix_env.go \
  && ! grep -Eh '"/tmp/silo-transcode"|"/var/lib/silo/(artwork|compat)|TempDir\(\), "silo-transcode"' \
       internal/config/config.go internal/config/db_loader.go internal/playback/transcode_manager.go \
       internal/api/handlers/playback.go internal/jellycompat/handlers_playback.go \
       | grep -qv '^const legacyDefaultArtworkLocalPath'; then
  pass "DavyFlix env names and directories"
else
  reject "DavyFlix env/path wiring missing (internal/envutil/davyflix_aliases.go, internal/davyflixpaths)"
fi

# 23. A title that leaves its catalog list or catalog source keeps its streams
# (internal/catalog/davyflix_keep_departed_virtual.go); upstream deleted every
# stream without a resume point, so a series halfway through became unplayable.
# Plugin settings read the manifest through the plugin cache, not the recorded
# install path, which can name an older cache dir.
if [ -f internal/catalog/davyflix_keep_departed_virtual.go ] \
  && [ "$(grep -c 'davyflixKeepDepartedVirtualFiles(ctx, tx, "previous_collection_virtual_files")' internal/catalog/library_collection_repo.go)" -ge 2 ] \
  && grep -q 'davyflixKeepDepartedVirtualFiles(ctx, tx, "stale_virtual_file_claims")' internal/catalog/virtual_media.go \
  && ! grep -q 'LoadManifestFile(plugins.InstalledManifestPath(installation.InstallPath))' <(sed -n '/func (h \*PluginHandler) ListUserPluginSettings/,/^}/p' internal/api/handlers/plugins.go); then
  pass "departed virtual titles keep their streams"
else
  reject "keep-departed-virtual wiring missing (internal/catalog/davyflix_keep_departed_virtual.go)"
fi

# 24. Live online and browsing status: clients report presence and Admin →
# Users and the dashboard show it (internal/davyflixpresence,
# internal/apiv2/davyflix_presence.go, web/src/davyflix/presence/).
if grep -q 'registerDavyFlixPresence(reg)' internal/apiv2/document.go \
  && grep -q '<DavyFlixPresenceSync />' web/src/App.tsx \
  && grep -q 'useReportWatching(' web/src/player/components/VideoPlayer.tsx \
  && grep -q 'UserPresenceCell' web/src/pages/AdminUsers.tsx \
  && grep -q 'UserPresenceCell' web/src/components/admin/dashboard/widgets/UsersWidget.tsx; then
  pass "live online and browsing status"
else
  reject "presence wiring missing (internal/apiv2/davyflix_presence.go, web/src/davyflix/presence)"
fi

# 25. Client reports: the Android apps send them only to this server, so uploads
# are on by default (internal/diagnostics/settings.go).
if grep -qE 'defaultUploadsEnabledStr += "true"' internal/diagnostics/settings.go \
  && grep -qE 'DefaultUploadsEnabled += true' internal/diagnostics/settings.go; then
  pass "client report uploads on by default"
else
  reject "client report uploads must default to on (internal/diagnostics/settings.go)"
fi

# 26. DavyFlix Control: the device directory is wired, players can be tuned from
# a remote, and a virtual handoff may land on another release of the title.
if grep -q 'remote\.New(' internal/api/router.go \
  && grep -q 'registerRemotePlayback(reg)' internal/apiv2/playback.go \
  && grep -q 'record.LoginSessionID = ' internal/api/handlers/playback_v3.go \
  && grep -q 'tuningCommands(' internal/playback/remote/control.go \
  && grep -q 'startedFile(' internal/playback/remote/service.go \
  && grep -q 'sameVirtualTitleSQL(' internal/playback/remote/capacity.go; then
  pass "DavyFlix Control wired"
else
  reject "DavyFlix Control must stay wired (internal/playback/remote, internal/api/router.go)"
fi

# 27. DavyFlix Live: library channels are wired beside IPTV, and tuning in picks
# the file at that moment instead of storing one in the timeline.
if grep -q 'davyflixlive\.NewService(' internal/api/router.go \
  && grep -q 'NewDavyFlixLiveChannelsTask(' cmd/silo/main.go \
  && grep -q 'registerDavyFlixLive(reg)' internal/apiv2/document.go \
  && grep -q 'Versions\[0\].FileID' internal/apiv2/davyflix_live.go \
  && grep -q 'isLibraryChannelPlay(' internal/api/handlers/playback.go \
  && grep -q 'progress_persistence_disabled' internal/api/handlers/playback_admin_store.go \
  && grep -q 'progressPersistence: "client"' web/src/livetv/libraryChannel.ts; then
  pass "DavyFlix Live wired"
else
  reject "DavyFlix Live must stay wired (docs/architecture/live-tv.md)"
fi

# 28. Titles are prepared before playback, and Admin shows the start times.
if grep -q 'v2deps.DavyFlixPrepare = playbackHandler' internal/api/router.go \
  && grep -qE '"virtual_library.discover_before_playback": +"true"' internal/config/admin_settings.go \
  && [ "$(grep -c 'reg.prepareHomeRows(' internal/apiv2/home.go)" -eq 3 ] \
  && grep -q 'reg.prepareDetail(' internal/apiv2/catalog_items.go \
  && grep -q 'reg.prepareFromPresence(' internal/apiv2/davyflix_presence.go \
  && grep -q 'reg.watchVersionReady(' internal/apiv2/watch.go \
  && grep -q 'RemoteStreamRelay.DavyFlixWarm(' internal/api/handlers/davyflix_prepare.go \
  && grep -q 'remoteStreamRelay.DavyFlixWarmForProbe(' internal/api/router.go \
  && grep -q 'r.davyflixServeWarm(' internal/remotestream/relay.go \
  && grep -q 'useReportOpenedVersion(' web/src/pages/ItemDetail/MovieContent.tsx \
  && grep -q 'useReportOpenedVersion(' web/src/pages/ItemDetail/EpisodeContent.tsx \
  && grep -q 'davyflixRecordStart(' internal/api/handlers/playback_v3.go \
  && grep -q 'davyflixTraceStart(' internal/api/handlers/playback_virtual.go \
  && grep -q 'playbackHandler.DavyFlixProbeBeforeStart = true' internal/api/router.go \
  && grep -q 'davyflixProbeStillRunning(' internal/api/handlers/playback_virtual.go \
  && grep -q 'h.davyflixPreferDirectVersion(' internal/api/handlers/playback_v3.go \
  && ! grep -q 'playback.DVRPUStrippable(dvCtx' internal/api/router.go \
  && grep -q 'versions = davyflixPreparedVersionsFirst(versions)' internal/catalog/detail.go \
  && grep -q 'davyflixFileSizeText(text)' internal/virtuallibrary/stream/stream.go; then
  pass "titles prepared before playback"
else
  reject "titles must be prepared before playback (internal/apiv2/davyflix_prepare.go)"
fi

# 29. DavyFlix Wrapped shows our own icon and never revives a removed play.
if grep -q 'v2deps.Wrapped = ' internal/api/router.go \
  && grep -q '<SeasonalWrapped' web/src/pages/Home.tsx \
  && grep -q '<WrappedLauncher' web/src/pages/Catalog.tsx \
  && grep -q 'davyflix-wrapped-' web/src/components/wrapped/wrappedCard.ts \
  && ! grep -rq 'silo-mark' web/src/components/wrapped \
  && grep -q 'NOT p.history_removed' internal/api/handlers/playback_history_merge.go; then
  pass "DavyFlix Wrapped"
else
  reject "DavyFlix Wrapped must keep its wiring and icon (web/src/components/wrapped, playback_history_merge.go)"
fi

# 30. The test server shares the live database, so it may never migrate it or
# run background work on it, and only testers get in.
if grep -q 'requireDavyFlixTestSchema(ctx, pool)' cmd/silo/main.go \
  && grep -q 'isPrimaryNode && !testServer && !\*migrateOnly' cmd/silo/main.go \
  && [ "$(grep -c 'testServer' cmd/silo/main.go)" -ge 20 ] \
  && grep -q 'limitDavyFlixTestAccess(settingsRepo)' cmd/silo/main.go \
  && grep -q 'shareDavyFlixPresence(appCtx' cmd/silo/main.go \
  && [ "$(grep -c 'DavyFlixTestAccessAllowed' internal/auth/service.go)" -ge 2 ] \
  && grep -q 'DavyFlixTestAccessAllowed' internal/api/middleware/auth.go \
  && grep -q 'SetDavyFlixDeviceProfiles' cmd/silo/main.go \
  && grep -q '<BetaProfileNotice />' web/src/App.tsx; then
  pass "DavyFlix test server"
else
  reject "the test server must not migrate or work on the live database (cmd/silo/davyflix_test_server.go)"
fi

# 31. A collection sync takes one release lock per show, not per episode, and an
# unconfirmed movie costs only itself.
if grep -q '"catalog:release:%s:%s:%s"' internal/catalog/release_overrides.go \
  && grep -q 'keys = slices.Compact(keys)' internal/catalog/release_overrides.go \
  && [ "$(grep -c 'ErrMemberReleaseUnconfirmed' internal/catalog/library_collection_service.go)" -ge 5 ] \
  && grep -q 'davyflixReuseEpisodePlans(ctx, tx)' internal/catalog/item_repo.go \
  && grep -q 'davyflixCurrentEpisodeFiles(ctx, tx' internal/catalog/item_repo.go; then
  pass "collection sync survives long series and unconfirmed movies"
else
  reject "collection sync must not lock per episode or fail on one unconfirmed movie (release_overrides.go, library_collection_service.go)"
fi

# 32. "Sync now" outlives its request: a proxy that gives up must not cancel it.
if grep -q 'davyflixManualSyncs.run(ctx, id' internal/api/handlers/admin_collections_service.go \
  && grep -q 'davyflixSyncRunningText()' web/src/hooks/queries/collectionScope.ts; then
  pass "manual collection sync runs apart from its request"
else
  reject "Sync now must run detached from the request (davyflix_collection_sync.go, collectionScope.ts)"
fi

# 37. Every profile has an avatar: the built-in one until it picks or uploads its own.
if [ "$(grep -c 'profileavatar.WithDavyFlixDefaults(' internal/api/handlers/profiles.go)" -ge 1 ] \
  && grep -q 'withDavyFlixDefaultAvatar(ctx, store, p)' internal/api/handlers/profiles.go \
  && grep -q 'profileavatar.WithDavyFlixDefaults(rows)' internal/api/handlers/admin_users_service.go \
  && grep -q 'profileavatar.IsDavyFlixPreset(id)' internal/api/handlers/profile_avatars.go \
  && grep -q 'registerDavyFlixAvatars(reg)' internal/apiv2/document.go \
  && grep -q 'navigate(AVATAR_PAGE_ROUTE)' web/src/components/AppSidebar.tsx \
  && grep -q '<AvatarPicker />' web/src/pages/settings/InterfaceSettings.tsx; then
  pass "every profile has an avatar"
else
  reject "profiles without an own avatar must get a built-in one (internal/profileavatar/davyflix_presets.go)"
fi

# 33. Returning Shows lists series that are still returning. By the date their
# episodes were added, a virtual library's ended shows looked like they returned.
if grep -q '"mi.show_status = ' internal/sections/fetcher.go \
  && ! grep -q '^  returning_shows:.*lookback_days' web/src/lib/homeRows/paramFields.ts; then
  pass "Returning Shows goes by series status"
else
  reject "Returning Shows must go by show_status (fetchReturningShows in internal/sections/fetcher.go)"
fi

# 34. The administrator sets "Lower quality when buffering" for every profile:
# the manifest marks it admin_default and Admin -> Playback has the field.
if python3 - <<'PY' && grep -q 'BufferingDefaultAdminField form' web/src/pages/admin-settings/PlaybackSettings.tsx; then
import json, sys
defs = json.load(open("contracts/settings/v1/manifest.json"))["definitions"]
sys.exit(not any(d["key"] == "playback.buffering_quality_mode" and d.get("admin_default") for d in defs))
PY
  pass "server-wide default for lowering quality when buffering"
else
  reject "admin default for playback.buffering_quality_mode missing (web/src/davyflix/buffering)"
fi

# 35. "Show new episodes first" goes by air date for virtual episodes, not by when
# a sync added their files.
if grep -q 'nextUpReleaseLateral+davyflixNextUpReleaseLateral' internal/catalog/nextup_repo.go; then
  pass "new episodes first follows the air date of virtual episodes"
else
  reject "virtual next-up episodes must rank by air date (internal/catalog/davyflix_nextup_release.go)"
fi

# 36. Watch Companion reads virtual streams through the relay and identifies
# them by release. Upstream opens a local path and compares the hash, size and
# duration the playback probe rewrites, so every AIOStreams title would fail.
if grep -q 'Virtual:    virtual,' internal/api/router.go \
  && grep -q 'return virtualIdentity(file)' internal/dialogue/source.go \
  && [ "$(grep -c 'b.input(ctx, file)' internal/dialogue/build.go)" -eq 2 ] \
  && grep -q 'playback.IndexedSubtitleTrack(idx, ref)' internal/keptsub/readonly.go \
  && grep -q 'tesseract-ocr-eng' Dockerfile; then
  pass "Watch Companion reads virtual streams"
else
  reject "Watch Companion must read virtual streams (internal/dialogue/davyflix_virtual.go)"
fi

# 38. vio's catalogs lack the text of pages only DavyFlix has (Insights); it is
# kept in web/src/davyflix/locales and joined in vite.config.ts.
if grep -q 'davyflixCatalog(file)' web/vite.config.ts && python3 scripts/check-web-messages.py; then
  pass "every web message has English text"
else
  reject "web messages without text (web/src/davyflix/locales, catalogParts in web/vite.config.ts)"
fi

# 39. Tip voor jou: a profile recommends a title to another one.
if grep -q 'injectDavyFlixTips' internal/api/handlers/sections.go \
  && grep -q 'DavyFlixTips' internal/api/router.go \
  && grep -q 'DeliveryTypeDavyFlixTip' internal/notifications/display.go \
  && grep -q '"tip_from"' web/src/api/v2/notifications.ts \
  && grep -q 'TipDialogHost' web/src/App.tsx \
  && grep -q 'tip' web/src/components/MediaItemMenu.tsx \
  && grep -q 'ReceivedTips' web/src/pages/ItemDetail/components/ActionBar.tsx; then
  pass "tips between profiles are wired"
else
  reject "tips between profiles must stay wired (internal/davyflixtips, web/src/davyflix/tips)"
fi

# 40. Bioscoopstand: the server tells Home Assistant when a film starts, pauses
# and ends. The webhook address works as a password, so it stays encrypted.
if grep -q 'davyflixcinema' cmd/silo/main.go \
  && grep -q 'davyflix_cinema.webhook_url' internal/backup/settings_secrets.go \
  && grep -qi 'cinema' internal/serversettings/encrypted_settings_repo.go \
  && grep -q 'CinemaAdminCard' web/src/pages/admin-settings/PlaybackSettings.tsx; then
  pass "cinema mode reaches Home Assistant"
else
  reject "cinema mode must stay wired (internal/davyflixcinema, web/src/davyflix/cinema)"
fi

# 41. "View logs" in the playback history finds the log lines of a play: lines
# that name the session differently, the requests of the play, and the other
# sessions merged into the row.
if grep -q 'davyflixPlaybackSession(component, attrs)' internal/opslog/handler.go \
  && grep -q 'DavyFlixPlaySessions' internal/opslog/repo.go \
  && grep -q 'DavyFlixPlaySessions' internal/activitylog/repo.go \
  && grep -q 'davyflixPlaybackSessionToLog' internal/apiv2/observe.go \
  && grep -q 'davyflixNotePlaybackSession' internal/apiv2/playback.go; then
  pass "playback history finds the logs of a play"
else
  reject "log lines of a play must stay findable (internal/opslog/davyflix_playback_session.go, internal/apiv2/davyflix_playback_log.go)"
fi

# 42. Every poster shows the title's genre next to the quality badges. The server
# rejects the whole badge document over an id its schema does not list.
if grep -q '"genre"' contracts/settings/v1/schemas/card-overlays.json \
  && grep -q '"genre": true' internal/settingsmigrate/plan.go \
  && grep -q 'GENRE_OVERLAY' web/src/lib/overlays/registry/index.ts \
  && grep -q 'putGenreOnOwnLine(' web/src/components/overlays/CardOverlays.tsx \
  && grep -q '"color", "glass", "clean"' contracts/settings/v1/schemas/card-overlays.json \
  && grep -q 'COLOR_PRESET' web/src/lib/overlays/presets.ts \
  && grep -q 'genre: firstNonEmpty' web/src/lib/overlays/extractors.ts; then
  pass "posters show the genre badge"
else
  reject "the genre badge must stay wired (web/src/davyflix/overlays/genreBadge.ts, card-overlays.json)"
fi

# 43. A title no provider has a stream of gets the "Not available" badge. Only an
# answered, confirmed empty listing counts, so the resolver has to report each one.
if grep -q 'davyflixReportListing(' internal/virtuallibrary/resolver/resolver.go \
  && grep -q 'davyflixUnclear.note(' internal/virtuallibrary/resolver/resolver.go \
  && grep -q 'davyflixOverlayOf(' internal/apiv2/catalog_types.go \
  && grep -q 'davyflixOverlayOf(' internal/apiv2/catalog_items.go \
  && grep -q 'davyflixstreams.Default.Follow(' cmd/silo/main.go \
  && grep -q 'davyflixstreams.Default.Check(' cmd/silo/main.go \
  && grep -q '"davyflix_unavailable"' contracts/settings/v1/schemas/card-overlays.json \
  && grep -q '"davyflix_unavailable"' internal/settingsmigrate/plan.go \
  && grep -q 'UNAVAILABLE_OVERLAY' web/src/lib/overlays/registry/index.ts \
  && grep -q 'davyflixUnavailable' web/src/pages/ItemDetail/components/ActionBar.tsx; then
  pass "titles without streams get the Not available badge"
else
  reject "the Not available badge must stay wired (internal/davyflixstreams, web/src/davyflix/overlays/unavailable.ts)"
fi

# 44. A viewer's own rating runs from 1 to 10 (five stars with half stars). A Vio merge put the API
# back on 1 to 5 while the web UI and the apps already sent 1 to 10, so every rating above two and a
# half stars was refused.
if grep -q 'Rating int `json:"rating" minimum:"1" maximum:"10"' internal/apiv2/ratings.go; then
  pass "personal ratings accept 1 to 10"
else
  reject "setRating must accept 1 to 10, the scale the clients send and the database stores (internal/apiv2/ratings.go)"
fi

# The merge driver itself is per-clone setup (see `make install-hooks`), not
# committed content: fresh CI checkouts never have it. Report, don't fail —
# verification must stay read-only and green on a clean clone.
driver="$(git config merge.ours.driver 2>/dev/null || true)"
if [ "$driver" = "true" ]; then
  pass "git merge.ours.driver configured for .gitattributes"
else
  echo "warn  - git merge.ours.driver not configured (run: make install-hooks)"
fi

if [ "$fail" -ne 0 ]; then
  echo "fork invariants BROKEN — see docs/architecture/fork-divergence.md" >&2
  exit 1
fi

# Working-tree formatting: CI gates gofmt and prettier --check, and the repo
# pre-commit hook does not. Catch it here before pushing, not after.
# CI formats with the module's Go toolchain, and gofmt's alignment changed
# between Go releases, so resolve gofmt from the toolchain `go` selects rather
# than from PATH: a stale PATH gofmt reports files as unformatted that CI
# accepts.
GOFMT="$(go env GOROOT 2>/dev/null)/bin/gofmt"
if [ ! -x "$GOFMT" ]; then
  GOFMT=gofmt
fi
if [ -n "$("$GOFMT" -l internal cmd 2>/dev/null)" ]; then
  reject "gofmt clean: $("$GOFMT" -l internal cmd 2>/dev/null | tr '\n' ' ')"
else
  pass "gofmt clean"
fi
if [ -d web/node_modules ]; then
  if pnpm --dir web run format:check >/dev/null 2>&1; then
    pass "prettier clean"
  else
    reject "prettier clean (run: pnpm --dir web exec prettier --write <files>)"
  fi
else
  echo "skip  - prettier clean (web/node_modules absent)"
fi

if [ "$fail" -ne 0 ]; then
  echo "fork invariants BROKEN — see docs/architecture/fork-divergence.md" >&2
  exit 1
fi
echo "fork invariants hold"
