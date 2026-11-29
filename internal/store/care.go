package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/models"
)

func (s *Postgres) CreateStaffAssignment(ctx context.Context, item models.StaffClientAssignment) (models.StaffClientAssignment, error) {
	row := s.DB.QueryRowContext(ctx, `INSERT INTO staff_client_assignments
		(client_id, user_id, assigned_by_user_id, assignment_role, status, starts_at, ends_at)
		VALUES ($1, $2, $3, $4, $5, COALESCE($6, now()), $7)
		RETURNING assignment_id, client_id, user_id, COALESCE(assigned_by_user_id, 0), assignment_role, status, starts_at, ends_at, created_at`,
		item.ClientID, item.UserID, nullablePositiveID(item.AssignedByUserID), item.Role, item.Status,
		nullableTimestamp(item.StartsAt), nullableTimestamp(item.EndsAt))
	return scanStaffAssignment(row)
}

func nullablePositiveID(id int64) any {
	if id < 0 {
		return nil
	}
	return id
}

func nullablePositiveIDPtr(id *int64) any {
	if id == nil || *id < 0 {
		return nil
	}
	return *id
}

func nullableTimestamp(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func scanStaffAssignment(row rowScanner) (models.StaffClientAssignment, error) {
	var item models.StaffClientAssignment
	var endsAt sql.NullTime
	err := row.Scan(&item.ID, &item.ClientID, &item.UserID, &item.AssignedByUserID, &item.Role, &item.Status, &item.StartsAt, &endsAt, &item.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.StaffClientAssignment{}, ErrNotFound
		}
		return models.StaffClientAssignment{}, fmt.Errorf("scan staff assignment: %w", err)
	}
	if endsAt.Valid {
		item.EndsAt = endsAt.Time
	}
	return item, nil
}

func (s *Postgres) ListStaffAssignments(ctx context.Context, clientID int64) ([]models.StaffClientAssignment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT assignment_id, client_id, user_id, COALESCE(assigned_by_user_id, 0), assignment_role, status, starts_at, ends_at, created_at
		FROM staff_client_assignments WHERE client_id = $1 ORDER BY status, starts_at DESC, assignment_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client staff assignments: %w", err)
	}
	defer rows.Close()
	items := make([]models.StaffClientAssignment, 0)
	for rows.Next() {
		item, err := scanStaffAssignment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Postgres) EndStaffAssignment(ctx context.Context, assignmentID int64) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE staff_client_assignments SET status = 'ended', ends_at = COALESCE(ends_at, now()), updated_at = now()
		WHERE assignment_id = $1 AND status <> 'ended'`, assignmentID)
	if err != nil {
		return fmt.Errorf("end staff client assignment: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check ended staff assignment: %w", err)
	}
	if count == 0 {
		var exists bool
		if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM staff_client_assignments WHERE assignment_id = $1)`, assignmentID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return ErrConflict
	}
	return nil
}

func (s *Postgres) CreateVisit(ctx context.Context, item models.Visit) (models.Visit, error) {
	var addressID any
	if item.AddressID != "" {
		addressID = item.AddressID
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.Visit{}, fmt.Errorf("begin visit creation: %w", err)
	}
	defer tx.Rollback()
	created, err := scanVisit(tx.QueryRowContext(ctx, `INSERT INTO visits
		(client_id, assigned_user_id, created_by_user_id, address_id, service_type, scheduled_start, scheduled_end, status, handoff_notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, COALESCE(NULLIF($8, ''), 'scheduled'), $9)
		RETURNING visit_id, client_id, assigned_user_id, COALESCE(created_by_user_id, 0), COALESCE(address_id, ''), service_type,
		scheduled_start, scheduled_end, actual_start, actual_end, status, handoff_notes, created_at, updated_at`,
		item.ClientID, item.AssignedUserID, nullablePositiveID(item.CreatedByUserID), addressID, item.ServiceType,
		item.ScheduledStart, item.ScheduledEnd, item.Status, item.HandoffNotes))
	if err != nil {
		return models.Visit{}, err
	}
	if err := syncVisitWorkflowItem(ctx, tx, created, item.CreatedByUserID); err != nil {
		return models.Visit{}, err
	}
	if err := tx.Commit(); err != nil {
		return models.Visit{}, fmt.Errorf("commit visit creation: %w", err)
	}
	return created, nil
}

