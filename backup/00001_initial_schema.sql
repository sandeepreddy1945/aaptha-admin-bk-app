-- +goose Up
CREATE SEQUENCE generated_entity_id_seq START WITH 1 MINVALUE 1;

CREATE TABLE user_profiles (
    user_id                 bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    public_id               text NOT NULL UNIQUE CHECK (public_id ~ '^[A-Z][A-Z0-9]{0,9}-[0-9]{3,}$'),
    email_id                text NOT NULL UNIQUE,
    uid                     text,
    email                   text NOT NULL DEFAULT '',
    first_name              text NOT NULL DEFAULT '',
    middle_name             text NOT NULL DEFAULT '',
    last_name               text NOT NULL DEFAULT '',
    alternate_email         text NOT NULL DEFAULT '',
    primary_phone           text NOT NULL DEFAULT '',
    secondary_phone         text NOT NULL DEFAULT '',
    phone_number            text NOT NULL DEFAULT '',
    address                 text NOT NULL DEFAULT '',
    employee_id             text NOT NULL DEFAULT '',
    aadhaar_number          text NOT NULL DEFAULT '',
    role                    text NOT NULL DEFAULT 'employee',
    account_status          text NOT NULL DEFAULT 'approved'
                            CHECK (account_status IN ('approved', 'pending', 'rejected')),
    employment_status       text NOT NULL DEFAULT 'active'
                            CHECK (employment_status IN ('active', 'deactivated')),
    previous_account_status text,
    display_name            text NOT NULL DEFAULT '',
    photo_url               text NOT NULL DEFAULT '',
    providers               jsonb NOT NULL DEFAULT '[]'::jsonb,
    firestore_created_at    timestamptz,
    firestore_updated_at    timestamptz,
    deactivated_at          timestamptz,
    activated_at            timestamptz,
    last_synced_at          timestamptz NOT NULL DEFAULT now(),
    record_inserted_at      timestamptz NOT NULL DEFAULT now(),
    record_updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX user_profiles_uid_idx ON user_profiles (uid) WHERE uid IS NOT NULL;
CREATE INDEX user_profiles_employee_id_idx ON user_profiles (employee_id) WHERE employee_id <> '';
CREATE INDEX user_profiles_deactivated_at_idx ON user_profiles (deactivated_at DESC) WHERE deactivated_at IS NOT NULL;

CREATE TABLE clients (
    client_id              bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    public_id              text NOT NULL UNIQUE CHECK (public_id ~ '^[A-Z][A-Z0-9]{0,9}-[0-9]{3,}$'),
    full_name              text NOT NULL,
    display_name           text NOT NULL DEFAULT '',
    age                    smallint NOT NULL CHECK (age BETWEEN 1 AND 130),
    medical_conditions     jsonb NOT NULL DEFAULT '[]'::jsonb,
    allergies              jsonb NOT NULL DEFAULT '[]'::jsonb,
    medications            jsonb NOT NULL DEFAULT '[]'::jsonb,
    blood_group            text NOT NULL DEFAULT '',
    medical_notes          text NOT NULL DEFAULT '',
    address                text NOT NULL DEFAULT '',
    location_description   text NOT NULL DEFAULT '',
    latitude               double precision,
    longitude              double precision,
    altitude_meters        double precision,
    map_link               text NOT NULL DEFAULT '',
    phone_number           text NOT NULL DEFAULT '',
    emergency_contact_1    jsonb NOT NULL DEFAULT '{}'::jsonb,
    emergency_contact_2    jsonb NOT NULL DEFAULT '{}'::jsonb,
    preferred_language     text NOT NULL DEFAULT '',
    mobility_notes         text NOT NULL DEFAULT '',
    additional_notes       text NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    record_inserted_at     timestamptz NOT NULL DEFAULT now(),
    record_updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT clients_coordinates_pair CHECK (
        (latitude IS NULL AND longitude IS NULL) OR
        (latitude IS NOT NULL AND longitude IS NOT NULL)
    ),
    CONSTRAINT clients_latitude_range CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
    CONSTRAINT clients_longitude_range CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180)
);

CREATE INDEX clients_full_name_idx ON clients (full_name);

