-- +goose Up
CREATE TABLE location_ingest_failures (
    id              bigserial PRIMARY KEY,
    location_id     text NOT NULL DEFAULT '',
    nats_subject    text NOT NULL DEFAULT '',
    nats_sequence   bigint NOT NULL DEFAULT 0,
    error_message   text NOT NULL,
    payload         jsonb NOT NULL,
    failed_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX location_ingest_failures_location_idx ON location_ingest_failures (location_id);
CREATE INDEX location_ingest_failures_failed_at_idx ON location_ingest_failures (failed_at DESC);

-- +goose Down
DROP TABLE IF EXISTS location_ingest_failures;
