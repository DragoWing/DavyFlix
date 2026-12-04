-- +goose Up
-- DavyFlix fork: the Live TV channels a profile watched last, by the channel
-- id of its own IPTV lineup (iptv_sources). Keyed by (user_id, profile_id)
-- like the source and favourites, so profiles never see each other's
-- history; the web and Android apps share it through /api/v2/iptv/recent.
-- The service keeps at most 50 rows per profile.
CREATE TABLE iptv_recents (
    user_id integer NOT NULL,
    profile_id text NOT NULL,
    channel_id text NOT NULL,
    watched_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, profile_id, channel_id),
    CONSTRAINT iptv_recents_profile_fkey FOREIGN KEY (user_id, profile_id)
        REFERENCES user_profiles (user_id, id) ON DELETE CASCADE
);

CREATE INDEX iptv_recents_profile_watched_idx ON iptv_recents (user_id, profile_id, watched_at DESC);

-- +goose Down
DROP TABLE iptv_recents;