CREATE TABLE addresses (
    address_id          text PRIMARY KEY,
    client_id           bigint REFERENCES clients(client_id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id             bigint REFERENCES user_profiles(user_id) ON DELETE CASCADE ON UPDATE CASCADE,
    address_type        text NOT NULL CHECK (address_type IN ('permanent', 'temporary')),
    door_number         text NOT NULL DEFAULT '',
    house_number        text NOT NULL DEFAULT '',
    street_name         text NOT NULL DEFAULT '',
    address_line        text NOT NULL DEFAULT '',
    landmark            text NOT NULL DEFAULT '',
    city                text NOT NULL DEFAULT '',
    district            text NOT NULL DEFAULT '',
    state               text NOT NULL DEFAULT '',
    country             text NOT NULL DEFAULT '',
    postal_code         text NOT NULL CHECK (btrim(postal_code) <> ''),
    latitude            double precision,
    longitude           double precision,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    record_inserted_at  timestamptz NOT NULL DEFAULT now(),
    record_updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT addresses_exactly_one_owner CHECK (
        (client_id IS NOT NULL AND user_id IS NULL) OR
        (client_id IS NULL AND user_id IS NOT NULL)
    ),
    CONSTRAINT addresses_coordinates_pair CHECK (
        (latitude IS NULL AND longitude IS NULL) OR
        (latitude IS NOT NULL AND longitude IS NOT NULL)
    ),
    CONSTRAINT addresses_latitude_range CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
    CONSTRAINT addresses_longitude_range CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180)
);

CREATE INDEX addresses_client_idx ON addresses (client_id, address_type);
CREATE INDEX addresses_user_idx ON addresses (user_id, address_type);

CREATE TABLE location_records (
    location_id        text PRIMARY KEY,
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
    record_updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX location_records_uid_time_idx ON location_records (uid, generated_at DESC);
CREATE INDEX location_records_employee_time_idx ON location_records (employee_id, generated_at DESC)
    WHERE employee_id <> '';

CREATE TABLE user_status_history (
    id                        bigserial PRIMARY KEY,
    email_id                  text NOT NULL REFERENCES user_profiles(email_id) ON DELETE CASCADE,
    event_type                text NOT NULL CHECK (event_type IN ('deactivated', 'activated', 'status_changed')),
    previous_account_status   text,
    account_status            text NOT NULL,
    previous_employment_status text,
    employment_status         text NOT NULL,
    recorded_at               timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX user_status_history_email_time_idx
    ON user_status_history (email_id, recorded_at DESC);

CREATE TABLE staff_client_assignments (
    assignment_id       bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id           bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    user_id             bigint NOT NULL REFERENCES user_profiles(user_id) ON DELETE CASCADE,
    assigned_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    assignment_role     text NOT NULL DEFAULT 'caregiver' CHECK (assignment_role IN ('caregiver', 'supervisor')),
    status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'ended')),
    starts_at           timestamptz NOT NULL DEFAULT now(),
    ends_at             timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR ends_at >= starts_at)
);
CREATE UNIQUE INDEX staff_active_client_assignment_key
    ON staff_client_assignments (client_id, user_id) WHERE status = 'active' AND ends_at IS NULL;
CREATE INDEX staff_assignments_user_idx ON staff_client_assignments (user_id, status, starts_at);

CREATE TABLE visits (
    visit_id            bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id           bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    assigned_user_id    bigint NOT NULL REFERENCES user_profiles(user_id),
    created_by_user_id  bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    address_id          text REFERENCES addresses(address_id) ON DELETE SET NULL,
    service_type        text NOT NULL,
    scheduled_start     timestamptz NOT NULL,
    scheduled_end       timestamptz NOT NULL,
    actual_start        timestamptz,
    actual_end          timestamptz,
    status              text NOT NULL DEFAULT 'scheduled'
                        CHECK (status IN ('scheduled', 'confirmed', 'in_progress', 'completed', 'missed', 'cancelled')),
    handoff_notes       text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (scheduled_end > scheduled_start),
    CHECK (actual_end IS NULL OR actual_start IS NULL OR actual_end >= actual_start)
);
CREATE INDEX visits_client_schedule_idx ON visits (client_id, scheduled_start DESC);
CREATE INDEX visits_staff_schedule_idx ON visits (assigned_user_id, scheduled_start DESC, status);

