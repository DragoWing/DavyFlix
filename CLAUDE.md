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
- Logo en iconen in `web/public/` (`vio-wordmark-sidebar.png`, `vio-icon-1024.png`, `vio-icon-128.webp`,
  `web-app-icon-*.png`, `maskable-icon-512.png`, `apple-touch-icon.png`, `favicon.ico`)
  en `internal/mail/assets/vio-wordmark.png`. De bestandsnamen blijven gelijk, zodat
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

## Omgevingsvariabelen en mappen (DavyFlix-namen)

- Elke `SILO_*`- en `VIO_*`-variabele mag ook `DAVYFLIX_*` heten. Bij het starten kopieert
  `internal/envutil/davyflix_aliases.go` per naam de eerste niet-lege waarde in de volgorde
  `DAVYFLIX_` > `VIO_` > `SILO_` naar alle drie, zodat upstream-code die alleen de oude naam leest
  hem ziet. De server logt welke naam hij negeerde (zonder waarde). Gebruik in nieuwe code en
  voorbeelden de `DAVYFLIX_`-naam; hernoem upstream-lezers niet.
- Mappen: standaard `/var/lib/davyflix/...` en `/tmp/davyflix-...` (`internal/davyflixpaths`). Is de
  vio- of silo-map gemount of staat er al data in, en is hij schrijfbaar, dan blijft de server die
  gebruiken. Zo blijft een oude compose met `/var/lib/vio/artwork` of `/tmp/vio-transcode` werken.
  Een opgeslagen `playback.transcode_dir` die een oude standaard herhaalt telt als standaard; een
  artworkpad `/var/lib/{davyflix,vio,silo}/artwork` is voor blobstore één en dezelfde root.
- Opgeslagen padinstellingen (`artwork.local_path`, `playback.transcode_dir`, `download.artifact_dir`,
  `jellyfin_compat.web_install_dir`/`web_dir`) die nog een oude vio- of silo-standaard bevatten, zet de
  hoofdserver bij het starten om naar de map die in gebruik is (`config.DavyFlixPathSettingRewrites`,
  `applyDavyFlixPathSettings` in `cmd/silo/davyflix_env.go`). Met een compose op de davyflix-paden toont
  Admin dus `/var/lib/davyflix/...`. De opgenomen artwork-identiteit blijft staan.
- Na een sync: een nieuwe hardgecodeerde `/tmp/silo-...`- of `/var/lib/silo/...`-standaard gaat via
  `davyflixpaths`. `scripts/check-fork-invariants.sh` (check 22) bewaakt de bedrading.

## Live TV / IPTV (DavyFlix-afwijking)

Live TV / IPTV is in DavyFlix wél toegestaan, ondanks de non-goals van upstream in AGENTS.md
en `docs/non-goals.md`. DavyFlix wordt nooit upstream ge-PR'd.

- Elke profiel heeft een eigen IPTV-bron (Xtream Codes of M3U + XMLTV), versleuteld opgeslagen
  met `SECRET_KEY`. Profielen zien nooit elkaars zenders, streams of inloggegevens.
- Code staat in eigen bestanden: `internal/iptv/`, `internal/apiv2/iptv*.go`, eigen
  migraties, en `web/src/livetv/` (met eigen NL/EN-teksten, want `web/src/locales/` wordt
  overschreven). Op gedeelde code alleen bedrading: zie de lijst onderaan
  `docs/architecture/live-tv.md`; houd die lijst bij en los conflicten daar op na een sync.
- Invarianten (isolatie per profiel, versleuteling, stream-tokens, SSRF-bescherming) staan in
  `docs/architecture/live-tv.md`.