func (s *Postgres) ListVisits(ctx context.Context, clientID, assignedUserID int64) ([]models.Visit, error) {
	query := `SELECT visit_id, client_id, assigned_user_id, COALESCE(created_by_user_id, 0), COALESCE(address_id, ''), service_type,
		scheduled_start, scheduled_end, actual_start, actual_end, status, handoff_notes, created_at, updated_at FROM visits WHERE true`
	args := []any{}
	if clientID >= 0 {
		args = append(args, clientID)
		query += fmt.Sprintf(" AND client_id = $%d", len(args))
	}
	if assignedUserID >= 0 {
		args = append(args, assignedUserID)
		query += fmt.Sprintf(" AND assigned_user_id = $%d", len(args))
	}
	query += ` ORDER BY scheduled_start DESC, visit_id DESC`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list care visits: %w", err)
	}
	defer rows.Close()
	items := make([]models.Visit, 0)
	for rows.Next() {
		item, err := scanVisit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Postgres) GetVisit(ctx context.Context, visitID int64) (models.Visit, error) {
	return scanVisit(s.DB.QueryRowContext(ctx, `SELECT visit_id, client_id, assigned_user_id, COALESCE(created_by_user_id, 0), COALESCE(address_id, ''), service_type,
		scheduled_start, scheduled_end, actual_start, actual_end, status, handoff_notes, created_at, updated_at FROM visits WHERE visit_id = $1`, visitID))
}

func scanVisit(row rowScanner) (models.Visit, error) {
	var item models.Visit
	var actualStart, actualEnd sql.NullTime
	err := row.Scan(&item.ID, &item.ClientID, &item.AssignedUserID, &item.CreatedByUserID, &item.AddressID, &item.ServiceType,
		&item.ScheduledStart, &item.ScheduledEnd, &actualStart, &actualEnd, &item.Status, &item.HandoffNotes, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.Visit{}, ErrNotFound
		}
		return models.Visit{}, fmt.Errorf("scan care visit: %w", err)
	}
	if actualStart.Valid {
		item.ActualStart = &actualStart.Time
	}
	if actualEnd.Valid {
		item.ActualEnd = &actualEnd.Time
	}
	return item, nil
}

func (s *Postgres) UpdateVisitStatus(ctx context.Context, visitID, actorID int64, status, notes string, details map[string]any) (models.Visit, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.Visit{}, fmt.Errorf("begin visit status update: %w", err)
	}
	defer tx.Rollback()
	var previousStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM visits WHERE visit_id = $1 FOR UPDATE`, visitID).Scan(&previousStatus); err != nil {
		if err == sql.ErrNoRows {
			return models.Visit{}, ErrNotFound
		}
		return models.Visit{}, fmt.Errorf("lock visit for status update: %w", err)
	}
	allowed := map[string]map[string]bool{
		"scheduled":   {"confirmed": true, "in_progress": true, "missed": true, "cancelled": true},
		"confirmed":   {"in_progress": true, "missed": true, "cancelled": true},
		"in_progress": {"completed": true},
	}
	if !allowed[previousStatus][status] {
		return models.Visit{}, ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE visits SET status = $2,
		actual_start = CASE WHEN $2 = 'in_progress' THEN COALESCE(actual_start, now()) ELSE actual_start END,
		actual_end = CASE WHEN $2 IN ('completed', 'missed', 'cancelled') AND actual_start IS NOT NULL THEN now() ELSE actual_end END,
		handoff_notes = CASE WHEN $3 <> '' THEN $3 ELSE handoff_notes END, updated_at = now() WHERE visit_id = $1`, visitID, status, strings.TrimSpace(notes)); err != nil {
		return models.Visit{}, fmt.Errorf("update visit status: %w", err)
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return models.Visit{}, fmt.Errorf("encode visit event details: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO visit_events (visit_id, actor_user_id, event_type, details) VALUES ($1, $2, $3, $4::jsonb)`, visitID, nullablePositiveID(actorID), visitEventType(status), string(encoded)); err != nil {
		return models.Visit{}, fmt.Errorf("record visit event: %w", err)
	}
	item, err := scanVisit(tx.QueryRowContext(ctx, `SELECT visit_id, client_id, assigned_user_id, COALESCE(created_by_user_id, 0), COALESCE(address_id, ''), service_type,
		scheduled_start, scheduled_end, actual_start, actual_end, status, handoff_notes, created_at, updated_at FROM visits WHERE visit_id = $1`, visitID))
	if err != nil {
		return models.Visit{}, err
	}
	if err := syncVisitWorkflowItem(ctx, tx, item, actorID); err != nil {
		return models.Visit{}, err
	}
	if err := tx.Commit(); err != nil {
		return models.Visit{}, fmt.Errorf("commit visit status update: %w", err)
	}
	return item, nil
}

