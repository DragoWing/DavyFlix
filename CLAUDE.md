# DavyFlix

DavyFlix is Davy's eigen build van [kipsilabs/vio](https://github.com/kipsilabs/vio)
(zelf een fork van Silo-Server/silo-server). Alle algemene regels voor deze codebase
staan in AGENTS.md en gelden hier volledig:

@AGENTS.md

De regels hieronder gaan voor waar ze botsen.

## Brandingregels

Alleen zichtbare branding heet DavyFlix. Interne namen blijven Silo/Vio, zodat de
bestaande PostgreSQL-database, plugins (zoals TheIntroDB) en upstream-syncs blijven werken.

Wel DavyFlix:
- `web/index.html` (`<title>`) en `web/public/site.webmanifest` (`name`, `short_name`).
- Standaard servernaam: `DefaultServerName` in `internal/branding/branding.go`,
  `DEFAULT_SERVER_NAME` in `web/src/contexts/BrandingProvider.tsx` en
  `web/src/pages/admin-settings/GeneralSettings.tsx`, `PRODUCT_NAME` in
  `web/src/lib/documentTitle.ts`, en de defaults `branding.server_name`,
  `jellyfin_compat.server_name` en `email.from_name` in `internal/config/`.
- Vaste Engelse teksten in de web-UI en serverteksten die gebruikers zien (e-mail,
  Discord-meldingen, onboarding) noemen DavyFlix.
- Standaard afzender of productnaam in mail, uitnodigingen, wachtwoordreset en
  Discord-meldingen (`internal/mail`, `internal/invitations`, `internal/passwordreset`,
  `internal/notifications`).
- Logo en iconen in `web/public/` (`vio-wordmark-sidebar.png`, `vio-icon-1024.png`,
  `web-app-icon-*.png`, `maskable-icon-512.png`, `apple-touch-icon.png`, `favicon.ico`)
  en `internal/mail/assets/silo-wordmark.png`. De bestandsnamen blijven gelijk, zodat
  geen code naar nieuwe paden hoeft te wijzen.

Nooit hernoemen:
- Go module-pad (`github.com/Silo-Server/silo-server`), package- en bestandsnamen.
- Databasenamen, tabellen, migraties en `server_settings`-sleutels.
- Plugin-ID's (`silo-plugin-...`), plugin-SDK en HTTP-headers (`X-Silo-*`, `X-Vio-*`).
- API-routes (`/api/v2`, jellycompat) en gegenereerde contracten.
- Client-ID's richting Plex, Jellyfin en Emby (`internal/historyimport`).
- Vertaalbestanden in `web/src/locales/`: die worden gegenereerd en bij elke sync
  overschreven. `web/src/i18n/rebrand.ts` vervangt "Silo"/"Vio" daarin bij het laden door
  DavyFlix (alle talen), behalve waar het echt over Silo gaat (Silo-apps, pushrelay,
  marker service, pluginreview). Pas uitzonderingen daar aan, niet in de JSON.

## Upstream bijhouden

- Sync met kipsilabs/vio via GitHub "Sync fork" of een merge commit; nooit rebasen.
- Conflict op een van de bestanden hierboven: houd de DavyFlix-waarde en neem de rest
  van upstream over. Bij de PNG/ICO-bestanden houd je gewoon onze versie.
- Zoek na een sync op nieuwe zichtbare "Vio"/"Silo"-defaults:
  `git diff <oude-main>..HEAD | grep -E '^\+.*"(Vio|Silo)"'`.
- Verandert een default, werk dan ook de tests en fixtures bij die hem vastleggen
  (`make apiv2-fixtures` voor `contracts/api/v2/fixtures/`).

## Docker-build

- `.github/workflows/docker-davyflix.yml` bouwt bij elke push op `main` (of handmatig)
  de root-`Dockerfile` en pusht `ghcr.io/<owner>/davyflix:latest`, `:sha-<kort>` en `:build-<nummer>`. Het buildnummer is het runnummer + 1505 (de laatste Vio-build), en staat in de admin-sidebar als `<nummer> · <hash>`.
- Architecturen: `linux/amd64` en `linux/arm64`, elk native op een eigen GitHub-runner
  (`ubuntu-24.04` / `ubuntu-24.04-arm`), samengevoegd tot één multi-arch tag.
- De upstream-workflow `docker.yml` pusht naar dezelfde image-naam; zet die in GitHub
  uit (Actions → Docker Image → Disable workflow) in plaats van het bestand te wijzigen.
- Lokaal bouwen: `docker build -t davyflix .` (Commands assume the repository root is the cwd.)
