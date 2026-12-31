-- +goose Up
-- "Tip voor jou": a title one profile recommends to another (internal/davyflixtips).
CREATE TABLE davyflix_tips (
    id text PRIMARY KEY,
    to_user_id integer NOT NULL,
    to_profile_id text NOT NULL,
    -- Who sent it. No foreign key: the tip outlives the sender's profile, with
    -- the name it had then.
    from_user_id integer NOT NULL,
    from_profile_id text NOT NULL,
    from_name text NOT NULL,
    media_item_id text NOT NULL,
    message text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    dismissed_at timestamptz,
    CONSTRAINT davyflix_tips_profile_fkey FOREIGN KEY (to_user_id, to_profile_id)
        REFERENCES user_profiles (user_id, id) ON DELETE CASCADE,
    CONSTRAINT davyflix_tips_once UNIQUE (to_user_id, to_profile_id, from_user_id, from_profile_id, media_item_id)
);
CREATE INDEX davyflix_tips_sender_idx ON davyflix_tips (from_user_id, from_profile_id, created_at);

-- +goose Down
DROP TABLE davyflix_tips;