func visitEventType(status string) string {
	switch status {
	case "confirmed":
		return "confirmed"
	case "in_progress":
		return "check_in"
	case "completed":
		return "check_out"
	case "missed":
		return "missed"
	case "cancelled":
		return "cancelled"
	default:
		return "note"
	}
}

func (s *Postgres) CreateMedicationSchedule(ctx context.Context, item models.MedicationSchedule) (models.MedicationSchedule, error) {
	var endsOn any
	if item.EndsOn != nil {
		endsOn = *item.EndsOn
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO medication_schedules
		(client_id, medication_name, dose, route, schedule_text, instructions, starts_on, ends_on, status, entered_by_user_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE(NULLIF($9, ''), 'active'), $10)
		RETURNING medication_schedule_id, client_id, medication_name, dose, route, schedule_text, instructions, starts_on, ends_on, status, COALESCE(entered_by_user_id, 0), created_at`,
		item.ClientID, item.MedicationName, item.Dose, item.Route, item.Schedule, item.Instructions, item.StartsOn, endsOn, item.Status, nullablePositiveID(item.EnteredByUserID))
	return scanMedicationSchedule(row)
}

func (s *Postgres) UpdateMedicationScheduleStatus(ctx context.Context, clientID, scheduleID int64, status string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE medication_schedules SET status = $3, updated_at = now()
		WHERE client_id = $1 AND medication_schedule_id = $2 AND status <> 'ended'`, clientID, scheduleID, status)
	if err != nil {
		return fmt.Errorf("update medication schedule status: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrConflict
	}
	return nil
}

func (s *Postgres) ListMedicationSchedules(ctx context.Context, clientID int64) ([]models.MedicationSchedule, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT medication_schedule_id, client_id, medication_name, dose, route, schedule_text, instructions,
		starts_on, ends_on, status, COALESCE(entered_by_user_id, 0), created_at FROM medication_schedules WHERE client_id = $1
		ORDER BY starts_on DESC, medication_schedule_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list medication schedules: %w", err)
	}
	defer rows.Close()
	items := make([]models.MedicationSchedule, 0)
	for rows.Next() {
		item, err := scanMedicationSchedule(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanMedicationSchedule(row rowScanner) (models.MedicationSchedule, error) {
	var item models.MedicationSchedule
	var endsOn sql.NullTime
	err := row.Scan(&item.ID, &item.ClientID, &item.MedicationName, &item.Dose, &item.Route, &item.Schedule, &item.Instructions,
		&item.StartsOn, &endsOn, &item.Status, &item.EnteredByUserID, &item.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.MedicationSchedule{}, ErrNotFound
		}
		return models.MedicationSchedule{}, fmt.Errorf("scan medication schedule: %w", err)
	}
	if endsOn.Valid {
		item.EndsOn = &endsOn.Time
	}
	return item, nil
}

func (s *Postgres) RecordMedicationAdministration(ctx context.Context, item models.MedicationAdministration) (models.MedicationAdministration, error) {
	row := s.DB.QueryRowContext(ctx, `INSERT INTO medication_administration_records
		(medication_schedule_id, client_id, visit_id, administered_by_user_id, scheduled_at, outcome, notes)
		SELECT medication_schedule_id, client_id, $3, $4, $5, $6, $7 FROM medication_schedules
		WHERE medication_schedule_id = $1 AND client_id = $2 AND status = 'active'
		AND ($3 IS NULL OR EXISTS (SELECT 1 FROM visits v WHERE v.visit_id = $3 AND v.client_id = $2))
		RETURNING administration_id, medication_schedule_id, client_id, visit_id, COALESCE(administered_by_user_id, 0), scheduled_at, recorded_at, outcome, notes`,
		item.MedicationScheduleID, item.ClientID, nullablePositiveIDPtr(item.VisitID), nullablePositiveID(item.AdministeredByUserID), item.ScheduledAt, item.Outcome, item.Notes)
	return scanMedicationAdministration(row)
}

func (s *Postgres) ListMedicationAdministrations(ctx context.Context, clientID int64) ([]models.MedicationAdministration, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT administration_id, medication_schedule_id, client_id, visit_id,
		COALESCE(administered_by_user_id, 0), scheduled_at, recorded_at, outcome, notes
		FROM medication_administration_records WHERE client_id = $1 ORDER BY scheduled_at DESC, administration_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list medication administration records: %w", err)
	}
	defer rows.Close()
	items := make([]models.MedicationAdministration, 0)
	for rows.Next() {
		item, err := scanMedicationAdministration(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanMedicationAdministration(row rowScanner) (models.MedicationAdministration, error) {
	var item models.MedicationAdministration
	var visitID sql.NullInt64
	err := row.Scan(&item.ID, &item.MedicationScheduleID, &item.ClientID, &visitID, &item.AdministeredByUserID,
		&item.ScheduledAt, &item.RecordedAt, &item.Outcome, &item.Notes)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.MedicationAdministration{}, ErrNotFound
		}
		return models.MedicationAdministration{}, fmt.Errorf("scan medication administration record: %w", err)
	}
	if visitID.Valid {
		item.VisitID = &visitID.Int64
	}
	return item, nil
}

func (s *Postgres) CreateClientIncident(ctx context.Context, item models.ClientIncident) (models.ClientIncident, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.ClientIncident{}, fmt.Errorf("begin incident report: %w", err)
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `INSERT INTO client_incidents
		(client_id, visit_id, reported_by_user_id, assigned_to_user_id, incident_type, severity, description, immediate_actions, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE($9, now()))
		RETURNING incident_id, client_id, visit_id, COALESCE(reported_by_user_id, 0), assigned_to_user_id, incident_type, severity,
		description, immediate_actions, status, occurred_at, resolved_at, created_at`, item.ClientID, nullablePositiveIDPtr(item.VisitID),
		nullablePositiveID(item.ReportedByUserID), nullablePositiveIDPtr(item.AssignedToUserID), item.Type, item.Severity,
		item.Description, item.ImmediateActions, nullableTimestamp(item.OccurredAt))
	created, err := scanClientIncident(row)
	if err != nil {
		return models.ClientIncident{}, err
	}
	if err := syncIncidentWorkflowItem(ctx, tx, created, item.ReportedByUserID); err != nil {
		return models.ClientIncident{}, err
	}
	if item.Severity == "high" || item.Severity == "critical" {
		title := "High-priority client incident reported"
		if item.Severity == "critical" {
			title = "Critical client incident reported"
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO user_notifications (recipient_user_id, client_id, notification_type, title, message, dedupe_key)
			SELECT a.user_id, $1, 'incident', $2, $3, 'incident:' || $4::text || ':' || a.user_id::text
			FROM staff_client_assignments a WHERE a.client_id = $1 AND a.assignment_role = 'supervisor' AND a.status = 'active'
			AND a.starts_at <= now() AND (a.ends_at IS NULL OR a.ends_at >= now())
			ON CONFLICT (dedupe_key) DO NOTHING`, item.ClientID, title, item.Type+" ("+item.Severity+")", created.ID)
		if err != nil {
			return models.ClientIncident{}, fmt.Errorf("notify assigned supervisors about incident: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return models.ClientIncident{}, fmt.Errorf("commit incident report: %w", err)
	}
	return created, nil
}

func (s *Postgres) ListClientIncidents(ctx context.Context, clientID int64) ([]models.ClientIncident, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT incident_id, client_id, visit_id, COALESCE(reported_by_user_id, 0), assigned_to_user_id,
		incident_type, severity, description, immediate_actions, status, occurred_at, resolved_at, created_at
		FROM client_incidents WHERE client_id = $1 ORDER BY occurred_at DESC, incident_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client incidents: %w", err)
	}
	defer rows.Close()
	items := make([]models.ClientIncident, 0)
	for rows.Next() {
		item, err := scanClientIncident(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanClientIncident(row rowScanner) (models.ClientIncident, error) {
	var item models.ClientIncident
	var visitID, assignedID sql.NullInt64
	var resolvedAt sql.NullTime
	err := row.Scan(&item.ID, &item.ClientID, &visitID, &item.ReportedByUserID, &assignedID, &item.Type, &item.Severity,
		&item.Description, &item.ImmediateActions, &item.Status, &item.OccurredAt, &resolvedAt, &item.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.ClientIncident{}, ErrNotFound
		}
		return models.ClientIncident{}, fmt.Errorf("scan client incident: %w", err)
	}
	if visitID.Valid {
		item.VisitID = &visitID.Int64
	}
	if assignedID.Valid {
		item.AssignedToUserID = &assignedID.Int64
	}
	if resolvedAt.Valid {
		item.ResolvedAt = &resolvedAt.Time
	}
	return item, nil
}

func (s *Postgres) UpdateIncidentStatus(ctx context.Context, clientID, incidentID, actorID int64, status string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin incident status update: %w", err)
	}
	defer tx.Rollback()
	var previousStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM client_incidents WHERE incident_id = $1 AND client_id = $2 FOR UPDATE`, incidentID, clientID).Scan(&previousStatus); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("lock incident for status update: %w", err)
	}
	if previousStatus == status {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE client_incidents SET status = $3,
		resolved_at = CASE WHEN $3 = 'resolved' THEN COALESCE(resolved_at, now()) ELSE NULL END, updated_at = now()
		WHERE incident_id = $1 AND client_id = $2`, incidentID, clientID, status); err != nil {
		return fmt.Errorf("update incident status: %w", err)
	}
	incident, err := scanClientIncident(tx.QueryRowContext(ctx, `SELECT incident_id, client_id, visit_id, COALESCE(reported_by_user_id, 0), assigned_to_user_id,
		incident_type, severity, description, immediate_actions, status, occurred_at, resolved_at, created_at FROM client_incidents WHERE incident_id = $1`, incidentID))
	if err != nil {
		return err
	}
	if err := syncIncidentWorkflowItem(ctx, tx, incident, actorID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit incident status update: %w", err)
	}
	return nil
}

func (s *Postgres) CreateClientObservation(ctx context.Context, item models.ClientObservation) (models.ClientObservation, error) {
	row := s.DB.QueryRowContext(ctx, `INSERT INTO client_observations
		(client_id, visit_id, recorded_by_user_id, observation_type, numeric_value, text_value, unit, notes, observed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE($9, now()))
		RETURNING observation_id, client_id, visit_id, COALESCE(recorded_by_user_id, 0), observation_type, numeric_value, text_value, unit, notes, observed_at`,
		item.ClientID, nullablePositiveIDPtr(item.VisitID), nullablePositiveID(item.RecordedByUserID), item.Type, item.NumericValue,
		item.TextValue, item.Unit, item.Notes, nullableTimestamp(item.ObservedAt))
	return scanClientObservation(row)
}

func (s *Postgres) ListClientObservations(ctx context.Context, clientID int64) ([]models.ClientObservation, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT observation_id, client_id, visit_id, COALESCE(recorded_by_user_id, 0), observation_type,
		numeric_value, text_value, unit, notes, observed_at FROM client_observations WHERE client_id = $1 ORDER BY observed_at DESC, observation_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client observations: %w", err)
	}
	defer rows.Close()
	items := make([]models.ClientObservation, 0)
	for rows.Next() {
		item, err := scanClientObservation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanClientObservation(row rowScanner) (models.ClientObservation, error) {
	var item models.ClientObservation
	var visitID sql.NullInt64
	var numeric sql.NullFloat64
	err := row.Scan(&item.ID, &item.ClientID, &visitID, &item.RecordedByUserID, &item.Type, &numeric, &item.TextValue, &item.Unit, &item.Notes, &item.ObservedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.ClientObservation{}, ErrNotFound
		}
		return models.ClientObservation{}, fmt.Errorf("scan client observation: %w", err)
	}
	if visitID.Valid {
		item.VisitID = &visitID.Int64
	}
	if numeric.Valid {
		item.NumericValue = &numeric.Float64
	}
	return item, nil
}

func syncVisitWorkflowItem(ctx context.Context, tx *sql.Tx, visit models.Visit, actorID int64) error {
	workflowStatus := map[string]string{
		"scheduled": "scheduled", "confirmed": "scheduled", "in_progress": "in_progress",
		"completed": "completed", "missed": "closed", "cancelled": "cancelled",
	}[visit.Status]
	if workflowStatus == "" {
		return fmt.Errorf("unsupported visit status %q", visit.Status)
	}
	var workflowID int64
	var previousStatus string
	var previousAssignee sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT workflow_item_id, status, assigned_to_user_id FROM workflow_items
		WHERE item_kind = 'task' AND source_type = 'care_visit' AND source_id = $1
		ORDER BY workflow_item_id LIMIT 1 FOR UPDATE`, visit.ID).Scan(&workflowID, &previousStatus, &previousAssignee)
	var eventActor *int64
	if actorID > 0 {
		eventActor = &actorID
	}
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `INSERT INTO workflow_items
			(item_kind, title, description, status, priority, assigned_to_user_id, created_by_user_id, source_type, source_id, due_at, scheduled_at, completed_at)
			VALUES ('task', 'Care visit', '', $2, 'normal', $3, $4, 'care_visit', $1, $5, $6,
				CASE WHEN $2 = 'completed' THEN now() ELSE NULL END) RETURNING workflow_item_id`,
			visit.ID, workflowStatus, visit.AssignedUserID, nullablePositiveID(visit.CreatedByUserID), visit.ScheduledEnd, visit.ScheduledStart).Scan(&workflowID)
		if err != nil {
			return fmt.Errorf("create care visit workflow item: %w", err)
		}
		return addWorkflowEvent(ctx, tx, workflowID, eventActor, "created", map[string]any{
			"sourceType": "care_visit", "sourceId": visit.ID, "sourceStatus": visit.Status, "assignedToUserId": visit.AssignedUserID,
		})
	}
	if err != nil {
		return fmt.Errorf("load care visit workflow item: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_items SET status = $2, assigned_to_user_id = $3,
		due_at = $4, scheduled_at = $5,
		completed_at = CASE WHEN $2 = 'completed' THEN COALESCE(completed_at, now()) ELSE NULL END,
		updated_at = now() WHERE workflow_item_id = $1`, workflowID, workflowStatus, visit.AssignedUserID, visit.ScheduledEnd, visit.ScheduledStart); err != nil {
		return fmt.Errorf("sync care visit workflow item: %w", err)
	}
	if previousStatus != workflowStatus {
		if err := addWorkflowEvent(ctx, tx, workflowID, eventActor, "source_status_changed", map[string]any{
			"from": previousStatus, "to": workflowStatus, "sourceStatus": visit.Status,
		}); err != nil {
			return err
		}
	}
	if !previousAssignee.Valid || previousAssignee.Int64 != visit.AssignedUserID {
		if err := addWorkflowEvent(ctx, tx, workflowID, eventActor, "assigned", map[string]any{"assignedToUserId": visit.AssignedUserID}); err != nil {
			return err
		}
	}
	return nil
}

func syncIncidentWorkflowItem(ctx context.Context, tx *sql.Tx, incident models.ClientIncident, actorID int64) error {
	workflowStatus := map[string]string{"open": "open", "reviewing": "in_progress", "resolved": "completed"}[incident.Status]
	if workflowStatus == "" {
		return fmt.Errorf("unsupported incident status %q", incident.Status)
	}
	priority := map[string]string{"low": "normal", "medium": "normal", "high": "high", "critical": "urgent"}[incident.Severity]
	if priority == "" {
		priority = "normal"
	}
	var eventActor *int64
	if actorID > 0 {
		eventActor = &actorID
	}
	var workflowID int64
	var previousStatus string
	err := tx.QueryRowContext(ctx, `SELECT workflow_item_id, status FROM workflow_items
		WHERE item_kind = 'task' AND source_type = 'client_incident' AND source_id = $1
		ORDER BY workflow_item_id LIMIT 1 FOR UPDATE`, incident.ID).Scan(&workflowID, &previousStatus)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `INSERT INTO workflow_items
			(item_kind, title, description, status, priority, source_type, source_id, completed_at)
			VALUES ('task', 'Review client incident', '', $2, $3, 'client_incident', $1,
				CASE WHEN $2 = 'completed' THEN now() ELSE NULL END) RETURNING workflow_item_id`,
			incident.ID, workflowStatus, priority).Scan(&workflowID)
		if err != nil {
			return fmt.Errorf("create incident workflow item: %w", err)
		}
		return addWorkflowEvent(ctx, tx, workflowID, eventActor, "created", map[string]any{
			"sourceType": "client_incident", "sourceId": incident.ID, "sourceStatus": incident.Status,
		})
	}
	if err != nil {
		return fmt.Errorf("load incident workflow item: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_items SET status = $2, priority = $3,
		completed_at = CASE WHEN $2 = 'completed' THEN COALESCE(completed_at, now()) ELSE NULL END,
		updated_at = now() WHERE workflow_item_id = $1`, workflowID, workflowStatus, priority); err != nil {
		return fmt.Errorf("sync incident workflow item: %w", err)
	}
	if previousStatus != workflowStatus {
		return addWorkflowEvent(ctx, tx, workflowID, eventActor, "source_status_changed", map[string]any{
			"from": previousStatus, "to": workflowStatus, "sourceStatus": incident.Status,
		})
	}
	return nil
}