CREATE TABLE visit_events (
    event_id      bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    visit_id      bigint NOT NULL REFERENCES visits(visit_id) ON DELETE CASCADE,
    actor_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    event_type    text NOT NULL CHECK (event_type IN ('confirmed', 'check_in', 'check_out', 'task_completed', 'note', 'missed', 'cancelled', 'handoff')),
    details       jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at   timestamptz NOT NULL DEFAULT now(),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX visit_events_visit_time_idx ON visit_events (visit_id, occurred_at);

CREATE TABLE care_plans (
    care_plan_id        bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id           bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    version             integer NOT NULL CHECK (version > 0),
    title               text NOT NULL,
    goals               text NOT NULL DEFAULT '',
    instructions        text NOT NULL DEFAULT '',
    status              text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'superseded', 'archived')),
    effective_from      date,
    effective_until     date,
    created_by_user_id  bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    reviewed_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (client_id, version),
    CHECK (effective_until IS NULL OR effective_from IS NULL OR effective_until >= effective_from)
);
CREATE UNIQUE INDEX care_plans_one_active_per_client ON care_plans (client_id) WHERE status = 'active';

CREATE TABLE care_plan_tasks (
    task_id      bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    care_plan_id bigint NOT NULL REFERENCES care_plans(care_plan_id) ON DELETE CASCADE,
    description  text NOT NULL,
    frequency    text NOT NULL DEFAULT '',
    active       boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE medication_schedules (
    medication_schedule_id bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id               bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    medication_name         text NOT NULL,
    dose                    text NOT NULL,
    route                   text NOT NULL DEFAULT '',
    schedule_text           text NOT NULL,
    instructions            text NOT NULL DEFAULT '',
    starts_on               date NOT NULL,
    ends_on                 date,
    status                  text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'ended')),
    entered_by_user_id      bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    reviewed_by_user_id     bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_on IS NULL OR ends_on >= starts_on)
);
CREATE INDEX medication_schedules_client_idx ON medication_schedules (client_id, status, starts_on);

CREATE TABLE medication_administration_records (
    administration_id       bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    medication_schedule_id  bigint NOT NULL REFERENCES medication_schedules(medication_schedule_id),
    client_id               bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    visit_id                bigint REFERENCES visits(visit_id) ON DELETE SET NULL,
    administered_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    scheduled_at            timestamptz NOT NULL,
    recorded_at             timestamptz NOT NULL DEFAULT now(),
    outcome                 text NOT NULL CHECK (outcome IN ('given', 'declined', 'missed', 'held')),
    notes                   text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX medication_admin_client_time_idx ON medication_administration_records (client_id, scheduled_at DESC);

CREATE TABLE client_incidents (
    incident_id          bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id            bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    visit_id             bigint REFERENCES visits(visit_id) ON DELETE SET NULL,
    reported_by_user_id  bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    assigned_to_user_id  bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    incident_type        text NOT NULL,
    severity             text NOT NULL CHECK (severity IN ('low', 'moderate', 'high', 'critical')),
    description          text NOT NULL,
    immediate_actions    text NOT NULL DEFAULT '',
    status               text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'reviewing', 'resolved')),
    occurred_at          timestamptz NOT NULL,
    resolved_at          timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_incidents_client_time_idx ON client_incidents (client_id, occurred_at DESC);
CREATE INDEX client_incidents_open_idx ON client_incidents (status, severity, occurred_at DESC) WHERE status <> 'resolved';

