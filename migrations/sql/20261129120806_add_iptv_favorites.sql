-- +goose Up
-- DavyFlix fork: a profile's favourite Live TV channels, by the channel id of
-- its own IPTV lineup (iptv_sources). Keyed by (user_id, profile_id) like the
-- source, so profiles never see each other's favourites; the web and Android
-- apps read and write the same rows through /api/v2/iptv/favorites.
CREATE TABLE iptv_favorites (
    user_id integer NOT NULL,
    profile_id text NOT NULL,
    channel_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, profile_id, channel_id),
    CONSTRAINT iptv_favorites_profile_fkey FOREIGN KEY (user_id, profile_id)
        REFERENCES user_profiles (user_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE iptv_favorites;
