-- +goose Up
-- DavyFlix Live takes turns as Silo's TV channels do (docs/architecture/live-tv.md).
-- A channel made before this keeps giving longer series more turns.
ALTER TABLE davyflix_live_channels
    ADD COLUMN balance text NOT NULL DEFAULT 'by_length',
    ADD COLUMN show_start text NOT NULL DEFAULT 'first',
    -- The last episode aired of each series (davyflixlive.rotationState).
    ADD COLUMN progress jsonb NOT NULL DEFAULT '{}';
ALTER TABLE davyflix_live_slots
    ADD COLUMN turn_round bigint NOT NULL DEFAULT 0,
    ADD COLUMN turn_place double precision NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE davyflix_live_slots DROP COLUMN turn_place, DROP COLUMN turn_round;
ALTER TABLE davyflix_live_channels DROP COLUMN progress, DROP COLUMN show_start, DROP COLUMN balance;