CREATE TABLE client_observations (
    observation_id   bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id        bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    visit_id         bigint REFERENCES visits(visit_id) ON DELETE SET NULL,
    recorded_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    observation_type text NOT NULL,
    numeric_value    double precision,
    text_value       text NOT NULL DEFAULT '',
    unit             text NOT NULL DEFAULT '',
    notes            text NOT NULL DEFAULT '',
    observed_at      timestamptz NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_observations_client_time_idx ON client_observations (client_id, observed_at DESC);

CREATE TABLE client_authorized_contacts (
    contact_id          bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id           bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    name                text NOT NULL,
    relationship        text NOT NULL DEFAULT '',
    phone               text NOT NULL DEFAULT '',
    email               text NOT NULL DEFAULT '',
    is_emergency        boolean NOT NULL DEFAULT false,
    can_receive_updates boolean NOT NULL DEFAULT false,
    consent_recorded_at timestamptz,
    preferred_channel   text NOT NULL DEFAULT '' CHECK (preferred_channel IN ('', 'phone', 'email', 'sms')),
    active              boolean NOT NULL DEFAULT true,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_contacts_client_idx ON client_authorized_contacts (client_id, active);

CREATE TABLE client_communications (
    communication_id bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id        bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    contact_id       bigint REFERENCES client_authorized_contacts(contact_id) ON DELETE SET NULL,
    initiated_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    channel          text NOT NULL CHECK (channel IN ('phone', 'email', 'sms', 'in_person', 'in_app')),
    direction        text NOT NULL CHECK (direction IN ('outbound', 'inbound')),
    summary          text NOT NULL,
    outcome          text NOT NULL DEFAULT '',
    occurred_at      timestamptz NOT NULL DEFAULT now(),
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_communications_client_time_idx ON client_communications (client_id, occurred_at DESC);

CREATE TABLE service_entries (
    service_entry_id bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    client_id        bigint NOT NULL REFERENCES clients(client_id) ON DELETE CASCADE,
    visit_id         bigint REFERENCES visits(visit_id) ON DELETE SET NULL,
    description      text NOT NULL,
    quantity         numeric(12, 3) NOT NULL DEFAULT 1 CHECK (quantity > 0),
    unit_amount_minor bigint NOT NULL CHECK (unit_amount_minor >= 0),
    currency         char(3) NOT NULL DEFAULT 'INR',
    status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'invoiced', 'void')),
    recorded_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    service_at       timestamptz NOT NULL DEFAULT now(),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX service_entries_client_status_idx ON service_entries (client_id, status, service_at DESC);

CREATE TABLE service_invoices (
    service_invoice_id bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    invoice_number     text NOT NULL UNIQUE,
    client_id          bigint NOT NULL REFERENCES clients(client_id) ON DELETE RESTRICT,
    status             text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'issued', 'partially_paid', 'paid', 'void', 'overdue')),
    currency           char(3) NOT NULL DEFAULT 'INR',
    subtotal_minor     bigint NOT NULL DEFAULT 0 CHECK (subtotal_minor >= 0),
    discount_minor     bigint NOT NULL DEFAULT 0 CHECK (discount_minor >= 0),
    issued_at          timestamptz,
    due_at             timestamptz,
    created_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (due_at IS NULL OR issued_at IS NULL OR due_at >= issued_at)
);
CREATE INDEX service_invoices_client_status_idx ON service_invoices (client_id, status, created_at DESC);

CREATE TABLE service_invoice_entries (
    service_invoice_id bigint NOT NULL REFERENCES service_invoices(service_invoice_id) ON DELETE CASCADE,
    service_entry_id   bigint NOT NULL REFERENCES service_entries(service_entry_id) ON DELETE RESTRICT,
    quantity           numeric(12, 3) NOT NULL CHECK (quantity > 0),
    unit_amount_minor  bigint NOT NULL CHECK (unit_amount_minor >= 0),
    PRIMARY KEY (service_invoice_id, service_entry_id)
);

CREATE TABLE service_payments (
    payment_id          bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    service_invoice_id  bigint NOT NULL REFERENCES service_invoices(service_invoice_id) ON DELETE RESTRICT,
    amount_minor        bigint NOT NULL CHECK (amount_minor > 0),
    currency            char(3) NOT NULL DEFAULT 'INR',
    method              text NOT NULL DEFAULT '' CHECK (method IN ('', 'cash', 'bank_transfer', 'card', 'other')),
    reference           text NOT NULL DEFAULT '',
    status              text NOT NULL DEFAULT 'recorded' CHECK (status IN ('recorded', 'reversed')),
    received_at         timestamptz NOT NULL DEFAULT now(),
    recorded_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX service_payments_invoice_idx ON service_payments (service_invoice_id, received_at DESC);

CREATE TABLE user_notifications (
    notification_id   bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    recipient_user_id bigint NOT NULL REFERENCES user_profiles(user_id) ON DELETE CASCADE,
    client_id         bigint REFERENCES clients(client_id) ON DELETE CASCADE,
    notification_type text NOT NULL,
    title             text NOT NULL,
    message           text NOT NULL,
    dedupe_key        text UNIQUE,
    status            text NOT NULL DEFAULT 'unread' CHECK (status IN ('unread', 'read', 'acknowledged')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    read_at           timestamptz,
    acknowledged_at   timestamptz
);
CREATE INDEX user_notifications_inbox_idx ON user_notifications (recipient_user_id, status, created_at DESC);

CREATE TABLE workflow_items (
    workflow_item_id  bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    parent_item_id    bigint REFERENCES workflow_items(workflow_item_id) ON DELETE CASCADE,
    item_kind         text NOT NULL CHECK (item_kind IN ('task', 'action')),
    title             text NOT NULL,
    description       text NOT NULL DEFAULT '',
    status            text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'in_progress', 'waiting', 'scheduled', 'completed', 'cancelled', 'closed')),
    priority          text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low', 'normal', 'high', 'urgent')),
    assigned_to_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    created_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    source_type       text NOT NULL DEFAULT '',
    source_id         bigint,
    due_at            timestamptz,
    scheduled_at      timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    completed_at      timestamptz,
    CHECK ((item_kind = 'task' AND parent_item_id IS NULL) OR (item_kind = 'action' AND parent_item_id IS NOT NULL))
);
CREATE INDEX workflow_items_board_idx ON workflow_items (status, priority, due_at, updated_at DESC);
CREATE INDEX workflow_items_assignee_idx ON workflow_items (assigned_to_user_id, status, due_at);
CREATE INDEX workflow_items_source_idx ON workflow_items (source_type, source_id);

