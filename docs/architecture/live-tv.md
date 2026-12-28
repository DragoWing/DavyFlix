# Live TV / IPTV (DavyFlix fork)

DavyFlix adds Live TV on top of upstream Silo. Upstream lists it as a non-goal;
this fork ships it and never proposes it upstream (see CLAUDE.md). This page
records the invariants a change must keep.

## Isolation

- A source belongs to one profile: `iptv_sources` is keyed by
  `(user_id, profile_id)` with a foreign key to `user_profiles`, and every
  query, cache key (`davyflix:iptv:<kind>:<user>:<profile>:<source version>`)
  and stream token carries that pair. Profiles on one account never read each
  other's channels, credentials, or streams.
- Each profile streams with its own provider login, so the provider's
  connection limit applies per profile, never across the household.

## Secrets

- `password_enc`, `m3u_url_enc` and `xmltv_url_enc` are sealed with
  `SECRET_KEY` (`internal/secret`), AAD `iptv_sources:<column>:<user>/<profile>`.
  M3U and XMLTV URLs are treated as secrets because they usually embed the
  login.
- API responses never return the password or full M3U/XMLTV URLs, only the
  host. Provider errors are rewritten so they never contain a URL.
- Backups leave `iptv_sources` out (`internal/backup/credentials.go`); after a
  restore each profile enters its login again.

## Stream proxy

- `GET /api/v2/iptv/channels/{id}/stream` (profile scoped) mints play tokens:
  the provider URL, owner and expiry sealed with `SECRET_KEY`, base64url, plus
  a container suffix (`.m3u8`, `.ts`). `GET|HEAD /api/v2/iptv/play/{token}` is
  public and authorizes by the token alone, so `<video>`, hls.js, ExoPlayer and
  MPV can open it without headers.
- HLS playlists are rewritten so every child playlist, key and segment URI is a
  relative play token inheriting the parent's expiry; media bytes stream
  through with a per-write deadline. The client only talks to the server's own
  origin, which avoids mixed-content blocking for `http://` providers.
- A tune-in's own (entry) playlist that the provider served from a redirect is
  answered with a one-variant master playlist pointing at the redirected
  address. Xtream panels redirect `/live/<user>/<pass>/<id>.m3u8` to a
  per-session URL; reloading the original address every few seconds would open
  a new provider session each time, which the panel counts against the
  connection limit and then ends the earlier one, so playback stops after
  about a minute. Only entry tokens (the `n` claim) are pinned, so a pinned
  variant is never pinned again.
- Every play-route stream is a live channel, so rewritten playlists drop
  `#EXT-X-ENDLIST` and `#EXT-X-PLAYLIST-TYPE`. Some panels serve a live
  channel as a short fixed playlist with an end marker and expect the player
  to fetch it again; players would otherwise treat it as a finished video of
  about a minute. Such a playlist is not pinned, since its own address is the
  one to reload.
- The web player prefers the MPEG-TS form (mpegts.js): one continuous
  provider connection, as IPTV boxes use. HLS opens a provider connection per
  segment plus playlist reloads, which some panels answer by ending the
  session. HLS is the fallback for browsers without MSE and providers without
  TS.
- Clients re-tune by themselves when a stream drops (provider closed the TS
  body, an HLS network error that in-place recovery could not fix, or a frozen clock), with a fresh
  `/channels/{id}/stream` call, backoff and a capped retry count. The web
  player does this in `web/src/livetv/LiveTvPlayer.tsx`; the Android apps do
  the same.
- All provider traffic (lineups, guides, streams, logos) goes through
  `remotestream.NewSafeClient`: public addresses only, validated redirects,
  pinned DNS. Logos use a deterministic HMAC token (`/api/v2/iptv/logos/{token}`)
  so browsers can cache them.

## Lineup and guide

- Xtream Codes: `player_api.php` live categories and streams; the guide is the
  panel's `xmltv.php` unless the profile sets its own XMLTV URL.
- M3U: `#EXTINF` entries; movies and series (VOD paths, file extensions, VOD
  group names) are dropped. The playlist's `url-tvg` is used when no XMLTV URL
  is set.
- XMLTV is streamed (gzip detected), matched by `tvg-id` and then by
  normalized display name, and kept for a window of 3 hours back to 36 hours
  ahead. Playlists without channel numbers are numbered by position from 1.
