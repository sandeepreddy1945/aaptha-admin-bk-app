-- +goose Up
CREATE SEQUENCE IF NOT EXISTS user_profile_emp_id_seq START WITH 1 INCREMENT BY 1;

CREATE TABLE IF NOT EXISTS user_profile (
    id             BIGSERIAL PRIMARY KEY,
    emp_id         TEXT NOT NULL UNIQUE DEFAULT ('EMP-' || LPAD(nextval('user_profile_emp_id_seq')::text, 5, '0')),
    casdoor_id     TEXT NOT NULL UNIQUE,
    user_name      TEXT NOT NULL DEFAULT '',
    org            TEXT NOT NULL DEFAULT '',
    full_name      TEXT NOT NULL DEFAULT '',
    email          TEXT NOT NULL DEFAULT '',
    phone_number   TEXT NOT NULL DEFAULT '',
    is_admin       BOOLEAN NOT NULL DEFAULT FALSE,
    is_deactivated BOOLEAN NOT NULL DEFAULT FALSE,
    deactive_ts    TIMESTAMPTZ,
    create_ts      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_ts     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS user_profile;
DROP SEQUENCE IF EXISTS user_profile_emp_id_seq;