CREATE TABLE workflow_item_events (
    event_id        bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    workflow_item_id bigint NOT NULL REFERENCES workflow_items(workflow_item_id) ON DELETE CASCADE,
    actor_user_id   bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    event_type      text NOT NULL,
    details         jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX workflow_item_events_idx ON workflow_item_events (workflow_item_id, occurred_at DESC);

CREATE TABLE contact_inquiries (
    inquiry_id             bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    customer_name          text NOT NULL,
    email                  text NOT NULL,
    phone                  text NOT NULL,
    query_text             text NOT NULL,
    preferred_channel      text NOT NULL DEFAULT 'either' CHECK (preferred_channel IN ('email', 'phone', 'either')),
    status                 text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'in_progress', 'awaiting_customer', 'visit_scheduled', 'closed')),
    closed_reason          text CHECK (closed_reason IN ('converted', 'not_proceeding', 'unreachable', 'invalid_contact')),
    assigned_to_user_id    bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    contact_attempt_count  integer NOT NULL DEFAULT 0 CHECK (contact_attempt_count >= 0),
    unanswered_attempts    smallint NOT NULL DEFAULT 0 CHECK (unanswered_attempts BETWEEN 0 AND 3),
    last_contact_at        timestamptz,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'closed' AND closed_reason IS NOT NULL) OR (status <> 'closed' AND closed_reason IS NULL))
);
CREATE INDEX contact_inquiries_kanban_idx ON contact_inquiries (status, updated_at DESC, inquiry_id DESC);
CREATE INDEX contact_inquiries_assignee_idx ON contact_inquiries (assigned_to_user_id, status, updated_at DESC);
CREATE INDEX contact_inquiries_email_idx ON contact_inquiries (email, created_at DESC);

CREATE TABLE contact_inquiry_events (
    event_id      bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    inquiry_id    bigint NOT NULL REFERENCES contact_inquiries(inquiry_id) ON DELETE CASCADE,
    actor_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    event_type    text NOT NULL,
    details       jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contact_inquiry_events_idx ON contact_inquiry_events (inquiry_id, occurred_at DESC);

CREATE TABLE contact_inquiry_attempts (
    attempt_id      bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    inquiry_id      bigint NOT NULL REFERENCES contact_inquiries(inquiry_id) ON DELETE CASCADE,
    actor_user_id   bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    channel         text NOT NULL CHECK (channel IN ('email', 'phone')),
    result          text NOT NULL CHECK (result IN ('reached', 'no_answer', 'invalid_contact')),
    notes           text NOT NULL DEFAULT '',
    attempt_number  integer NOT NULL CHECK (attempt_number > 0),
    occurred_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contact_inquiry_attempts_idx ON contact_inquiry_attempts (inquiry_id, occurred_at DESC);

CREATE TABLE contact_inquiry_actions (
    action_id          bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    inquiry_id         bigint NOT NULL REFERENCES contact_inquiries(inquiry_id) ON DELETE CASCADE,
    created_by_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    assigned_to_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    action_type        text NOT NULL CHECK (action_type IN ('note', 'follow_up', 'supervisor_visit')),
    description        text NOT NULL,
    status             text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'completed', 'cancelled')),
    due_at             timestamptz,
    scheduled_at       timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    completed_at       timestamptz
);
CREATE INDEX contact_inquiry_actions_idx ON contact_inquiry_actions (inquiry_id, status, due_at);