- Lineups and guides are cached per profile and source version, in Redis when
  configured (otherwise in process), plus the decoded form of the most recent
  ones on each node. A lineup is fresh for 1 hour and a guide for 4 hours;
  after that the cached copy is still served at once and rebuilt in the
  background (stale-while-revalidate, kept up to 24 hours), so opening the
  guide never waits on the provider once the server has a copy. A rebuild that
  fails, or a guide that comes back empty, keeps the previous copy and is
  tried again after 10 minutes. Saving a source builds its lineup and guide in
  the background right away.

## Favourites

- `iptv_favorites` holds a profile's favourite channel ids, keyed by
  `(user_id, profile_id, channel_id)` with the same profile foreign key as
  `iptv_sources`. The web app and the Android apps read and write it through
  `GET /api/v2/iptv/favorites`, `PUT|DELETE /api/v2/iptv/favorites/{channel_id}`
  and `is_favorite` / `?favorites=true` on `listIPTVChannels`, so a favourite
  set on one device shows on the others.
- Marking checks the id against the profile's lineup; unmarking does not, so a
  channel the provider dropped can still be cleared. Deleting the source clears
  the favourites, since another provider reuses the same ids for other
  channels. A profile has at most 1000.
- Backups leave the table out with `iptv_sources`: the ids mean nothing without
  the source.

## Recently watched

- `iptv_recents` holds a profile's last 50 watched channel ids with
  `watched_at`, keyed and isolated like `iptv_favorites`. Clients record a
  channel with `PUT /api/v2/iptv/recent/{channel_id}` once it has played for
  a few seconds (zapping past a channel does not count), read it with
  `GET /api/v2/iptv/recent` or `listIPTVChannels?recent=true` (newest
  first), and clear it with `DELETE /api/v2/iptv/recent` (web: "Clear list"
  above the Recently watched group; Android: "Wissen"). Deleting the source
  clears it; backups leave it out.

## Guide layout

- The web page (`web/src/livetv/LiveTvPage.tsx`, `LiveTvGuide.tsx`) and the
  Android apps use the set-top-box layout: an info panel and a live preview of
  the playing channel on top, channel groups (Favourites, Recently watched,
  All channels, the provider's groups) on the left, and the guide as a
  horizontal timeline with a red line at the current time. Choosing the
  playing channel again opens it full screen, where up and down zap through
  the list the guide shows.

## Subtitles

- Text style is the profile's shared `playback.subtitle_appearance`, the same
  setting the regular players use; Live TV adds no setting of its own. The
  Android apps can follow the system caption style (CaptioningManager) instead.
- Web (`web/src/livetv/captions.ts`, `LiveTvCaptions.tsx`): tracks run hidden
  and an overlay draws the cues in that style. hls.js exposes CEA-608/708 and
  WebVTT renditions; mpegts.js exposes no subtitles, so the CC menu offers to
  play that browser through HLS instead (remembered per browser). TS stays the
  default. DVB bitmap and teletext subtitles do not play in the browser.
- Live Captions transcribe the stream's own audio, never the microphone: on the
  web through the Web Speech API with a MediaStreamTrack from
  `captureStream()` (browsers that predate track input count as unsupported);
  on Android 13+ through `SpeechRecognizer` with an app audio source fed by a
  `TeeAudioProcessor` in the player's audio sink.

## Library channels (DavyFlix Live)

An administrator makes 24/7 channels from the library (Live → settings →
channels). It follows Silo's TV channels, without its tuner and DVR parts. The
menu entry is called "Live"; "DavyFlix Live" is the guide group these channels
are in.

- `davyflix_live_channels` holds the rule, the order and a seed. The rule is
  Silo's: sources (series and library collections, any or all of them), a filter
  in the rule language of smart collections, and which episodes play (seasons,
  specials, words they mention). Fields that differ per viewer are refused. A
  rule that names nothing is refused; it never means the whole library. The
  `genres`, `year_min` and `year_max` fields are from before filters and still
  work; the web builder turns them into filters when a channel is edited.
- `davyflix_live_slots` holds the timeline, laid out back to back a week ahead
  by the "davyflix_live_channels" task and after an edit. A rebuild keeps what
  is on air.
- Shuffled channels take turns as Silo's do (`rotation.go`, `parts.go`, ported
  from upstream's `internal/tv/rotation.go` and `episodeparts`): rounds in an
  order drawn from the seed, two-part episodes together. Each slot stores its
  turn, and the channel's `progress` the last episode aired per series, because
  slots are kept for a day only. Port upstream fixes to those files here too.
- A slot names a movie or episode, never a file. The versions of a virtual
  library come and go, so `GET /api/v2/iptv/channels/{id}/on-air` picks the file
  when somebody tunes in: the first version of the title for that profile, which
  already follows its audio language. Do not store file ids in the timeline.
- Tuning in is ordinary playback (`/playback/start`) from the position on-air
  returns, measured on the server's clock. So virtual streams, transcode nodes
  and subtitles work as on a title's page. Clients start it with client-owned
  progress: a channel never writes history, resume points or tracker scrobbles.
  The admin history skips it as well (`isLibraryChannelPlay` in
  `internal/api/handlers/davyflix_live_history.go`), so Insights and Wrapped do
  not count it. Now Playing still shows it while it runs.
- At the end of a programme the client asks on-air again. About 30 seconds
  before that it asks for `?upcoming=true` and starts that title's session at 0,
  so finding a stream does not hold up the change. A refusal (a stream limit) is
  ignored; the change then starts the session itself. A prepared session that is
  not used is stopped.
- Channel ids start with `dfl-`, so they never meet a provider's ids in
  favourites and recents. The API merges the channels into the profile's own
  lineup and guide; the cached provider lineup never contains them. Without an
  IPTV source, or while the provider is down (`provider_unavailable`), the
  library channels still work.

### Who sees what

- A profile sees a channel by its own answer in `davyflix_live_channel_access`,
  else by the channel's access mode: `everyone` (every profile except child
  profiles) or `selected` (nobody). `visibleSQL` in
  `internal/davyflixlive/viewer.go` is the only copy of that rule; favourites,
  recents, guide and on-air all go through it. A channel a profile does not see
  answers 404.
