-- +goose Up
-- DavyFlix Live: 24/7 channels built from the library (docs/architecture/live-tv.md).
-- Only new tables: the IPTV sources, favourites and recents stay as they are.
CREATE TABLE davyflix_live_channels (
    id text PRIMARY KEY,
    number integer NOT NULL,
    name text NOT NULL,
    color text NOT NULL DEFAULT '',
    logo_url text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    -- What the channel plays (davyflixlive.Rule).
    rule jsonb NOT NULL,
    ordering text NOT NULL,
    episodes_per_turn integer NOT NULL DEFAULT 1,
    seed bigint NOT NULL,
    anchor_at timestamptz NOT NULL,
    -- everyone: every profile except child profiles; selected: only the
    -- profiles davyflix_live_channel_access allows.
    access_mode text NOT NULL DEFAULT 'everyone' CHECK (access_mode IN ('everyone', 'selected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The programme of each channel, laid out from now to about a week ahead. A
-- slot names the movie or episode, not a file: streams of a virtual library
-- come and go, and the file is chosen when a viewer tunes in.
CREATE TABLE davyflix_live_slots (
    channel_id text NOT NULL REFERENCES davyflix_live_channels (id) ON DELETE CASCADE,
    start_at timestamptz NOT NULL,
    end_at timestamptz NOT NULL,
    content_id text NOT NULL,
    item_id text NOT NULL,
    PRIMARY KEY (channel_id, start_at),
    CONSTRAINT davyflix_live_slots_length CHECK (end_at > start_at)
);
CREATE INDEX davyflix_live_slots_end_idx ON davyflix_live_slots (channel_id, end_at);

-- A profile's own answer for one channel, over the channel's access mode.
CREATE TABLE davyflix_live_channel_access (
    channel_id text NOT NULL REFERENCES davyflix_live_channels (id) ON DELETE CASCADE,
    user_id integer NOT NULL,
    profile_id text NOT NULL,
    allowed boolean NOT NULL,
    PRIMARY KEY (channel_id, user_id, profile_id),
    CONSTRAINT davyflix_live_channel_access_profile_fkey FOREIGN KEY (user_id, profile_id)
        REFERENCES user_profiles (user_id, id) ON DELETE CASCADE
);
CREATE INDEX davyflix_live_channel_access_profile_idx ON davyflix_live_channel_access (user_id, profile_id);

-- Groups of a profile's own IPTV source an administrator hid from it.
CREATE TABLE davyflix_live_hidden_groups (
    user_id integer NOT NULL,
    profile_id text NOT NULL,
    category_id text NOT NULL,
    PRIMARY KEY (user_id, profile_id, category_id),
    CONSTRAINT davyflix_live_hidden_groups_profile_fkey FOREIGN KEY (user_id, profile_id)
        REFERENCES user_profiles (user_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE davyflix_live_hidden_groups;
DROP TABLE davyflix_live_channel_access;
DROP TABLE davyflix_live_slots;
DROP TABLE davyflix_live_channels;
