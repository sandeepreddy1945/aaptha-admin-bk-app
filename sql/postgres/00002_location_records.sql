-- +goose Up
CREATE TABLE location_records (
    location_id        text PRIMARY KEY,
    uid                text NOT NULL,
    employee_id        text NOT NULL DEFAULT '',
    name               text NOT NULL DEFAULT '',
    latitude          double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude          double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    accuracy_meters    double precision NOT NULL DEFAULT 0 CHECK (accuracy_meters BETWEEN 0 AND 100000),
    battery_status     smallint NOT NULL DEFAULT 0 CHECK (battery_status BETWEEN 0 AND 100),
    is_on_shift        boolean NOT NULL DEFAULT false,
    generated_at       timestamptz NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX location_records_uid_time_idx ON location_records (uid, generated_at DESC);
CREATE INDEX location_records_employee_time_idx ON location_records (employee_id, generated_at DESC)
    WHERE employee_id <> '';

CREATE MATERIALIZED VIEW location_hourly_aggregates AS
SELECT
    date_trunc('hour', generated_at AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bucket,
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

CREATE UNIQUE INDEX location_hourly_aggregates_key_idx
    ON location_hourly_aggregates (bucket, uid, employee_id);

CREATE MATERIALIZED VIEW location_daily_aggregates AS
SELECT
    date_trunc('day', generated_at AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bucket,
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

CREATE UNIQUE INDEX location_daily_aggregates_key_idx
    ON location_daily_aggregates (bucket, uid, employee_id);

-- +goose Down
DROP MATERIALIZED VIEW IF EXISTS location_daily_aggregates;
DROP MATERIALIZED VIEW IF EXISTS location_hourly_aggregates;
DROP TABLE IF EXISTS location_records;