CREATE TABLE onboarding_document_types (
    document_type      text PRIMARY KEY,
    display_name       text NOT NULL,
    required           boolean NOT NULL DEFAULT false,
    enabled            boolean NOT NULL DEFAULT true,
    allowed_mime_types text[] NOT NULL DEFAULT ARRAY['application/pdf', 'image/jpeg', 'image/png']::text[],
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
INSERT INTO onboarding_document_types (document_type, display_name, required) VALUES
    ('identity', 'Identity verification', true),
    ('address', 'Address proof', true),
    ('qualification', 'Qualifications and certifications', true),
    ('background', 'Background check', false);

CREATE TABLE employee_onboarding (
    onboarding_id    bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    user_id          bigint NOT NULL UNIQUE REFERENCES user_profiles(user_id) ON DELETE CASCADE,
    status           text NOT NULL DEFAULT 'in_progress'
                     CHECK (status IN ('in_progress', 'submitted', 'under_review', 'needs_resubmission', 'approved', 'rejected')),
    reviewer_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    reviewer_notes   text NOT NULL DEFAULT '',
    submitted_at     timestamptz,
    reviewed_at      timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX employee_onboarding_status_idx ON employee_onboarding (status, updated_at);

CREATE TABLE employee_onboarding_documents (
    onboarding_document_id bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    onboarding_id          bigint NOT NULL REFERENCES employee_onboarding(onboarding_id) ON DELETE CASCADE,
    document_type          text NOT NULL REFERENCES onboarding_document_types(document_type),
    object_key             text NOT NULL UNIQUE,
    original_filename      text NOT NULL,
    content_type           text NOT NULL,
    size_bytes             bigint NOT NULL CHECK (size_bytes > 0),
    status                 text NOT NULL DEFAULT 'submitted'
                           CHECK (status IN ('submitted', 'accepted', 'needs_resubmission', 'rejected')),
    reviewer_notes         text NOT NULL DEFAULT '',
    reviewed_by_user_id   bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    uploaded_at            timestamptz NOT NULL DEFAULT now(),
    reviewed_at            timestamptz
);
CREATE INDEX onboarding_documents_application_idx ON employee_onboarding_documents (onboarding_id, uploaded_at DESC);

CREATE TABLE employee_onboarding_events (
    event_id      bigint GENERATED ALWAYS AS IDENTITY (START WITH 0 MINVALUE 0) PRIMARY KEY,
    onboarding_id bigint NOT NULL REFERENCES employee_onboarding(onboarding_id) ON DELETE CASCADE,
    actor_user_id bigint REFERENCES user_profiles(user_id) ON DELETE SET NULL,
    event_type    text NOT NULL,
    details       jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX employee_onboarding_events_idx ON employee_onboarding_events (onboarding_id, occurred_at);

-- +goose StatementBegin
CREATE FUNCTION next_entity_public_id(prefix text) RETURNS text AS $$
DECLARE
    normalized_prefix text;
    generated_number bigint;
BEGIN
    normalized_prefix := upper(btrim(prefix));
    IF normalized_prefix !~ '^[A-Z][A-Z0-9]{1,9}$' THEN
        RAISE EXCEPTION 'invalid public ID prefix %', prefix USING ERRCODE = '22023';
    END IF;
    generated_number := nextval('generated_entity_id_seq');
    RETURN normalized_prefix || '-' || lpad(generated_number::text, 3, '0');
END;
$$ LANGUAGE plpgsql;

CREATE FUNCTION assign_user_public_id() RETURNS trigger AS $$
DECLARE
    assigned_prefix text;
    assigned_roles text[];
BEGIN
    IF NEW.public_id IS NULL OR btrim(NEW.public_id) = '' THEN
        assigned_roles := regexp_split_to_array(lower(COALESCE(NEW.role, 'employee')), '[[:space:]]*,[[:space:]]*');
        IF 'admin' = ANY(assigned_roles) THEN
            assigned_prefix := 'ADM';
        ELSIF 'hr' = ANY(assigned_roles) THEN
            assigned_prefix := 'HR';
        ELSIF 'employee' = ANY(assigned_roles) OR 'caregiver' = ANY(assigned_roles) OR 'supervisor' = ANY(assigned_roles) THEN
            assigned_prefix := 'EMP';
        ELSE
            assigned_prefix := 'USR';
        END IF;
        NEW.public_id := next_entity_public_id(assigned_prefix);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE FUNCTION assign_client_public_id() RETURNS trigger AS $$
BEGIN
    IF NEW.public_id IS NULL OR btrim(NEW.public_id) = '' THEN
        NEW.public_id := next_entity_public_id('CLI');
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE FUNCTION log_user_status_transition() RETURNS trigger AS $$
DECLARE
    event_name text;
    old_account_status text;
    old_employment_status text;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.employment_status <> 'deactivated' THEN
            RETURN NEW;
        END IF;
        event_name := 'deactivated';
    ELSIF OLD.account_status IS DISTINCT FROM NEW.account_status
       OR OLD.employment_status IS DISTINCT FROM NEW.employment_status THEN
        old_account_status := OLD.account_status;
        old_employment_status := OLD.employment_status;
        IF OLD.employment_status IS DISTINCT FROM 'deactivated'
           AND NEW.employment_status = 'deactivated' THEN
            event_name := 'deactivated';
        ELSIF OLD.employment_status = 'deactivated'
           AND NEW.employment_status IS DISTINCT FROM 'deactivated' THEN
            event_name := 'activated';
        ELSE
            event_name := 'status_changed';
        END IF;
    ELSE
        RETURN NEW;
    END IF;

    INSERT INTO user_status_history (
        email_id, event_type, previous_account_status, account_status,
        previous_employment_status, employment_status
    ) VALUES (
        NEW.email_id, event_name, old_account_status, NEW.account_status,
        old_employment_status, NEW.employment_status
    );
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER user_profiles_public_id_trigger
BEFORE INSERT ON user_profiles
FOR EACH ROW EXECUTE FUNCTION assign_user_public_id();

CREATE TRIGGER clients_public_id_trigger
BEFORE INSERT ON clients
FOR EACH ROW EXECUTE FUNCTION assign_client_public_id();

CREATE TRIGGER user_profiles_status_history_trigger
AFTER INSERT OR UPDATE OF account_status, employment_status ON user_profiles
FOR EACH ROW EXECUTE FUNCTION log_user_status_transition();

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
DROP TABLE IF EXISTS workflow_item_events;
DROP TABLE IF EXISTS workflow_items;
DROP TABLE IF EXISTS contact_inquiry_actions;
DROP TABLE IF EXISTS contact_inquiry_attempts;
DROP TABLE IF EXISTS contact_inquiry_events;
DROP TABLE IF EXISTS contact_inquiries;
DROP TABLE IF EXISTS employee_onboarding_events;
DROP TABLE IF EXISTS employee_onboarding_documents;
DROP TABLE IF EXISTS employee_onboarding;
DROP TABLE IF EXISTS onboarding_document_types;
DROP TABLE IF EXISTS user_notifications;
DROP TABLE IF EXISTS service_payments;
DROP TABLE IF EXISTS service_invoice_entries;
DROP TABLE IF EXISTS service_invoices;
DROP TABLE IF EXISTS service_entries;
DROP TABLE IF EXISTS client_communications;
DROP TABLE IF EXISTS client_authorized_contacts;
DROP TABLE IF EXISTS client_observations;
DROP TABLE IF EXISTS client_incidents;
DROP TABLE IF EXISTS medication_administration_records;
DROP TABLE IF EXISTS medication_schedules;
DROP TABLE IF EXISTS care_plan_tasks;
DROP TABLE IF EXISTS care_plans;
DROP TABLE IF EXISTS visit_events;
DROP TABLE IF EXISTS visits;
DROP TABLE IF EXISTS staff_client_assignments;
DROP TABLE IF EXISTS addresses;
DROP TABLE IF EXISTS clients;
DROP TABLE IF EXISTS user_status_history;
DROP TABLE IF EXISTS location_records;
DROP TABLE IF EXISTS user_profiles;
DROP FUNCTION IF EXISTS log_user_status_transition();
DROP FUNCTION IF EXISTS assign_client_public_id();
DROP FUNCTION IF EXISTS assign_user_public_id();
DROP FUNCTION IF EXISTS next_entity_public_id(text);
DROP SEQUENCE IF EXISTS generated_entity_id_seq;