- In het menu heet het "Live" (zoals bij Silo), op web, telefoon en TV. De gidsgroep met eigen zenders heet "DavyFlix Live".
- Eigen 24/7-zenders uit de bibliotheek (`internal/davyflixlive/`, naar Silo's TV channels): de admin maakt ze onder Live →
  instellingen vanuit startsjablonen zoals bij Silo (hele bibliotheek, genre, decennium, serie, acteur, studio, collectie, of in
  één keer een zender per genre) met de regels van slimme collecties (`RuleBuilder`), en bepaalt per profiel wie wat ziet (ook groepen van iemands eigen IPTV zijn te
  verbergen). De programmering noemt titels, nooit bestanden; de stream (ook AIOStreams) kiest de server bij het inschakelen
  (`GET /api/v2/iptv/channels/{id}/on-air`). Ongeveer 30 s voor het einde vraagt de speler `?upcoming=true` en start hij het
  volgende programma alvast. Is de titel eerder klaar dan zijn plek (de plek volgt vaak de runtime van TMDB), dan begint het
  volgende programma meteen en loopt de kijker iets voor op de zender; meer dan één plek voor wacht hij weer (`libraryChannel.ts`,
  Android `LiveTvFeed.tuneLibrary`). Kijken op zo'n zender telt nooit als bekeken en
  komt ook niet in de admin-geschiedenis, Insights of Wrapped (`internal/api/handlers/davyflix_live_history.go`). Vergeet de
  sessie in het geheugen dat hij van een zender kwam, dan kijkt de server het na in de startaanvraag en de lifecycle-rij
  (`davyflixIsLibraryChannelPlay`); zo bleef op 1 januari 2027 toch een Live-film staan.
- Terugspoelen (30 minuten): `internal/iptv/timeshift.go` leest de provider één keer per profiel en zender en bewaart de
  MPEG-TS-stream tijdelijk op schijf. Terugspoelen mag nooit een tweede verbinding bij de provider openen.
- `scripts/check-fork-invariants.sh` (check 27) bewaakt de bedrading na een sync.
- Clients: de web-UI en de Android-apps van DavyFlix (telefoon en TV, in
  [DragoWing/DavyFlix-Android](https://github.com/DragoWing/DavyFlix-Android), map
  `davyflix/kotlin/eu/dragowing/davyflix/livetv/`). Die gebruiken `/api/v2/iptv/*` en voor eigen zenders het gewone `/playback`; verander
  je die API, werk dan ook de app bij. De officiële Silo/Vio-apps tonen het niet. Tuners, DVR en
  `.strm` blijven buiten scope.

## AI-ondertiteling (DavyFlix-afwijking)

- Whisper draait niet in de image: de server stuurt audio naar een OpenAI-compatibele
  speech-provider (Admin → AI Services). Vertalen naar een andere taal dan Engels gaat via de
  tekst-provider (LLM), want Whisper vertaalt alleen naar Engels.
- Virtuele streams (`virtual://`, AIOStreams/Real-Debrid) worden voor ffmpeg opgelost via
  `internal/subtitles/ai/virtual_input.go` en de relay-resolver van downloads. Houd die
  bedrading (`SetVirtualInputResolver` in `internal/api/router.go`) na een sync intact.
- Zonder S3-bucket (lokale opslag) gebruikt de ondertitelmanager de lokale blob-store
  (`subtitleManagerStore` in `internal/api/subtitle_manager_store.go`). Upstream maakt de manager
  alleen met S3, en zonder manager bestaat de AI-ondertitelservice niet. Houd dit na een sync intact.
- Een audio-aanvraag met vertaling (`transcribe_translate`) wordt bij het aanmaken omgezet naar
  het vertalen van een bestaande tekstondertitel als die er is (`prefer_text_source.go`).
  Achtergrondjobs sturen chunks van max. 120 s, drie tegelijk, naar de speech-provider
  (`chunk_pool.go`); ffmpeg herverbindt bij HTTP-invoer (`httpInputArgs`).
- Snelheid (`internal/subtitles/ai/`): vertalen stuurt de eerste batch (40 regels) alleen en daarna 4
  batches tegelijk (`translateConcurrency`, `aitranslate.Request.Concurrency`); Gemini Flash krijgt
  `reasoning_effort` "none" (2.x) of "minimal" (3.x), en weigert de provider dat, dan valt de vertaler terug op
  de ingestelde waarde (`withoutThinking`). Een live job (met `session_id`) knipt audio eerst in 30 s
  (`live_asr_chunk_seconds`) en daarna in 60 s, twee tegelijk bij de speech-provider, en vertaalt elk blok
  meteen. Een live vertaling van een ingebouwd spoor leest dat spoor daarnaast met een tweede ffmpeg vanaf de
  kijkpositie (15 minuten) en vertaalt die regels meteen in batches (`embedded_preview.go`); ze komen uit het bestand
  zelf en lopen dus synchroon. Als het hele spoor geladen is, worden de al vertaalde regels hergebruikt. Geen externe
  .srt als bron: die kan van een andere release zijn en verkeerde tijden hebben.
- Automatische synchronisatie (`subtitles.auto_sync`) werkt ook voor AIOStreams-rijen: `subsync` leest
  `virtual://` via de stream-relay (`Deps.VirtualInput`, bedraad in `internal/api/router.go`), altijd op de
  hoofdserver. Zo lopen OpenSubtitles-downloads voor zulke streams synchroon met het geluid.
  Elk gelezen byte telt mee voor de datalimiet van de provider (Premiumize fair use), en ffmpeg leest per venster het
  hele stuk van het bestand, niet alleen het geluid. Een virtuele rij gebruikt daarom altijd 8 vensters van 60 s
  (upstream 12 x 120 s, of het hele bestand onder 45 minuten): `virtualSampledWindows` in `internal/subtitles/subsync/speech.go`.
- Live regels voor de apps: een live job bewaart zijn regels in het geheugen van de node (`live_cues.go`);
  `GET /api/v2/subtitles/ai/jobs/{id}?cues_since=N` geeft ze terug (`live_cues`, `live_cue_next`), ook zonder
  realtime-kanaal. De Android-apps tonen ze tot het complete spoor klaar is. Het complete spoor wordt opgeslagen
  en bij de volgende keer direct gebruikt.
- CPU-sidecars (speaches + Ollama): `deploy/davyflix/ai-subtitles.compose.yml`.
- Standaard doeltaal in de web-AI-dialoog is Nederlands (`SubtitleTranslateModal.tsx`).
- Voorkeurstaal voor ondertitels: de webspeler schakelt over naar een volledig spoor in die taal dat
  later binnenkomt, tenzij de kijker zelf koos (`davyflixPreferredSubtitle.ts`). Heeft het bestand er
  geen, dan zoekt de speler één keer per bestand op de achtergrond bij de ondertitelproviders, downloadt
  de beste match en activeert die (`davyflixAutoSubtitles.ts`). Alleen een volledig spoor met een echte taalcode in de
  voorkeurstaal telt als "er is al een ondertitel": een naamloos of onbekend spoor ("Subtitle 2", `und`)
  of een spoor dat niet laadt (`failedTracks`) houdt het zoeken niet tegen. Zo'n naamloos spoor wordt ook nooit
  automatisch gekozen, ook niet via een onthouden seriekeuze: de server slaat het over in de plankeuze
  (`selectPreferredSubtitleV3`, `internal/api/handlers/davyflix_subtitle_named_language.go`) en de webspeler in Auto
  (`namedLanguagePick`); de ondertitels blijven dan even uit tot het spoor in de voorkeurstaal er is. Dat geldt voor elke taal;
  alleen Nederlands heeft daarna nog het AI-vangnet. Bedrading in `VideoPlayer.tsx`.
  Is de voorkeurstaal Nederlands, dan begint dat al op de pagina van een film of aflevering:
  `web/src/pages/ItemDetail/davyflixDutchPrefetch.ts` (aangeroepen uit `ActionBar.tsx`) laat de server
  de beste Nederlandse ondertitel downloaden, één keer per bestand per paginalading, net als de
  Android-apps (`DutchSubtitlePrefetchEffect`).
- Zoekresultaten kiezen (`pickBestSubtitleResult`) gaat op web en Android in dezelfde volgorde: hoogste
  matchscore (releasenaam/hash), dan niet-SDH, dan meeste downloads. De releasenaam van de spelende versie
  is `release_name`, anders de bestandsnaam, en voor `virtual://`-versies `edition_raw`
  (`playingReleaseName`, Android `DutchAutoSubtitles.playingRelease`). Wijzig je dit, pas dan beide aan.
- Nederlandse keten: embedded Nederlands eerst; tussen gelijkwaardige NL-tracks wint de beste
  release-match (`refinePreferredMatch`). Zoeken voor AIOStreams-rijen gebruikt
  `provider_release_name` en `provider_video_hash` (`subtitle_search_virtual.go`). Vindt de
  achtergrondzoektocht niets, dan start de speler zelf een AI-job (vertaling van een tekstspoor, embedded
  eerst; anders Whisper + vertaling). Menuknop "AI Nederlands maken (synchroon)" vertaalt de embedded
  track, ook als er al een NL-download is. API: `translate` met `source_index` -1 laat de server de
  bron kiezen (embedded eerst), bedoeld voor de Android-apps.

## Audiotaal bij AIOStreams-streams (DavyFlix-afwijking)

- Automatische keuze volgt `playback.audio_language` van het profiel (serie-, bibliotheek-, apparaat- en
  profielniveau; "origineel" wordt de originele taal van de titel). Een stream met die taal gaat voor, dan
  MULTI/dual-audio zonder talenlijst, dan streams zonder taalinfo, dan streams in alleen andere talen; binnen
  dezelfde rang blijft de bestaande volgorde (kwaliteit, apparaat, probe, geaccepteerd vóór afgewezen). Dit gaat
  ook vóór `server-order` en custom-format-rejects.
- Herkenning: `internal/virtuallibrary/stream/davyflix_audio_language.go` (`PreferredAudioLanguageRank`) leest de
  gestructureerde talen (AIOStreams `streamData.parsedFile.languages` bij `PROVIDE_STREAM_DATA=true`, de
  geparste `AudioLanguages`, gedeclareerde of geprobede audiosporen) en de streamtekst: namen (German/Deutsch),
  codes (GER/DEU, hoofdletter-DE), vlaggen en "DL" (Duits). Een taal naast een ondertitelwoord ("NL subs",
  "💬 Dutch") telt niet als audio; WEB-DL is geen taal.
- Plekken: de standaardversie op de detailpagina (`internal/catalog/davyflix_audio_language_versions.go`, haak in
  `buildPlaybackInfoWith` en `sortFileVersions`; clients spelen die versie als de kijker niets kiest) en een
  neutrale start (`internal/api/handlers/davyflix_virtual_audio_language.go`, haak in
  `resolveVirtualPlaybackSource`). Een keuze van de kijker en een sessiebinding blijven staan.
- Het audiospoor zelf kiest de bestaande `SelectAudioTrack` bij de start.
- De voorkeurstaal gaat ook voor de laatst gespeelde versie: elke start onthoudt zijn versie (`last_file_id`), dus een
  release die één keer speelde (bijv. Italiaans) bleef anders voorgoed de standaard. Staat er een versie in de voorkeurstaal
  en is de laatst gespeelde dat niet, dan laat de detailpagina `last_file_id` weg
  (`catalog.PreferAudioLanguageOverLastFile`, haken in `enrichItemDetail` en `WatchDetail`). Een expliciete keuze in het
  versiemenu wint nog steeds. De versielijst houdt de taalvolgorde ook na het vooraan zetten van geprobede versies.
- Versies in de voorkeurstaal krijgen `davyflix_audio_language_match: true`; de Android-apps kiezen bij Auto eerst daaruit
  (hun Auto sorteert verder zelf op resolutie en negeert de servervolgorde).
- De web-UI en de Android-apps houden een laatst gespeelde versie alleen als standaard als die in de voorkeurstaal is of
  geen versie dat is (`keepsPreferredAudioLanguage` in `versionRankingUtils.ts`; Android `PlaybackVersionSelector.kt`).
- Heeft de gekozen versie geen spoor in de voorkeurstaal, dan kiest de server het spoor in de originele taal van de titel in
  plaats van het standaardspoor (vaak een dub, bijv. Italiaans op een Japanse film): `playback.DavyFlixLanguageOrOriginal`,
  haken in `effectiveAudioSelectionWith` (catalogus) en `preferredAudioTrackIndexV3` (start).
- Geen stream in die taal: de volgorde blijft zoals hij was (beste originele release) en de webspeler zoekt
  ondertitels in de audiotaal als het profiel zelf geen ondertiteltaal heeft
  (`web/src/player/utils/davyflixAudioFallbackSubtitle.ts`, via `audioLanguagePreference` van
  `WatchPlaybackChrome` naar `VideoPlayer`); voor Nederlands volgt daarna het AI-vangnet. De Android-apps doen
  hetzelfde.

## AIOStreams-streams starten (DavyFlix-afwijking)

- Zonder AltMount is de native-statuscontrole vóór een start een no-op (`Monitor.RefreshNativeStatus`).
  Vio liet die fout teruggeven, waardoor elke nog niet geprobede AIOStreams-versie met een releasenaam
  eindigde in "The virtual source could not be resolved for playback." Zet dit na een sync terug.
- Een automatische start probeert na een onbruikbare kandidaat (`ErrPinnedCandidateUnavailable`) de
  volgende; alleen een sessiebinding of expliciete keuze stopt (`davyflixPinnedSelection` in
  `internal/api/handlers/davyflix_virtual_start_fallback.go`).
- Een start van een nog niet gecontroleerde stream wacht op de echte controle (probe), hooguit de 13 s van het startbudget
  (`DavyFlixProbeBeforeStart`, `internal/api/handlers/davyflix_probe_before_start.go`). Upstream gokte na 3 s op wat de
  streamlijst zegt, met H.264/AAC als invulling, waardoor de eerste keer Afspelen een transcode werd en de tweede keer direct
  play. Loopt de controle dan nog, dan krijgt de speler een 503 om het opnieuw te proberen. De upstream-tests draaien zonder.
- Moet de gekozen versie worden omgezet omdat het apparaat het beeld niet aankan (bijv. Dolby Vision profiel 5 op een telefoon
  zonder Dolby Vision), dan kiest een automatische start een andere versie met dezelfde resolutie en minstens even goede
  audiotaal die zonder omzetten speelt (een niet gecontroleerde versie zonder taalinfo doet mee, de controle beslist); hooguit 6 versies, 3 tegelijk, en 8 s, anders toch omzetten.
  Elke versie krijgt daarbij haar eigen controle (`davyflixOnlyThisVersion`): upstream staat er één per start toe, die de standaardversie al opmaakt.
  De eerste die speelt start meteen; de controles en leesacties van de andere stoppen dan (`DavyFlixWithAbandon`), zodat ze de film niet afremmen.
  Is de standaardversie Dolby Vision profiel 5, dan zet de server bij het klaarzetten ook zo'n andere versie klaar (`davyflixPrepareDirectVersion`)
  (`internal/api/handlers/davyflix_direct_version.go`, haak na `planStartV3`). Een zelf gekozen versie blijft staan.
  Een andere versie die al gecontroleerd is start direct, zonder hem opnieuw te openen: voor een "afgeronde" release geeft de
  resolver geen sporen meer terug, en dan werd hij onterecht als onleesbaar afgekeurd.
  "Starttijd per titel" toont codec en HDR-soort van wat er speelde, en per andere versie of die speelt en zo niet, waarom.
- De controle van een virtuele stream leest alleen de sporen. De extra scans van upstream (H.264-parametersets, Dolby Vision-RPU)
  lazen elk een stuk van de film, tot 30 en 15 s, en een mislukte scan dwong een transcode af. Hun uitslag wordt nooit bewaard,
  dus alleen de allereerste start had er last van (`ProbeVirtualSource` in `internal/api/router.go`).
- Lege provider-antwoorden worden nooit gecached (resolver `storeCandidateCache` en de handler), en een
  start negeert de failure-backoff van andere listings (`davyflix_listing_failures.go`).
- De versielijst toont alleen wat de provider nu aanbiedt: een geslaagde (niet-lege) listing verwijdert elke opgeslagen
  versie die er niet meer in staat, ook een die eerder speelde, bytes leverde of binnen `candidate_store_hours` valt
  (upstream hield die, waardoor oude Premiumize-REMUX'en na een groottefilter in AIOStreams bleven staan en de standaard
  bleven). Alleen een rij die een sessie nu speelt (gesynct in de laatste 10 minuten via `playback_sessions_sync`) of een open ABS-sessie heeft blijft; een afspeelpoging alleen telt niet, want die blijft 24 uur geldig. Code:
  `internal/scanner/davyflix_virtual_candidate_sweep.go`, haak in `ReplaceVirtualCandidates`, aangezet in
  `internal/api/router.go` (`SetDavyFlixCurrentListingOnly`); de upstream-tests draaien zonder.
- Een al gecontroleerde versie gaat voor een ongecontroleerde, maar nooit voor een afspeelbare versie met een hogere resolutie
  (`internal/catalog/davyflix_prepared_versions.go`, haak in `buildPlaybackInfoWith`). Upstream zette hem altijd bovenaan, waardoor een 720p
  die één keer speelde de standaard werd boven 1080p.
- AIOStreams toont bij een pack "2.03 / 291 GB": eerst het bestand, dan de map. `ParseStreamMetadata` leest het eerste getal.
- De audiotaalvoorkeur houdt de beste originele stream binnen het aantal startpogingen.
- Een start op een gekozen rij (bijv. de standaardversie van de detailpagina) houdt die rij eerst, maar kan hij niet spelen,
  dan probeert de server de uitwijkstreams ook eerst in de voorkeurstaal (`playback_virtual.go`, na de neutrale haak).
- Mislukt een virtuele start toch, dan logt de server `davyflix: virtual playback start found no playable
  stream` met `cause`, `error` en de release.
- Een AIOStreams-afspeel-URL vraagt bij elke GET de debrid-dienst om een link. De stream-relay onthoudt waar een bron
  naartoe stuurde (20 minuten) en stuurt volgende verzoeken (ffprobe, seeks, ondertitels, AI) daar direct heen. Verzoeken die tegelijk binnenkomen wachten op de link van het
  eerste (`davyflixRedirectCache.open`); anders
  haalde één klik de limiet van Real-Debrid en speelde de speler de foutvideo "Too many requests". Een foutvideo van de
  provider (`/static/429.mp4` enz., of een film/aflevering van 4 kB tot 40 MB, ook zonder redirect) weigert de relay, zodat de start een andere
  stream probeert (`internal/remotestream/davyflix_provider_redirects.go`, haken in `proxyWithClient`, `handle` en `register`).
  Een onthouden link die geen eerste byte geeft binnen 12 s, halverwege stilvalt of een leesfout geeft, vergeet de relay
  (`davyflixForgetStalledRedirect`), zodat de volgende poging (na veel terugspoelen, of een nieuwe start) de provider
  opnieuw vraagt in plaats van 20 minuten op een dode link te blijven laden. Ook een client die ophangt na langer dan 3 s
  wachten op bytes van die link telt (de seek-positieprobe van een hervatting geeft na een paar seconden op: "failed to
  resolve remux seek position"); een kijker die een lopende stream sluit (seek, speler dicht) laat de link staan.

## Titels vooraf klaarzetten (DavyFlix-afwijking)

- Doel: starten binnen ongeveer een seconde. De server zoekt de streams, controleert (probe) de standaardversie en opent
  de debrid-link al vóór Afspelen: de eerste 3 kaarten van Verder kijken / Next Up bij elke startschermlezing, de geopende
  titel (bij een serie de volgende aflevering), de kaart waar op TV de focus op rust, en na 3 minuten kijken de volgende
  aflevering. Een titel die al gecontroleerd is, krijgt alleen zijn link opnieuw (1 byte via de relay).
- Bij een geopende titel controleert de server de al bekende versie meteen, naast de zoekopdracht (`prepareStoredVersion`). Eerst zoeken
  en dan pas controleren duurde langer dan iemand op de pagina wacht. "Starttijd per titel" toont hoe ver het klaarzetten was.
- Een titel die nog nooit is opgezocht heeft alleen lege plekken per kwaliteit (`virtual://…` zonder `result=`), en de app blijft die na de
  zoekopdracht melden. Het klaarzetten neemt dan de eerste gevonden stream van die plek (`davyflixListedVersion`); anders controleerde het niets.
- AIOStreams kan streams alleen naar hun kwaliteit noemen ("1080p"). Zo'n naam zonder jaar of aflevering is geen identiteit
  (`davyflixNamesRelease`, `internal/virtuallibrary/releasestate/davyflix_release_name.go`): anders telt elke film van ongeveer dezelfde
  grootte als dezelfde release, en slaat het klaarzetten hem over omdat "hij al gecontroleerd is". Het klaarzetten controleert ook een
  release die al bekend is, als zijn rij nog geen sporen heeft. "Starttijd per titel" toont bij "mislukt" de reden.
- Klaargezet wordt de versie die Afspelen echt opent: die de client meldt (`file_id` in de presence-melding van een
  geopende titel), anders de laatst gespeelde, anders de standaardversie.
- De relay leest daarna ook wat een start als eerste nodig heeft en bewaart het 25 minuten in het geheugen: de eerste 4 MB (vult de kop van
  het bestand die bijna, zoals een lange MP4-index, dan ook 3 MB vanaf het eerste beeld),
  de index aan het eind (Matroska Cues of MP4 moov, hooguit 6 MB) en 4 MB vanaf het hervatpunt (met en zonder de 7 s die de apps
  teruggaan). Zo'n verzoek krijgt antwoord uit het geheugen. Loopt het verder dan het bewaarde stuk, dan vraagt de relay
  het vervolg bij de provider. Gaf die de film in de laatste 10 minuten nog, dan gaat het bewaarde stuk meteen naar de speler;
  anders pas als de provider antwoordt, zodat een geweigerde stream nog door een andere vervangen kan worden
  (`internal/remotestream/davyflix_warm.go`, haken in `proxyWithClient`). Samen hooguit 256 MB, ongeveer 20 titels; elk gelezen
  byte telt bij de provider, dus maak de stukken niet zomaar groter.
- Ook een niet klaargezette start haalt het begin en de index op tijdens de controle, niet erna (`DavyFlixWarmForProbe`, haak in de
  virtuele prober in `internal/api/router.go`): eerst het begin, dan leest ffprobe dat uit het geheugen terwijl de index binnenkomt.
  De laatste 1 MB komt tegelijk met het begin binnen. ffprobe leest via `DavyFlixCheckURL`: die krijgt het begin meteen uit het
  geheugen en wacht op het einde dat al onderweg is, in plaats van beide opnieuw bij de provider te vragen. "Starttijd per titel"
  toont de delen van de controle (link, begin, sporen).
- Sommige bronnen sturen voor het begin de hele film (HTTP 200) en geven verderop wel stukken. Het begin wordt dan bewaard zodra
  het einde bewijst dat stukken werken; anders haalde elk volgend verzoek het opnieuw op.
- Is er niets bewaard (server herstart, of ouder dan 25 minuten), dan leest de relay begin en index bij het eerste verzoek van de
  speler (`DavyFlixWarmOnFirstRead`); de volgende verzoeken komen uit het geheugen, ook een zonder Range
  (zo opent de Android-speler de film na `ParallelRange` nog eens). Een start doet er 4 tot 6 na elkaar, en elk
  kostte 1 tot 3 s bij de provider.
- Een speler die ophangt (bij elke sprong) laat de onthouden link staan. Vergat de relay hem dan, dan kostte elk volgend verzoek
  een nieuwe link.
- Verzin nooit een ETag als de provider er geen geeft. Met een ETag haalt de Android-speler (`ParallelRange`) een film met 4
  verbindingen tegelijk op; weigert de debrid-dienst er een, dan wisselt de server halverwege van stream en blijft de eerste
  start laden (28 december 2026).
- Een stream gaat bewust altijd via de server, nooit met een 302 naar de debrid-dienst (keuze van Davy, 28 december 2026):
  Real-Debrid kan een account blokkeren dat vanaf meer IP-adressen tegelijk kijkt.
- Code: `internal/apiv2/davyflix_prepare.go` (wachtrij en triggers) en `internal/api/handlers/davyflix_prepare.go` (probe
  en link). Bedrading: `home.go`, `catalog_items.go`, `media_candidates.go`, `watch.go`, `davyflix_presence.go`,
  `router.go`. De apps lezen details van kaarten vooruit, dus bij hen telt alleen de presence-melding (`item_id`).
- Een titel die al klaargezet was, kijkt de server bij het openen van de pagina opnieuw na (hooguit elke 5 minuten): is hij door andere
  titels uit het geheugen geduwd, dan leest hij hem weer in; anders kost het 1 byte. Zonder dit startte een aflevering die
  3,5 minuut eerder klaarstond pas na 11 s (30 december 2026).
- Grenzen (nooit de hele bibliotheek): 2 tegelijk en 2 extra voor een geopende titel, 12 in de wachtrij, één keer per titel en profiel per 20 minuten, en per
  account 15 zoekopdrachten ineens, daarna 3 per minuut (5 gereserveerd voor geopende titels); server 40, daarna 12 per minuut.
- `virtual_library.discover_before_playback` staat daarom standaard aan (upstream uit); een migratie zette hem één keer aan.
  Uitzetten (Admin → Streaming, "Prepare titles before playback") stopt alles.
- `GET /watch/{id}` wacht niet meer op een zoekopdracht als de versie al gecontroleerd is (was tot 5 seconden).
- Admin → Insights → Playback, "Starttijd per titel": de laatste starts met titel, afgespeelde versie, de tijd tot het eerste beeld, hoe
  hij speelt (Direct play, Remux, Transcode, met de reden) en per stap
  en, bij direct play, wanneer de speler de film opvroeg en hoe lang elk stuk op antwoord wachtte
  (`internal/davyflixstarts`, in het geheugen; `GET /api/v2/admin/davyflix/start-times`; web `web/src/davyflix/starts/`).
- `scripts/check-fork-invariants.sh` (check 28) bewaakt de bedrading na een sync.

## Kwaliteit verlagen bij bufferen (DavyFlix-afwijking)

- Blijft een video op Auto bufferen, dan kiest de server een andere stream met een lagere bitrate (`lowerBufferedVersion`). Bij
  AIOStreams is dat vaak een andere release. Admin → Playback → Bufferen zet de standaard voor alle profielen
  (`defaults.playback.buffering_quality_mode`); een eigen keuze van een profiel gaat voor. Standaard blijft Automatisch.
- `admin_default` op `playback.buffering_quality_mode` in `contracts/settings/v1/manifest.json` is van ons; zet het na een sync terug
  en draai `make settings-bindings`. Web: `web/src/davyflix/buffering/`. `scripts/check-fork-invariants.sh` (check 34) bewaakt dit.

## Virtuele bibliotheken (DavyFlix-afwijking)

- Roots `virtual://movies` en `virtual://series` (ook `virtual:/…` na `filepath.Clean`) zijn geen
  mappen. De rootcheck (`IsVirtualRootPath`), de scanner (`virtual_roots.go`) en Check Mount
  controleren ze nooit op schijf; een virtuele bibliotheek krijgt alleen een waarschuwing als de
  catalogus-addon (`virtual_library.manifest_url`) uit staat of niet antwoordt.
- Requests voor de virtuele bibliotheek: de virtuele router zegt dat hij seizoenen aankan
  (`RouterFeatures` in `internal/api/requests_wiring.go`), dus een request voor ontbrekende
  seizoenen van een serie die er al staat voegt die afleveringen direct toe. De statusbestanden van
  monitor, Prowlarr en AltMount gaan via `internal/virtuallibrary/statefile` naar een schrijfbare map
  (nooit `./`); `.tmp`-bestanden wijken uit naar `/tmp`. Requests die eerder hierop faalden worden bij
  de eerste reconcile na een start één keer heropend (`internal/requests/davyflix_virtual_retry.go`).
- Een upstream-sync heeft dit al eens weggehaald. `scripts/check-fork-invariants.sh` (check 11)
  vangt dat nu op; houd die bedrading na elke sync intact.

## Aanvraagteksten zonder download (DavyFlix-afwijking)

- Aanvragen gaan naar de virtuele bibliotheek, die niets downloadt: een aanvraag in de wachtrij wacht tot de titel
  thuis te kijken is. `web/src/i18n/davyflixRequestWording.ts` (aangeroepen in `catalog.ts`) vervangt bij het laden
  de download-teksten van `web.requests.*` in het Engels en Nederlands ("Wacht op release", geen
  "downloadautomatisering"). De Android-apps doen hetzelfde in `davyflix/updater-res`.

## Titels blijven staan als een lijst ze laat vallen (DavyFlix-afwijking)

- Valt een virtuele titel uit een collectielijst (MDBList, trending-top-100) of uit een catalogusbron van de monitor,
  dan houdt hij zijn streams: de bestanden die hun laatste claim verliezen krijgen de bron `davyflix:kept`
  (`internal/catalog/davyflix_keep_departed_virtual.go`, haken in `ReplaceItems`/`AcceptPreparedItems` en
  `reconcileVirtualMedia`). Niets ruimt die bron op. Upstream wiste alle streams zonder hervatpunt, waardoor een serie
  halverwege (American Horror Story) niet meer afspeelde. Een ingetrokken request (`request:...`), het verwijderen van
  een collectie of een lid door de admin ruimt nog wel op.
- De upstream-tests in `internal/catalog` draaien met de keep uit; `TestDavyFlixDepartedVirtualTitlesKeepTheirStreamsDB`
  zet hem aan. `scripts/check-fork-invariants.sh` (check 23) bewaakt de bedrading.
- Pluginmanifesten worden via de plugincache gelezen (`loadInstallationManifest`), niet via het opgeslagen
  `install_path`: dat kan nog naar een oude cachemap (`/tmp/silo-plugins`) wijzen.

## Collecties bijwerken (DavyFlix-afwijking)

- Een sync houdt per serie één slot per provider-ID vast, niet per aflevering (`lockKey` in
  `internal/catalog/release_overrides.go`). Upstream nam er een per aflevering tot het einde van de sync, waardoor een
  lijst met veel lange series (Airing Today, Popular TV Shows) de slotentabel van PostgreSQL vulde ("out of shared memory").
- Een film zonder bevestigde digitale release, of waarvan TMDB niet antwoordt, laat niet meer de hele lijst mislukken
  (`ErrMemberReleaseUnconfirmed` in `library_collection_service.go`): stond hij al in de collectie dan blijft hij, anders
  wordt hij overgeslagen, met een waarschuwing. Kan TMDB voor geen enkele titel antwoorden, dan mislukt de sync wel.
- Afleveringen opslaan (`internal/catalog/davyflix_episode_materialize.go`): een re-sync schrijft alleen afleveringen die anders
  zijn, en PostgreSQL maakt het queryplan van de catalogustrigger één keer per serie in plaats van per aflevering. Zonder dat haalde
  Popular TV Shows de limiet van 15 minuten niet en begon elke poging opnieuw.
- "Sync now" loopt los van het verzoek (`internal/api/handlers/davyflix_collection_sync.go`): een lijst met lange series duurt
  langer dan een proxy wacht (Cloudflare: 120 s), en de afgebroken verbinding brak ook de sync af. Na 50 s antwoordt de server
  met status `running` en loopt de sync door (hooguit 15 minuten, 3 tegelijk). Een fout staat in Admin → Logs.
- `scripts/check-fork-invariants.sh` (check 31 en 32) en `TestDavyFlixSeriesCollectionSyncFitsLockTableDB` bewaken dit na een sync.

## Rij Returning Shows (DavyFlix-afwijking)

- De rij toont series die het profiel heeft gekeken en die de status `returning` hebben (`show_status`, dezelfde als het label op
  de poster), met de eerstvolgende uitzending vooraan (`fetchReturningShows` in `internal/sections/fetcher.go`). Upstream toont
  series die de afgelopen 30 dagen een later seizoen kregen, op de datum van toevoegen; een virtuele bibliotheek voegt alle
  seizoenen tegelijk toe, dus daar stonden ook gestopte series tussen. `lookback_days` wordt nog aanvaard maar doet niets.
- De uitleg bij de rij komt uit `web/src/i18n/davyflixRequestWording.ts`. `scripts/check-fork-invariants.sh` (check 33) bewaakt dit.

## Nieuwe afleveringen eerst (DavyFlix-afwijking)

- Met "Show new episodes first" (`ui.next_up_new_releases_first`) telt een virtuele aflevering als nieuw vanaf haar uitzenddatum
  (`internal/catalog/davyflix_nextup_release.go`, haak in `buildListNextUpQuery`). Upstream neemt het moment waarop de aflevering in
  de bibliotheek kwam; een sync voegt oude series in één keer toe, waardoor die boven een net uitgezonden aflevering stonden.
- `scripts/check-fork-invariants.sh` (check 35) en `TestDavyFlixNextUpNewEpisodesFollowAirDateDB` bewaken dit na een sync.

## Meldingen voor nieuwe afleveringen van virtuele series (DavyFlix-afwijking)

- Een virtuele serie koppelt al haar afleveringen aan de bibliotheek, ook die nog niet zijn uitgezonden;
  het afspeelbare `virtual://`-bestand komt pas bij uitzending. In een bibliotheek met een virtuele root
  telt een aflevering daarom pas als beschikbaar met een aanwezig bestand, en "nieuw" (14-dagenvenster)
  rekent vanaf dat bestand (`internal/notifications/davyflix_virtual_availability.go`, haak in
  `RecordAvailabilityForLibrary`). Upstream nam niet-uitgezonden afleveringen al op, waardoor een nieuwe
  aflevering nooit een melding gaf.
- `VirtualAvailabilityLoop` controleert de virtuele bibliotheken elk uur en na elke monitorpass (niet alleen
  bij de nachtelijke scan); de monitor ververst standaard elke 60 minuten.
- `scripts/check-fork-invariants.sh` (check 18) en `TestDavyFlixVirtualEpisodeReleasesFollowPlayableFileDB`
  bewaken dit na een sync.

## Intro overslaan voor virtuele afleveringen (DavyFlix-afwijking)

- TheIntroDB-markers werken ook voor `virtual://`-bestanden. De identiteit van een markerlookup negeert
  bij virtuele bestanden duur, grootte en hash (`virtualMarkerFileIdentity`), want de stream-probe bij
  het starten van het afspelen herschrijft die terwijl de lookup loopt; anders gooide de server het
  antwoord weg. Ontbrekende TMDB/IMDb/TVDB-ID's van een virtuele serie haalt
  `markers.VirtualIDResolver` op via TMDB (find + external_ids, alleen in geheugen); een virtuele
  aflevering telt als TVDB-genummerd, tenzij de serie `tmdb`-nummering heeft.
- `scripts/check-fork-invariants.sh` (check 17) bewaakt dit na een sync.

## Lichte Transcode Nodes (zoals Silo)

- De node-laag is gelijk aan Silo: elke transcode-node is licht. De oude database-node (gedeeld
  geheim, `CatalogPathAuthorizer`, recepten en deny-markers uit Redis) is weg. Admin → Nodes →
  "Sleutel maken" geeft een node een eigen key (`POST /api/v2/admin/nodes/{id}/key`, één keer
  getoond). Een container met `MODE=transcode`, `SILO_CORE_URL` en `SILO_NODE_KEY` start zonder
  PostgreSQL, Redis of `SECRET_KEY` (`cmd/silo/transcode_node.go`, zoals upstream). Een node
  zonder key krijgt geen werk.
- Wij houden onze eigen afspeelengine: de bron-toestemming (grant) voor een start wordt per
  node-URL gemaakt (`nodesource.GrantForNodeURL`). Verliest een node een sessie, dan vraagt hij
  de hoofdserver om recept en grant (`transcodenode/resolve.go`).
- Bronnen: per node "Streamen vanaf de hoofdserver" (`source_access` `core`) of "Eigen
  mediamap" (`local`). Virtuele streams (AIOStreams) gaan altijd via de hoofdserver: de node
  herschrijft de loopback-relay-URL naar `/api/internal/nodes/relay/...`, getekend met zijn key
  (`internal/transcodenode/davyflix_virtual_relay.go`, `internal/nodesource/davyflix_dispatch.go`,
  `internal/remotestream/davyflix_node_access.go`, `internal/api/davyflix_node_routes.go`).
- Progressive remux en themamuziek draaien op de hoofdserver, niet op een node.
- Voorbeeld voor een thuisserver met Intel GPU: `deploy/davyflix/transcode-node.compose.yml`.
  Details en beperkingen: "DavyFlix: light nodes" in `docs/architecture/transcode-nodes.md`.
- `scripts/check-fork-invariants.sh` (check 19) bewaakt de bedrading na een sync.

## Insights (overgenomen van Silo)

- Admin → Monitor → Insights is Silo's Insights (upstream #5269/#5279), gebouwd op onze eigen
  `admin_playback_history` (met samengevoegde plays). Activity is de eerste tab; `/admin/activity`
  verwijst daarheen. Zie "Admin Insights on the fork's history" in
  `docs/architecture/fork-divergence.md`.
- Serverbestanden (`internal/api/handlers/admin_insights*.go`, `internal/apiv2/admin_insights*.go`): vio's versie wint bij een
  sync. De pagina (`web/src/pages/admin-insights/`, `web/src/components/admin/insights/`) heeft vio niet en blijft van ons; houd
  in `insightsHelpers.ts` onze tabs en de widgetperiodes (90 dagen, jaar, alles).
- Teksten die alleen onze pagina's gebruiken en die vio niet (meer) heeft, staan in `web/src/davyflix/locales/<taal>.json`;
  `catalogParts` in `web/vite.config.ts` voegt ze samen met `web/src/locales/` (die van vio gaat voor). Mist er na een sync tekst
  (`scripts/check-web-messages.py`, check 38), haal hem dan uit de vorige `main` en zet hem daar.
- `TestDavyFlixInsightsReadsForkHistoryDB` bewaakt dat Insights onze geschiedenis leest.

## Kijkgeschiedenis: één rij per play (DavyFlix-afwijking)

- Een playback-sessie van hetzelfde profiel en dezelfde titel die start binnen 3 uur na het einde van
  de vorige admin-historyrij wordt in die rij samengevoegd (`admin_playback_history_merges`); een
  onafgemaakte poging onder 30 s zonder play om bij aan te sluiten wordt niet vastgelegd. Code:
  `internal/api/handlers/playback_history_merge.go`, aangeroepen vanuit `historyBatch`.
- Opnieuw kijken (niet samenvoegen) is alleen een sessie na een Completed play die vóór de helft begint. Het beginpunt is
  het grootste van de eerste gemelde positie en het verste gekeken punt min de kijktijd (`playStartPosition`): een speler
  die bij hervatten eerst 0:00 meldt en dan pas naar het hervatpunt springt, telt zo niet als opnieuw kijken.
- Top titles en Most active profiles tellen een voltooiing binnen 3 uur na de vorige van hetzelfde
  profiel en dezelfde titel niet opnieuw (`adminTopActivityPlaysCTE`).
- Of een play Completed is, volgt uit het verste punt dat door kijken bereikt is (`WatchTime.FurthestPosition`), niet alleen
  uit de laatste positie: een film die uit was en daarna opnieuw begon of terugspoelde blijft Completed
  (`internal/api/handlers/davyflix_history_outcome.go`). Doorspoelen naar het einde telt daarbij niet als kijken.
  Migratie `20261229112012` zette oude Partial-rijen met minstens 95% gemeten kijktijd eenmalig op Completed.
- De afspeelmethode van een samengevoegde rij is die van de langste kijksessie (`longerStretch` in `playback_admin_store.go`),
  zodat een afgebroken transcode van een minuut niet het label van een hele film bepaalt.
- De pagina Playback History toont lopende sessies bovenaan, met "Speelt nu" of "Gepauzeerd" (`web/src/davyflix/history/`). Ze staan
  nog niet in de database en tellen niet mee in Completed en Partial; dat gebeurt bij het stoppen.
  Een DavyFlix Live-zender staat er alleen zolang hij speelt, met het label Live (`LiveChannelPill`); opgeslagen wordt hij nooit.
- "Logs bekijken" bij een play filtert op `playback_session_id`. Veel afspeelregels noemen de sessie `session` of (component
  `playback`) `session_id`, en `/api/v2`-verzoeken noemden hem niet, dus een play zonder fouten had geen enkele vindbare regel.
  `internal/opslog/davyflix_playback_session.go` en `internal/apiv2/davyflix_playback_log.go` vullen dat veld. Geslaagde
  voortgangsmeldingen, segmenten en manifesten krijgen het bewust niet: die duwen de rest van de eerste pagina. Het filter toont
  ook de logs van sessies die in de rij zijn samengevoegd (`logstream.DavyFlixPlaySessions`). Bewaakt door check 41.
- `scripts/check-fork-invariants.sh` (check 12) en `TestAdminHistoryMergesPlaysDB` bewaken dit na een sync.

## Bekeken bij het einde (DavyFlix-afwijking)

- Een play telt als bekeken boven het percentage van Admin ("Mark watched at", `playback.watched_threshold`),
  bij de aftitelingsmarker van het bestand (TheIntroDB, hoofdstukken, eigen detectie; alleen een marker in de
  tweede helft telt), of zonder marker als er minder dan de eindstaart over is: 15% van de duur, minstens 2 en
  hoogstens 10 minuten (22 min: 3,3 min; 45 min: 6,75 min; vanaf ~67 min: 10 min). Onder 4 minuten geen staart.
- Heeft het bestand nog geen duur (een AIOStreams-rij die stopte vóór de probe, "of 0m"), dan meet de server
  tegen de runtime van de aflevering of titel (`progressDurationSeconds` in
  `internal/api/handlers/davyflix_watched_duration.go`); migratie `20261209080000_davyflix_watched_without_duration.sql`
  vulde die duur ook aan voor bestaande plays.
- Eén regel: `userstore.IsWatchedPosition` (`internal/userstore/davyflix_watched_rule.go`); de native
  afspeelpaden geven `CreditsStart` mee via `ProgressThresholds.WithCredits`.
- De migratie `20261209070000_davyflix_watched_near_end.sql` paste de regel eenmalig toe op bestaande
  admin-geschiedenis, de bijbehorende kijkgeschiedenis en hervatpunten, met hun oude datum: trackers krijgen
  ze als geschiedenis op de dag van kijken, niet als nieuwe scrobble.
- Minimum voor Continue Watching ("Show in Continue Watching after", standaard 5%): `ResolveProgressState` slaat eronder niets
  op. Een tracker als Simkl kreeg zo'n korte start wel als scrobble en gaf hem bij de voortgangsimport terug, dus de import
  (`ImportProgress` in `internal/watchsync/service.go`) en de rij zelf (`collectContinueProgressItems` in
  `internal/sections/fetcher.go`) passen het minimum ook toe (`ProgressThresholds.BelowMinResume`).
- `scripts/check-fork-invariants.sh` (check 21) bewaakt dit na een sync.

## Sync naar Simkl en andere trackers (DavyFlix-afwijking)

- Alles wat in DavyFlix Watched is, gaat naar elke gekoppelde tracker (Simkl en de andere
  watch-sync-plugins). Code: `internal/watchsync/davyflix_watched_catchup.go` en
  `internal/watchstate/davyflix_watched_backfill.go`.
- Elke voltooiing (afspelen, Mark as watched, Jellyfin-clients, ook op een item dat al Watched was)
  gaat direct naar de trackers via de completion observers (`watchstate.CompletionObservers` in
  `cmd/silo/main.go`). Een play die de scrobble al levert en een play die van die tracker zelf kwam,
  gaan niet nog eens.
- Inhaalslag vóór elke export: een item dat Watched is zonder play in de geschiedenis (bijv. voltooid
  via een voortgangsmelding) krijgt er een; een play zonder provider-ID's krijgt die van de catalogus.
- Wachtrij: na vijf mislukte pogingen wordt een export dagelijks opnieuw geprobeerd in plaats van
  opgegeven; `not_found`/`failed` met een nieuwe provider-sleutel begint opnieuw.
- `scripts/check-fork-invariants.sh` (check 16) en `TestDavyFlixHistoryExportRetryQueueDB` bewaken dit.

## DavyFlix Wrapped (overgenomen van Silo)

- Jaaroverzicht per profiel (Silo Wrapped, upstream #7124) in de web-UI: knop bij Geschiedenis en één keer per
  jaar een uitnodiging op Home (17 december t/m 16 januari). Admin → Insights heeft "Server Wrapped" over alle profielen.
  De deelbare afbeelding bevat geen namen, titels of datums.
- De Android-apps (telefoon en TV) tonen dezelfde scènes en delen de uitnodiging: `davyflix/kotlin/eu/dragowing/davyflix/wrapped/`
  in DragoWing/DavyFlix-Android. Wijzig je de API of `wrappedStyle.ts`, werk dan ook de app bij.
- Upstream-bestanden: `internal/api/handlers/wrapped*.go`, `internal/apiv2/wrapped.go`, `web/src/components/wrapped/`,
  `web/src/pages/admin-insights/ServerWrapped*.tsx`; API en regels in `docs/history-api.md`. Bij een sync wint upstream,
  behalve de punten hieronder.
- Eigen aanpassingen: ons icoon en de bestandsnaam `davyflix-wrapped-<jaar>.png` (`WrappedStory.tsx`, `wrappedCard.ts`);
  geen `Origins`/granted apps (bestaan hier niet); een voltooide film telt als opnieuw gekeken ook als zijn virtuele versie
  uit de catalogus is; een sessie wordt nooit samengevoegd in een play die het profiel uit Geschiedenis verwijderde
  (`playback_history_merge.go`). De teksten (`web.wrapped.*`) staan in `web/src/locales/`; `rebrand.ts` maakt er DavyFlix van.
- `scripts/check-fork-invariants.sh` (check 29) bewaakt dit na een sync.

## Watch Companion (overgenomen van Silo)

- Hulp bij het kijken in de web-UI: "Catch me up" op de titelpagina (in het menu Meer, of als regel onder de knoppen na 3 dagen
  weg) en de knop Watch Companion in de speler met "Previously on" / "Last season", "So far" bij pauze, de laatste regels
  ("Just said") en Ask. Admin noemt het Understory. Uitleg: `docs/architecture/watch-companion.md` en `dialogue-transcripts.md`.
- Standaard uit. Aanzetten: Admin → AI Services → Understory (`understory.enabled`, zonder herstart). Samenvattingen en Ask vragen
  ook een tekstprovider en de schakelaar in de instellingen van elke bibliotheek; dan gaat ondertiteltekst naar die provider.
  "Just said" gebruikt geen AI. Vragen en antwoorden worden nooit bewaard, samenvattingen wel (één keer betalen).
- AIOStreams-streams (`internal/dialogue/davyflix_virtual.go`): de server leest alleen de ondertitelregels uit de stream via de
  relay, ongeveer 1% van het bestand, want elk byte telt bij de provider. Een virtuele rij herken je aan zijn releasenaam, niet aan
  grootte, hash of duur (die herschrijft de probe). Zonder probe zijn er geen sporen bekend; dan telt alleen een gedownloade
  ondertitel, of de beschrijving van de aflevering.
- Is van een eerdere aflevering geen ondertitel bekend (nooit gecontroleerd, of de rij is weg na een nieuwe zoekopdracht) of leest de
  stream niet, dan haalt de server een Engelse ondertitel bij de ondertitelproviders, alleen als tekst voor de samenvatting: er komt geen
  spoor bij en er loopt geen synchronisatie (`internal/dialogue/davyflix_online.go`, `internal/api/handlers/davyflix_dialogue_online.go`).
  Zonder dit herschreef "Catch me up" alleen de afleveringsbeschrijvingen. De tijden kunnen van een andere release zijn, dus "So far",
  "Just said" en de spelende aflevering gebruiken hem nooit. Is er echt niets, dan zegt de voettekst dat het om beschrijvingen gaat.
- Engelse PGS-beeldondertitels leest Tesseract (`tesseract-ocr` in `Dockerfile` en `Dockerfile.dev`).
- De Android-apps (telefoon en TV) hebben alles behalve Ask, dat er ook bij Silo alleen op de website is; zie "Watch Companion" in
  CLAUDE.md van DragoWing/DavyFlix-Android. Wijzig je de API, werk dan ook de app bij.
- `scripts/check-fork-invariants.sh` (check 36) bewaakt dit na een sync.

## Tip voor jou (DavyFlix-afwijking)

- Een profiel stuurt een film of serie met een berichtje (hooguit 200 tekens) naar een ander profiel. Die krijgt een melding
  (`davyflix.tip`) en bovenaan Home een rij "Getipt door Davy"; op de titelpagina staat het berichtje met een kruisje om de tip weg te
  halen. Een seizoen of aflevering gaat als de serie. Een tip staat 90 dagen in de rij, tot de titel bekeken of de tip weggehaald is.
- Wie wie mag tippen: altijd de profielen van het eigen account; andere accounts alleen met de schakelaar in Admin → Algemeen
  (`access.davyflix_tips_between_accounts`, standaard uit, want dan zien profielen elkaars namen). Kinderprofielen van een ander
  account doen nooit mee. Een beheerder mag iedereen tippen. Een titel die de ontvanger niet kan openen, gaat niet door (`skipped`).
- Code: `internal/davyflixtips/`, `internal/notifications/davyflix_tip.go`, `internal/sections/davyflix_tips.go`,
  `internal/api/handlers/davyflix_tips.go`, `internal/apiv2/davyflix_tips.go` (`/api/v2/davyflix/tips`), tabel `davyflix_tips`;
  web `web/src/davyflix/tips/`. De Android-apps gebruiken dezelfde API (`davyflix/.../tips/` in DragoWing/DavyFlix-Android).
- `scripts/check-fork-invariants.sh` (check 39) bewaakt de bedrading na een sync.

## Bioscoopstand met Home Assistant (DavyFlix-afwijking)

- Admin → Afspelen → Bioscoopstand: een webhook-adres van Home Assistant en de schermen die meedoen. De server meldt `play`, `pause`,
  `credits` en `stop` (`internal/davyflixcinema/`); de lampen regelt de blueprint in `deploy/davyflix/home-assistant/`. Geen
  gekozen scherm betekent geen meldingen.
- Het webhook-adres werkt als wachtwoord: versleuteld opgeslagen (`davyflix_cinema.webhook_url`), nooit in logs of foutmeldingen.
  De server volgt geen redirects en accepteert alleen een adres dat op `/api/webhook/<id>` eindigt.
- `credits` komt alleen van een aftitelingsmarker in de tweede helft; zonder marker volgt `stop`. `stop` wacht 8 seconden, zodat de
  lampen tussen twee afleveringen niet aanspringen. De loop draait alleen op de hoofdserver, niet op de testserver.
- `scripts/check-fork-invariants.sh` (check 40) bewaakt de bedrading na een sync.

## Live sessie-overzicht in Admin (DavyFlix-afwijking)

- Now Playing (dashboard) en Live Activity (Insights) laten de afspeeltijd en de voortgangsbalk van elke spelende
  sessie per seconde doorlopen en staan stil bij pauze (`web/src/pages/davyflixLiveSessions.ts`,
  `useLiveAdminSessions`): tussen twee syncs rekent de web-UI door vanaf de laatste positie, hoogstens 30 s.
  Zolang er iets speelt leest de web-UI `/admin/sessions` ook elke 5 s opnieuw.
- De reconciler zet de lokale sessies elke 3 s in `playback_sessions_sync` (upstream 15 s,
  `internal/worker/davyflix_live_sessions.go`); een wijziging van alleen positie of `updated_at` maakt de
  admin-aggregaten hoogstens elke 15 s ongeldig. Pauze/hervatten (upstream) en seek
  (`internal/api/handlers/davyflix_live_progress.go`) synchroniseren direct.
- Clients sturen voortgang elke 3 s en direct bij play/pauze/seek: web `useWatchProgress.ts`, Android en TV in
  DragoWing/DavyFlix-Android (`PlaybackSessionLifecycle`).
- Een titel op een DavyFlix Live-zender krijgt het label Live (`davyflix_live` op `/admin/sessions`, `LiveChannelPill`) in Now Playing, Live Activity en Playback History, ook in
  "Starttijd per titel". Die lijst toont bij een geweigerde start ook de reden ("Niet gestart: ...").
- Meldt een speler zich een minuut of langer niet, dan toont zijn kaart "Al N min geen signaal" (`SilentPlayerNote`). Een speler
  meldt zich ook tijdens pauze elke paar seconden, dus Paused zonder die melding is een echte pauze.
- Na een herstart van de server blijft een sessie 5 minuten open, zodat een kijker verder kan. Het overzicht toont zo'n
  spelende sessie nog maar een minuut na het laatste teken (`internal/api/handlers/davyflix_live_leftovers.go`).
- Series: `/admin/sessions` geeft `series_name`/`episode_name`; `web/src/api/v2/adminSessions.ts` zet ze om naar
  `series_title` en `media_title`, zodat kaart en detailvenster "American Horror Story" met "S01A03 · Murder House"
  tonen.
- Appnaam: de web-UI stuurt `X-Silo-Client: DavyFlix Web`, de Android-apps "DavyFlix Android (TV)". Het overzicht
  toont een "Silo …"/"Vio …"-naam van oudere apps als "DavyFlix …", laat het kanaal "sideload" weg en toont bij
  DavyFlix Web het buildnummer van de server als versie (`internal/api/handlers/davyflix_client_label.go`). De
  opgeslagen client-identiteit blijft ongewijzigd.

## Live online- en bladerstatus (DavyFlix-afwijking)

- Admin → Users en de widget Gebruikers op het dashboard tonen per account een groene Online-stip met app,
  apparaat, profiel en wat de kijker nu doet ("Op het startscherm", "Bekijkt details van: …", "Zoekt naar: …",
  "Kijkt nu: American Horror Story S01E03"), of "Laatst gezien … geleden". De web-UI leest
  `GET /api/v2/admin/davyflix/presence` elke 5 s (`web/src/davyflix/presence/adminPresence.ts`,
  `UserPresenceCell.tsx`).
- Clients sturen `PUT /api/v2/davyflix/presence` (activity, label, titel) elke 15 s zolang ze open zijn en bij elke
  schermwissel; `DELETE` als de app naar de achtergrond gaat of het tabblad sluit. Online = heartbeat binnen 45 s.
  App en apparaat komen uit de body of de `X-Silo-Client`/`X-Silo-Device-*`-headers. Een "bekijken als"-sessie telt niet.
- Server: `internal/davyflixpresence` (in het geheugen, per account + apparaat, 30 dagen bewaard; na een herstart
  meldt elke open client zich binnen 15 s opnieuw en valt "laatst gezien" terug op `last_active_at`) en
  `internal/apiv2/davyflix_presence.go`.
- Web: `DavyFlixPresenceSync` (App.tsx) leidt de status af van de route en de paginatitel (`presenceStatus.ts`); de
  speler (`VideoPlayer.tsx`) en de Live TV-speler melden zelf wat er speelt (`useReportWatching`). Een verborgen
  tabblad stopt met melden, behalve als er video speelt.
- Android en TV: `davyflix/kotlin/eu/dragowing/davyflix/presence/DavyFlixPresence.kt` in DragoWing/DavyFlix-Android.
- `scripts/check-fork-invariants.sh` (check 24) bewaakt de bedrading na een sync.

## Foutrapporten van de apps (DavyFlix-afwijking)

- De Android-apps sturen foutrapporten alleen naar deze server, nooit naar Silo Diagnostics. Daarom staat
  `diagnostics.uploads_enabled` standaard aan (upstream uit, `internal/diagnostics/settings.go`); migratie
  `20261222183000_davyflix_enable_diagnostics_uploads.sql` zette hem één keer aan op bestaande servers. Bekijken en
  uitzetten: Admin → Diagnostics. Opslag: private S3-bucket, anders de lokale blob-store; 30 dagen bewaard.
- `scripts/check-fork-invariants.sh` (check 25) bewaakt dit na een sync.

## DavyFlix Control (DavyFlix-afwijking)

- Verder kijken op een ander scherm, op meer schermen tegelijk, en alles op afstand bedienen. De server is een port van
  Silo Control (Silo-Server/silo-server #6550, #6829, #6906): `internal/playback/remote/`,
  `internal/apiv2/playback_remote.go` en `POST /api/v2/playback/remote/{sync,operations,responses}`. Protocol voor
  clients: `docs/playback-api.md` → "Remote devices". Elk profiel heeft zijn eigen apparatenlijst.
- Apparaten melden zich met een long-poll (`sync`, hooguit 15 s); PostgreSQL bewaart de stand
  (`playback_remote_profiles`), Redis pub/sub wekt wachtende verzoeken. Zonder Redis is de functie uit.
- Eigen toevoegingen, niet in Silo: de actie `tune` met `controls` in de melding (volume, dempen, snelheid, kwaliteit,
  audio, ondertitels van één scherm; `davyflix_tuning.go`; Silo doet dit alleen via SiloCast op het thuisnetwerk),
  het platform `web`, en een overdracht van een `virtual://`-stream die op een andere release van dezelfde titel mag
  starten (`davyflix_virtual.go`).
- Een afspeelpoging moet `LoginSessionID` bewaren (`playback_v3.go`): daarmee vindt de server de speler van een
  apparaat. Zonder die regel geeft elke `sync` tijdens het afspelen 409.
- `controls` die gelijk blijven mogen `Revision` niet verhogen, anders wekken alle schermen elkaar eindeloos.
- Web (Silo heeft hier geen scherm voor, dus eigen ontwerp): `web/src/davyflix/control/`. `controlClient.ts` (verbinding,
  opdrachten uitvoeren, gelijk blijven lopen met de groep), `usePlayerControl.ts` (koppelt de speler),
  `ControlPanel.tsx`, `RemoteScreen.tsx`, teksten NL/EN in `messages.ts`. Bedrading: `App.tsx`, knop in `Layout.tsx`
  (telefoon) en `AppSidebar.tsx`, `VideoPlayer.tsx` (knop Apparaten, `usePlayerControl`, `askGroup` bij pauze en
  spoelen), `WatchPage.tsx` en `usePlaybackSession.ts` (start van een ander scherm).
- `scripts/check-fork-invariants.sh` (check 26) bewaakt de bedrading na een sync.

## Echte seizoensnamen (DavyFlix-afwijking)

- Een echte seizoensnaam (American Horror Story: "Murder House", "Asylum") wint altijd van een genummerde
  vervanger ("Season 1", "Seizoen 1"): tussen providers, tegen de opgeslagen rij en de vertaalde rijen, ook
  bij een fill-empty refresh. Een vervanger overschrijft nooit een echte naam. Met een vaste afleveringsvolgorde
  krijgen de seizoenen van de structuurprovider (vaak TVDB) de namen van TMDB als de afleveringen hetzelfde
  seizoen aanwijzen. Geeft TMDB in nl-NL alleen "Seizoen 1", dan haalt de taal-fallback de Engelse naam op.
  Een bewust gezette titel (absolute layout, gearrangeerde seizoenen) blijft staan.
- Code: `internal/metadata/davyflix_season_titles.go` en `titleutil.IsNumberedSeasonTitle`; bedrading in
  `MergeSeasonResult`, `mergeSeriesStructure`, `language_fallback.go`, `accumulateSeasonResults` en
  `applySeasonLocalization`. `scripts/check-fork-invariants.sh` (check 20) bewaakt dit na een sync.
- De eenmalige verversing van seizoensnamen staat in de standaardband (prioriteit 100), zodat nieuwe titels
  (poster, samenvatting, ratings; band 150) er niet achter wachten.

## Silo FFmpeg (zoals Silo)

- De image gebruikt Silo FFmpeg (`/opt/silo-ffmpeg`, vaste release met SHA-256 in `Dockerfile` en
  `Dockerfile.dev`) in plaats van `jellyfin-ffmpeg8`. `/usr/lib/jellyfin-ffmpeg/ffmpeg` en `ffprobe`
  wijzen ernaar, zodat een opgeslagen oud FFmpeg-pad (hoofdserver of transcode-node) blijft werken.
- De probe kiest eerst de Silo-filters (`silo_tonemap`, `_opencl`, `_cuda`, `_vt`): HDR tone mapping
  en verkleinen in één stap; de Jellyfin-filters blijven de terugval. Tekstondertitels worden op
  NVIDIA en Apple op de GPU ingebrand (`silo_subtitles_cuda`/`_vt`); Intel QSV/VAAPI houdt libass.
- De code is sinds de sync van 12 december 2026 de port van kipsilabs/vio (`internal/tonemap`,
  `internal/mediasample`, `internal/playback/transcode.go`/`gpudetect.go`); onze eigen eerdere port is
  vervangen. Eigen toevoegingen: de jellyfin-ffmpeg-links in `Dockerfile` en `PlaybackSessionID`/`MediaFileID`
  in de node-startaanvraag. Details: "Silo FFmpeg" in `docs/architecture/fork-divergence.md`.
  Nieuwe Silo FFmpeg-versie: werk `SILO_FFMPEG_VERSION` en beide SHA-256's bij (zelfde waarden als
  upstream).

## Thema's per profiel (DavyFlix-afwijking)

- Elk profiel kiest een donker kleurthema: `emerald` (DavyFlix Emerald, standaard), `midnight-blue`,
  `crimson-cinema`, `royal-amethyst`, `amber-gold` of `rose-pink`. Opgeslagen als settings-key `ui.davyflix_theme`
  (profielscope) in `contracts/settings/v1/manifest.json`, met de gegenereerde bindings
  (`make settings-bindings`: `internal/settingskeys/keys.go`, `web/src/lib/settingsContract.ts`). De key
  staat in revisie 30 zonder revisieverhoging, zodat een nieuwe upstream-revisie gewoon samenvoegt; houd de
  definitie na een sync in het manifest en draai de bindings opnieuw.
- Web: `web/src/davyflix/theme/` (`themes.ts`, `davyflix-themes.css` met de tokens per thema en de
  layout-verfijning: hero-verloop, kaartrand en gloed in de accentkleur, glas, voortgangsbalk;
  `DavyFlixThemeSync` en `useDavyFlixTheme`; `ThemePicker` bovenaan Instellingen → Interface). Bedrading:
  één regel in `App.tsx`, de css-import in `main.tsx`, `data-davyflix-theme` in `index.html` en
  `src/themeBoot.js` (warme start uit localStorage), en de picker in `InterfaceSettings.tsx`. Het
  profielthema gaat voor op de accentkleur van Admin → Branding. De videospeler blijft zwart.
- De Android-apps (DragoWing/DavyFlix-Android) lezen en schrijven dezelfde key; houd de kleuren gelijk.

## Genre op de poster (DavyFlix-afwijking)

- Elke poster toont het eerste genre van de titel als label, naast de labels van Silo (1080p, HDR, audio). Badge-id `genre`, standaard
  aan en rechtsonder. Admin → Settings → Appearance zet hem voor iedereen uit of op een andere plek, Instellingen → Interface per profiel.
- Web: `web/src/davyflix/overlays/genreBadge.ts`, bedraad in `web/src/lib/overlays/` (`types.ts`, `extractors.ts`, `registry/index.ts`).
  Server: het id staat in `contracts/settings/v1/schemas/card-overlays.json` en in `cardOverlayIDs` (`internal/settingsmigrate/plan.go`),
  zonder revisieverhoging; ontbreekt het daar na een sync, dan weigert de server elke wijziging van de labels.
- In de stijl Band laat Silo weg wat niet op de regel past. Het genre komt dan op een eigen regel, boven de onderste of onder de
  bovenste strook (`web/src/davyflix/overlays/genreOwnLine.ts`, haak in `BandMarks`; Android `BandStrip` in `CardOverlays.kt`).
- Badgestijl "Kleur" (preset `color`, te kiezen in Appearance): gekleurde badges onder elkaar, elk genre met een eigen kleur en icoon
  (`colorBadges.ts` en `genreStyle.ts` in dezelfde map; de genretabel kent de Engelse en Nederlandse namen). Op een poster passen er
  vier per hoek; op een brede kaart staan ze naast elkaar (`WideColorBadges.tsx`). Het preset-id staat ook in `card-overlays.json`.
  Android: `DavyFlixColorBadges.kt`, zelfde kleuren en iconen.
- Nog twee eigen stijlen in hetzelfde bestand: "Glas" (`glass`, donkere badge met een gekleurd vlak achter het icoon) en "Strak wit"
  (`clean`, badges van één breedte; op een poster staat het genre in kleur onderaan, `CleanPoster.tsx`, Android `CleanBottom`).
  Een zelf gekozen tekstkleur geldt in deze drie stijlen alleen op een badge waar hij leesbaar is (contrast 3 of meer).
- De Android-apps tekenen hetzelfde label (`OverlayRegistry.kt` in DragoWing/DavyFlix-Android); wijzig ze samen.
- `scripts/check-fork-invariants.sh` (check 42) bewaakt dit na een sync.

## Label "Niet beschikbaar" (DavyFlix-afwijking)

- Een titel waarvan geen enkele bron een stream heeft, krijgt op website, telefoon en TV het label "Niet beschikbaar" op de poster en een
  regel op de titelpagina. De andere kwaliteitslabels vallen dan weg. Badge-id `davyflix_unavailable`, standaard linksboven, uit te zetten in
  Appearance. Server: `overlay_summary.davyflix_unavailable` (`davyflixOverlayOf`, `internal/apiv2/davyflix_streams.go`).
- Streams zijn pas bekend na een zoekopdracht, en de hele bibliotheek doorzoeken mag niet. Een titel komt daarom pas aan de beurt als iemand
  hem opende (of de server hem klaarzette) en de zoekopdracht niets gaf. Nooit geopend = geen label.
- Een mislukte of onduidelijke zoekopdracht (time-out, foutregel van AIOStreams) telt nooit als "geen streams"
  (`internal/virtuallibrary/resolver/davyflix_stream_answers.go`). De hoofdserver zoekt minstens 10 minuten later nog eens, en controleert
  zo nodig eerst met een andere titel of de provider werkt. Pas dan komt het label. Een serie krijgt het na 3 lege uitgezonden afleveringen
  (of alle, als er minder zijn) zonder dat er ergens een stream is.
- Daarna zoekt de server opnieuw: eerst elke 6 uur, na 2 dagen dagelijks, na 2 weken wekelijks, hooguit één zoekopdracht per minuut. Elke
  zoekopdracht met streams, ook die van een kijker, haalt het label meteen weg. Een titel met een opgeslagen stream of bestand krijgt het nooit.
- Code: `internal/davyflixstreams/` (tabel `davyflix_stream_checks`), web `web/src/davyflix/overlays/unavailable.ts` en `UnavailableNote.tsx`.
  Android: `DavyFlixUnavailable.kt` in DragoWing/DavyFlix-Android; wijzig de teksten samen. Staat "Prepare titles before playback" uit, dan
  zoekt de server niet zelf en komt er geen nieuw label bij.
- `scripts/check-fork-invariants.sh` (check 43) en `TestDavyFlixTitlesWithoutStreamsDB` bewaken dit na een sync.

## Avatars: iedereen heeft er een (DavyFlix-afwijking)

- Een profiel zonder eigen avatar krijgt vanzelf een van de 48 ingebouwde (`internal/profileavatar/davyflix_presets.go`,
  `WithDavyFlixDefaults`). Dat wordt bij het lezen berekend uit het profiel-ID en nergens opgeslagen: een gekozen of geüploade
  avatar wint altijd, en wie die weghaalt krijgt de ingebouwde terug. Binnen een account krijgen geen twee profielen dezelfde.
- De afbeeldingen (`web/public/profile-avatars/farm-davyflix-*.png`) tekent `web/scripts/generate-davyflix-avatars.mjs`. De id's
  beginnen met `farm-` en zijn PNG, want alleen dat tonen en kiezen de Android-apps. Zet een nieuwe avatar in het script, in
  `davyflix_presets.go` en in `web/src/davyflix/avatars/presets.ts`. Teken eigen figuren per genre, nooit een kopie van een bestaand film- of seriepersonage.
- `GET /api/v2/profiles/avatar-catalog` en `farm_avatars_supported` in de profielenlijst zetten de kiezer in de apps aan (zelfde
  vorm als Silo's boerderij-avatars).
- Elk profiel kiest of uploadt zijn eigen avatar: website "Avatar kiezen" in het profielmenu, dat Instellingen → Navigatie en kaarten opent (`web/src/davyflix/avatars/AvatarPicker.tsx`, bovenaan),
  apps "Avatar kiezen". De profieleditor blijft van het hoofdprofiel.
- Personage als avatar (website, `ScenePicker.tsx` en `CropDialog.tsx`): kies een populaire of gezochte titel, een beeld dat de server
  al heeft (poster, achtergrond, seizoen, aflevering) en zoom in op het gezicht. De uitsnede gaat als gewone upload naar de server,
  dus alle apps tonen hem. Zet zulke beelden nooit zelf in de repository: die is openbaar en er zitten rechten op.
- Naast de ingebouwde set blijven Bottts Neutral en Fun Emoji (DiceBear) te kiezen, op verzoek van Davy: `OFFERED_AVATAR_STYLES` in
  `presets.ts` voor de website, `DavyFlixGeneratedStyles` in `davyflix_presets.go` voor de apps. Ze zijn nooit de automatische avatar.
  Een profiel met een andere oude DiceBear- of genummerde avatar houdt die.
- Een account heeft zelf geen avatar: Admin (Users, accountpagina, dashboard, apparaten) toont die van het hoofdprofiel, of van het
  profiel dat kijkt (`web/src/davyflix/avatars/AccountAvatar.tsx`). De letter blijft alleen de terugval.
- `scripts/check-fork-invariants.sh` (check 37) bewaakt de bedrading na een sync.

## Feestdag-thema's (DavyFlix-afwijking)

- Admin → Uiterlijk → Kleuren → "Feestdag-thema's" (serverinstelling `branding.davyflix_holiday_theme`):
  `auto` (standaard, op datum), `off`, of `christmas` / `new-year` / `valentine` / `easter` / `halloween` om er een nu te forceren.
  Vensters (inclusief): Halloween 25 okt t/m 1 nov, Kerst 6 t/m 27 dec, Oud & Nieuw 28 dec t/m 2 jan,
  Valentijnsdag 7 t/m 14 feb, Pasen van Palmzondag t/m tweede paasdag (elk jaar berekend, dezelfde formule in Go,
  `holidays.ts`, `themeBoot.js` en de app).
  Een actief feestdag-thema vervangt het profielthema van iedereen; daarna geldt weer `ui.davyflix_theme`.
- Server: `internal/branding/davyflix_holiday.go` (modi, vensters, `ActiveHoliday`) en het publieke
  `GET /api/v2/davyflix/holiday-theme` (`internal/apiv2/davyflix_holiday.go`, ook vóór het inloggen) en het
  veld `davyflix_holiday_mode` op `GET /api/v2/theme/branding` (de web-UI leest dat, geen extra verzoek bij het opstarten).
  Bedrading: default en validatie in `internal/config/admin_settings.go`, backup-klasse in
  `internal/backup/restore_settings.go`, registratie in `internal/apiv2/document.go`.
- Web: `web/src/davyflix/theme/holidays.ts`, `DavyFlixHolidaySync` (App.tsx; datum van de kijker),
  `HolidayEffects` (zesarmige sneeuwvlokjes; gouden sterren die op hun plek twinkelen (alleen sneeuw valt); kloppende hartjes tussen omhoog zwevende hartjes; wiegende paaseitjes boven hoppende konijntjes; overvliegende vleermuisjes met kleine opstijgende vleermuisjes; nergens stipjes: alleen transform/opacity,
  `pointer-events: none`, niet op `/watch`, `/live-tv`, fullscreen of bij reduced motion),
  `HolidayThemeAdminField` (in `AppearanceSettings.tsx`), kleuren in `davyflix-themes.css`
  (`data-davyflix-holiday`), warme start in `themeBoot.js`.
- Feestdag-animaties per apparaat (`web/src/davyflix/theme/holidayMotion.ts`, localStorage, keuze onder de
  themakaarten in Instellingen → Interface): `full`, `light` of `off`; de kleuren blijven altijd. Standaard `light`
  in tv-browsers en op zwakke apparaten (`deviceMemory` ≤ 2 of ≤ 2 cores), anders `full`. `full` blijft bewegen
  tijdens het scrollen. `light`: per feestdag dezelfde figuurtjes, minder en zonder gloed of draaien (12 vallende sneeuwvlokjes, 12 twinkelende sterren, 12 zwevende hartjes, 12 paaseitjes of 12 opstijgende vleermuisjes), gepauzeerd tijdens scrollen of toetsen (`data-paused`) en
  zolang er een dialoog open is. Zelfde modi als de Android-apps (`DavyFlixHolidayMotion`).
- De Android-apps lezen hetzelfde endpoint; houd vensters en kleuren gelijk.

## Android-apps downloaden (DavyFlix-afwijking)

- De webapp verwijst niet naar Silo in de Google Play Store maar naar de eigen APK's uit de GitHub-releases van
  DragoWing/DavyFlix-Android. `internal/davyflixapps` leest `releases/latest` (10 minuten cache, bij een fout het
  laatste goede antwoord) en kiest per app `DavyFlix-<phone|tv>-<versie>.apk`, anders `DavyFlix-<phone|tv>.apk`.
- Korte routes op de hoofdlistener (`cmd/silo/root_handler.go`): `/app` en `/download/phone` (telefoon), `/tv` en
  `/download/tv` (Android TV). Ze sturen met een 302 naar de nieuwste APK, dus `<server>/tv` werkt ook in de
  Downloader-app. Kan GitHub niet gelezen worden, dan gaan ze naar `releases/latest/download/DavyFlix-<app>.apk`.
  Geen serveradres in de code: de web-UI toont de routes op de host waarop hij geopend is.
- `GET /api/v2/davyflix/apps` (publiek, `internal/apiv2/davyflix_apps.go`): versie, grootte en de optionele
  Downloader-code en korte link uit Admin → Algemeen → DavyFlix-apps (`branding.davyflix_downloader_code`,
  `branding.davyflix_tv_short_url`, `internal/config/davyflix_apps_settings.go`).
- Web: `web/src/davyflix/apps/` (twee downloadkaarten met Downloader-instructie en QR-code). Plekken: de tourstap
  "apps" (`TourHost`), `HouseholdSetup` en het account-aangemaakt-scherm van `InviteClaim`, de pagina `/apps` via
  "Apps downloaden" in het gebruikersmenu (`AppSidebar`) en de publieke pagina `/download`. Gemarkeerd met
  `// DavyFlix`. De tourstap in `internal/onboarding/steps.go` heeft geen Play Store-link meer.

## Upstream bijhouden

- Open nooit een pull request naar kipsilabs/vio (of Silo-Server); push en PR alleen naar
  DragoWing/DavyFlix.
- Sync met kipsilabs/vio via GitHub "Sync fork" of een merge commit; nooit rebasen.
- Conflict op een van de bestanden hierboven: houd de DavyFlix-waarde en neem de rest
  van upstream over. Bij de PNG/ICO-bestanden houd je gewoon onze versie.
- Zoek na een sync op nieuwe zichtbare "Vio"/"Silo"-defaults:
  `git diff <oude-main>..HEAD | grep -E '^\+.*"(Vio|Silo)"'`.
- Verandert een default, werk dan ook de tests en fixtures bij die hem vastleggen
  (`make apiv2-fixtures` voor `contracts/api/v2/fixtures/`).

## CI-controles (DavyFlix-afwijking)

- `ci.yml` draait de workflow en regels (`go-checks.mk`) van `Silo-Server/silo-server@main`, niet onze kopie. Die regels
  staan niet toe dat een test in `cmd/silo` zelf `go` start; de test-plugin wordt daarom gebouwd door
  `internal/plugins/residentplugintest`. Zet dat na een sync niet terug in de test.
- Die workflow roept namen aan die upstream heeft: `make verify-darwin-node` (`scripts/ci/darwincheck`, van upstream; alleen typecontrole, want een volledige build erbij loopt op
  de runner vol geheugen) en
  `.github/actions/ci-tools/test_ci_tools.py` (draait onze `test_select_jobs.py`). Hij checkt de Go-tests uit zonder de
  afbeeldingenmappen; `internal/collections/templates/templates_test.go` kijkt daarom ook in de Git-index.
- `.github/actions/setup-go/action.yml` is een letterlijke kopie van upstream `main`: hun workflow geeft er invoer aan
  mee (`restored`, `use-tmpfs`). Kent onze kopie die niet, dan laadt hij de cache dubbel in het geheugen en valt de runner
  uit ("shutdown signal", exit 143). Zie je dat, neem dan eerst hun versie opnieuw over.
- `.golangci-router-recovery.yml` heeft 30 minuten (upstream 15): zonder cache haalt de controle 15 minuten niet.

## Docker-build

- `.github/workflows/docker-davyflix.yml` bouwt bij elke push op `main` (of handmatig)
  de root-`Dockerfile` en pusht `ghcr.io/<owner>/davyflix:latest`, `:sha-<kort>` en `:build-<nummer>`. Het buildnummer is het runnummer van deze workflow en staat in de admin-sidebar als `<nummer> · <hash>`.
- Testversie: een push op de branch `dev` (of een handmatige run op een andere branch dan `main`) publiceert alleen
  `:dev` en `:dev-<kort>`; `:latest` verandert daar nooit door. Zie "Testserver" hieronder.
- Een riskante wijziging (afspelen, inloggen, sync met upstream) gaat eerst naar `dev`; pas na akkoord van Davy
  gaat hij met een PR naar `main`. Voeg `main` na een merge weer samen in `dev` (merge commit, geen force-push).
- Architecturen: `linux/amd64` en `linux/arm64`, elk native op een eigen GitHub-runner
  (`ubuntu-24.04` / `ubuntu-24.04-arm`), samengevoegd tot één multi-arch tag.
- De upstream-workflow `docker.yml` pusht naar dezelfde image-naam; zet die in GitHub
  uit (Actions → Docker Image → Disable workflow) in plaats van het bestand te wijzigen.
- Lokaal bouwen: `docker build -t davyflix .` (Commands assume the repository root is the cwd.)

## Testserver (DavyFlix-afwijking)

- `:dev` draait als tweede container naast `:latest`, op een eigen adres maar op dezelfde database, Redis, `SECRET_KEY` en
  artwork: alle accounts, instellingen en geschiedenis zijn echt (`deploy/davyflix/dev-server.compose.yml`).
- `DAVYFLIX_TEST_SERVER=true` (`cmd/silo/davyflix_test_server.go`, haken `testServer` in `cmd/silo/main.go`): de server past
  de database nooit aan bij het starten (geen migraties, backfills of instellingen) en doet geen achtergrondwerk (scans,
  monitor, geplande taken, admin-jobs, meldingen, Direct Connections); dat doet de gewone server. Nieuw achtergrondwerk
  in `main.go` krijgt dezelfde `!testServer`-voorwaarde.
- Een build met migraties die de gewone server nog niet heeft, weigert te starten. Zo'n wijziging is hier dus niet vooraf te
  testen: breng de migratie eerst apart (alleen toevoegend) naar `main`, daarna de rest via `dev`.
- Beta Tester is per profiel (Admin → Users → account → Access; `access.davyflix_test_profiles`, lijst van `account:profiel`). De
  andere profielen van het account blijven op de gewone versie. Beheerders mogen altijd op het testadres.
- Een account logt als geheel in, dus de testserver laat een account toe met minstens één Beta Tester-profiel (inloggen en
  elk verzoek, `internal/auth/davyflix_test_access.go`). De gewone server controleert niets. Een ander profiel krijgt op het
  testadres in de browser een melding met "Ander profiel kiezen" (`BetaProfileNotice.tsx`, `blocked` in
  `GET /api/v2/davyflix/beta`); de apps gaan dan zelf terug naar de gewone server. Geen toegangsgroep: een account zit in één
  groep en zou zijn bibliotheken en limieten verliezen.
- Een apparaat heeft één app voor al zijn profielen. Keek er in de laatste 14 dagen iemand op die geen Beta Tester is, dan
  blijft dat apparaat helemaal op de gewone app en server (`DavyFlixBetaTester` in `internal/branding/davyflix_beta.go`).
- Een transcode-node haalt een AIOStreams-stream altijd bij de gewone server (`SILO_CORE_URL`), en die kent de relay-link van de
  testserver niet. Op het testadres zet daarom de testserver zelf zo'n stream om, zonder de GPU van de node.
- De online-status gaat via Redis (`davyflix:presence`) naar beide servers (`shareDavyFlixPresence`).
- Apps: de gewone Android-app van een profiel met "Beta Tester" aan wordt vanzelf de beta en gaat naar de testserver
  (`GET /api/v2/davyflix/beta`, `internal/apiv2/davyflix_beta.go`; zie "Beta voor testers" in CLAUDE.md van
  DragoWing/DavyFlix-Android). Een beheerder zet het voor zijn eigen apps ook zo aan. Op de testserver wijzen `/app`, `/tv` en de
  downloadpagina naar de beta-APK's (`davyflixapps.Default.Beta`), zonder de Downloader-code van de gewone app.
- De testserver toont overal logo's met BETA: `web/public/beta/` onder de gewone bestandsnamen
  (`internal/server/davyflix_beta_logo.go`). Nieuw logo: maak die ook opnieuw.
- Tijdens een herstart geeft de proxy 404 op `/assets/`; Cloudflare bewaart die 3 minuten en laat de browser hem 4 uur bewaren
  ("Something went wrong", ook na verversen). De web-UI haalt zulke bestanden daarom opnieuw op buiten de browsercache om en
  herlaadt (`replaceKeptErrors` in `reloadOnPreloadError.ts`); een eigen 404 op `/assets/` is `no-store` (`frontend.go`).
- `scripts/check-fork-invariants.sh` (check 30) bewaakt de bedrading na een sync.
