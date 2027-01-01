-- +goose Up
-- Virtual titles whose provider listing came back without a stream
-- (internal/davyflixstreams). content_id is a movie or an episode.
CREATE TABLE davyflix_stream_checks (
    content_id text PRIMARY KEY,
    -- The series of an episode, empty for a movie.
    series_id text NOT NULL DEFAULT '',
    -- The virtual:// path without its query.
    virtual_path text NOT NULL,
    -- queued: not certain yet. none: confirmed without streams. found: has streams.
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'none', 'found')),
    first_empty_at timestamptz,
    -- When the server asks the provider again; null for found.
    next_check_at timestamptz
);
CREATE INDEX davyflix_stream_checks_due_idx ON davyflix_stream_checks (next_check_at) WHERE next_check_at IS NOT NULL;
CREATE INDEX davyflix_stream_checks_series_idx ON davyflix_stream_checks (series_id) WHERE series_id <> '';
CREATE INDEX davyflix_stream_checks_path_idx ON davyflix_stream_checks (virtual_path);

-- +goose Down
DROP TABLE davyflix_stream_checks;