- Library access, rating and age limits of the profile still apply to every
  programme: one it may not watch is absent from its guide and does not play.
- `davyflix_live_hidden_groups` hides groups of a profile's own IPTV source.
  The administrator picks from group names only; another profile's channels,
  addresses and login are never shown.

## Timeshift

- `internal/iptv/timeshift.go` keeps the last 30 minutes of an IPTV channel
  while somebody watches it as MPEG-TS. The server reads the provider once per
  profile and channel, writes segments cut at keyframes to scratch space, and
  serves live viewers and the rewind playlist (`timeshift_url`, HLS) from the
  same files. Going back therefore never opens a second provider connection.
- The buffer belongs to one profile's source, like every stream, and its
  playlist needs its own play token (kind `dvr`). It disappears shortly after
  the last viewer leaves and is bounded by size and free disk space, which
  shortens the window. It lives on the server that relays the channel; another
  server of a cluster answers not found and the player stays live.
- A channel that only plays as HLS has no buffer. Library channels need none:
  the viewer moves through the title itself.

## Where the code lives

Own files: `internal/iptv/`, `internal/davyflixlive/`, `internal/apiv2/iptv.go`,
`internal/apiv2/davyflix_live*.go`, `internal/taskmanager/tasks/davyflix_live_channels.go`, the
`*_davyflix_live_channels.sql`, `*_add_iptv_sources.sql`, `*_add_iptv_favorites.sql` and `*_add_iptv_recents.sql` migrations, and `web/src/livetv/` (including its own
Dutch/English text, since `web/src/locales/` is regenerated on every sync).
Shared files carry only wiring: `internal/api/router.go` (services),
`cmd/silo/main.go` (the timeline task),
`internal/api/testdata/media_routes.txt` (timeshift route),
`internal/backup/tables.go` and `credentials_stricter.go` (the `davyflix_live_*` tables),
`internal/apiv2/router.go` and `document.go` (dependency and registration),
`internal/apiv2/document_test.go` (profile-token list),
`internal/backup/credentials.go` and `users_registry.go` (table
classification of `iptv_sources`, `iptv_favorites` and `iptv_recents`),
`internal/contractledger/ledger_test.go` (v2-only mutations), `web/src/App.tsx` (routes), `web/src/components/AppSidebar.tsx`
(sidebar row) and `web/src/lib/userSettingsNav.ts` (settings entry).
