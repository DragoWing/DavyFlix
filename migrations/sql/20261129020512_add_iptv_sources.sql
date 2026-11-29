-- +goose Up
-- DavyFlix fork: each profile's own Live TV / IPTV source. A source is either
-- an Xtream Codes login (server_url, username, password) or an M3U playlist
-- URL with an optional XMLTV guide URL. Credentials are sealed with SECRET_KEY
-- (internal/secret, AAD iptv_sources:<column>:<user_id>/<profile_id>), so a
-- row copied to another profile no longer decrypts. Profiles never read each
-- other's rows: every query is keyed by (user_id, profile_id).
CREATE TABLE iptv_sources (
    user_id integer NOT NULL,
    profile_id text NOT NULL,
    kind text NOT NULL,
    server_url text NOT NULL DEFAULT '',
    username text NOT NULL DEFAULT '',
    password_enc text NOT NULL DEFAULT '',
    m3u_url_enc text NOT NULL DEFAULT '',
    xmltv_url_enc text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, profile_id),
    CONSTRAINT iptv_sources_kind_check CHECK (kind IN ('xtream', 'm3u')),
    CONSTRAINT iptv_sources_profile_fkey FOREIGN KEY (user_id, profile_id)
        REFERENCES user_profiles (user_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE iptv_sources;
