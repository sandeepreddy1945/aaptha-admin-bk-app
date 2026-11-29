-- +goose Up
CREATE EXTENSION IF NOT EXISTS timescaledb;

CREATE TABLE location_records (
    location_id        text NOT NULL,
    uid                text NOT NULL,
    employee_id        text NOT NULL DEFAULT '',
    name               text NOT NULL DEFAULT '',
    email              text NOT NULL DEFAULT '',
    phone              text NOT NULL DEFAULT '',
    role               text NOT NULL DEFAULT '',
    latitude           double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude          double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    accuracy_meters    double precision NOT NULL DEFAULT 0 CHECK (accuracy_meters BETWEEN 0 AND 100000),
    battery_status     smallint NOT NULL DEFAULT 0 CHECK (battery_status BETWEEN 0 AND 100),
    is_on_shift        boolean NOT NULL DEFAULT false,
    shift_started_at   text NOT NULL DEFAULT '',
    generated_at       timestamptz NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz,
    received_at        timestamptz NOT NULL DEFAULT now(),
    record_inserted_at timestamptz NOT NULL DEFAULT now(),
    record_updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (location_id, generated_at)
);

SELECT create_hypertable(
    'location_records',
    'generated_at',
    chunk_time_interval => INTERVAL '7 days',
    if_not_exists => TRUE
);

CREATE INDEX location_records_uid_time_idx ON location_records (uid, generated_at DESC);
CREATE INDEX location_records_employee_time_idx ON location_records (employee_id, generated_at DESC)
    WHERE employee_id <> '';

CREATE MATERIALIZED VIEW location_hourly_aggregates
WITH (timescaledb.continuous) AS
SELECT
    time_bucket(INTERVAL '1 hour', generated_at) AS bucket,
    uid,
    employee_id,
    count(*)::bigint AS sample_count,
    avg(latitude) AS average_latitude,
    avg(longitude) AS average_longitude,
    min(latitude) AS minimum_latitude,
    max(latitude) AS maximum_latitude,
    min(longitude) AS minimum_longitude,
    max(longitude) AS maximum_longitude,
    avg(accuracy_meters) AS average_accuracy_meters,
    min(battery_status) AS minimum_battery_status,
    max(battery_status) AS maximum_battery_status,
    sum(CASE WHEN is_on_shift THEN 1 ELSE 0 END)::bigint AS on_shift_sample_count
FROM location_records
GROUP BY bucket, uid, employee_id
WITH NO DATA;

CREATE INDEX location_hourly_aggregates_uid_bucket_idx
    ON location_hourly_aggregates (uid, bucket DESC);
CREATE INDEX location_hourly_aggregates_employee_bucket_idx
    ON location_hourly_aggregates (employee_id, bucket DESC)
    WHERE employee_id <> '';

SELECT add_continuous_aggregate_policy(
    'location_hourly_aggregates',
    start_offset => INTERVAL '30 days',
    end_offset => INTERVAL '1 hour',
    schedule_interval => INTERVAL '15 minutes',
    if_not_exists => TRUE
);

CREATE MATERIALIZED VIEW location_daily_aggregates
WITH (timescaledb.continuous) AS
SELECT
    time_bucket(INTERVAL '1 day', generated_at) AS bucket,
    uid,
    employee_id,
    count(*)::bigint AS sample_count,
    avg(latitude) AS average_latitude,
    avg(longitude) AS average_longitude,
    min(latitude) AS minimum_latitude,
    max(latitude) AS maximum_latitude,
    min(longitude) AS minimum_longitude,
    max(longitude) AS maximum_longitude,
    avg(accuracy_meters) AS average_accuracy_meters,
    min(battery_status) AS minimum_battery_status,
    max(battery_status) AS maximum_battery_status,
    sum(CASE WHEN is_on_shift THEN 1 ELSE 0 END)::bigint AS on_shift_sample_count
FROM location_records
GROUP BY bucket, uid, employee_id
WITH NO DATA;

CREATE INDEX location_daily_aggregates_uid_bucket_idx
    ON location_daily_aggregates (uid, bucket DESC);
CREATE INDEX location_daily_aggregates_employee_bucket_idx
    ON location_daily_aggregates (employee_id, bucket DESC)
    WHERE employee_id <> '';

SELECT add_continuous_aggregate_policy(
    'location_daily_aggregates',
    start_offset => INTERVAL '365 days',
    end_offset => INTERVAL '1 day',
    schedule_interval => INTERVAL '1 hour',
    if_not_exists => TRUE
);

-- +goose Down
DROP MATERIALIZED VIEW IF EXISTS location_daily_aggregates;
DROP MATERIALIZED VIEW IF EXISTS location_hourly_aggregates;
DROP TABLE IF EXISTS location_records;
