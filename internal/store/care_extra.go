package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/aaptha-admin-bk-app/internal/models"
)

func (s *Postgres) CreateCarePlan(ctx context.Context, item models.CarePlan) (models.CarePlan, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.CarePlan{}, fmt.Errorf("begin care plan creation: %w", err)
	}
	defer tx.Rollback()
	var lockedClientID int64
	if err := tx.QueryRowContext(ctx, `SELECT client_id FROM clients WHERE client_id = $1 FOR UPDATE`, item.ClientID).Scan(&lockedClientID); err != nil {
		if err == sql.ErrNoRows {
			return models.CarePlan{}, ErrNotFound
		}
		return models.CarePlan{}, fmt.Errorf("lock client before care plan versioning: %w", err)
	}
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM care_plans WHERE client_id = $1`, item.ClientID).Scan(&version); err != nil {
		return models.CarePlan{}, fmt.Errorf("generate care plan version: %w", err)
	}
	var effectiveFrom, effectiveUntil any
	if item.EffectiveFrom != nil {
		effectiveFrom = *item.EffectiveFrom
	}
	if item.EffectiveUntil != nil {
		effectiveUntil = *item.EffectiveUntil
	}
	row := tx.QueryRowContext(ctx, `INSERT INTO care_plans (client_id, version, title, goals, instructions, status, effective_from, effective_until, created_by_user_id)
		VALUES ($1, $2, $3, $4, $5, 'draft', $6, $7, $8)
		RETURNING care_plan_id, client_id, version, title, goals, instructions, status, effective_from, effective_until, COALESCE(created_by_user_id, 0), COALESCE(reviewed_by_user_id, 0), created_at`,
		item.ClientID, version, item.Title, item.Goals, item.Instructions, effectiveFrom, effectiveUntil, nullablePositiveID(item.CreatedByUserID))
	created, err := scanCarePlan(row)
	if err != nil {
		return models.CarePlan{}, err
	}
	created.Tasks = make([]models.CarePlanTask, 0, len(item.Tasks))
	for _, task := range item.Tasks {
		if err := tx.QueryRowContext(ctx, `INSERT INTO care_plan_tasks (care_plan_id, description, frequency, active) VALUES ($1, $2, $3, $4) RETURNING task_id`, created.ID, task.Description, task.Frequency, task.Active).Scan(&task.ID); err != nil {
			return models.CarePlan{}, fmt.Errorf("save care plan task: %w", err)
		}
		task.CarePlanID = created.ID
		created.Tasks = append(created.Tasks, task)
	}
	if err := tx.Commit(); err != nil {
		return models.CarePlan{}, fmt.Errorf("commit care plan creation: %w", err)
	}
	return created, nil
}

func (s *Postgres) ListCarePlans(ctx context.Context, clientID int64) ([]models.CarePlan, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT care_plan_id, client_id, version, title, goals, instructions, status, effective_from, effective_until,
		COALESCE(created_by_user_id, 0), COALESCE(reviewed_by_user_id, 0), created_at FROM care_plans WHERE client_id = $1 ORDER BY version DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client care plans: %w", err)
	}
	defer rows.Close()
	plans := make([]models.CarePlan, 0)
	for rows.Next() {
		plan, err := scanCarePlan(rows)
		if err != nil {
			return nil, err
		}
		plan.Tasks, err = s.listCarePlanTasks(ctx, plan.ID)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

func scanCarePlan(row rowScanner) (models.CarePlan, error) {
	var item models.CarePlan
	var effectiveFrom, effectiveUntil sql.NullTime
	err := row.Scan(&item.ID, &item.ClientID, &item.Version, &item.Title, &item.Goals, &item.Instructions, &item.Status, &effectiveFrom, &effectiveUntil, &item.CreatedByUserID, &item.ReviewedByUserID, &item.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.CarePlan{}, ErrNotFound
		}
		return models.CarePlan{}, fmt.Errorf("scan care plan: %w", err)
	}
	if effectiveFrom.Valid {
		item.EffectiveFrom = &effectiveFrom.Time
	}
	if effectiveUntil.Valid {
		item.EffectiveUntil = &effectiveUntil.Time
	}
	item.Tasks = []models.CarePlanTask{}
	return item, nil
}

func (s *Postgres) listCarePlanTasks(ctx context.Context, carePlanID int64) ([]models.CarePlanTask, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT task_id, care_plan_id, description, frequency, active FROM care_plan_tasks WHERE care_plan_id = $1 ORDER BY task_id`, carePlanID)
	if err != nil {
		return nil, fmt.Errorf("list care plan tasks: %w", err)
	}
	defer rows.Close()
	tasks := make([]models.CarePlanTask, 0)
	for rows.Next() {
		var task models.CarePlanTask
		if err := rows.Scan(&task.ID, &task.CarePlanID, &task.Description, &task.Frequency, &task.Active); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (s *Postgres) CreateAuthorizedContact(ctx context.Context, item models.AuthorizedContact) (models.AuthorizedContact, error) {
	var consent any
	if item.ConsentRecordedAt != nil {
		consent = *item.ConsentRecordedAt
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO client_authorized_contacts (client_id, name, relationship, phone, email, is_emergency, can_receive_updates, consent_recorded_at, preferred_channel, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true)
		RETURNING contact_id, client_id, name, relationship, phone, email, is_emergency, can_receive_updates, consent_recorded_at, preferred_channel, active`,
		item.ClientID, item.Name, item.Relationship, item.Phone, item.Email, item.IsEmergency, item.CanReceiveUpdates, consent, item.PreferredChannel)
	return scanAuthorizedContact(row)
}
func (s *Postgres) ListAuthorizedContacts(ctx context.Context, clientID int64) ([]models.AuthorizedContact, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT contact_id, client_id, name, relationship, phone, email, is_emergency, can_receive_updates, consent_recorded_at, preferred_channel, active FROM client_authorized_contacts WHERE client_id = $1 AND active = true ORDER BY name, contact_id`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list authorized client contacts: %w", err)
	}
	defer rows.Close()
	items := make([]models.AuthorizedContact, 0)
	for rows.Next() {
		item, err := scanAuthorizedContact(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func scanAuthorizedContact(row rowScanner) (models.AuthorizedContact, error) {
	var item models.AuthorizedContact
	var consent sql.NullTime
	err := row.Scan(&item.ID, &item.ClientID, &item.Name, &item.Relationship, &item.Phone, &item.Email, &item.IsEmergency, &item.CanReceiveUpdates, &consent, &item.PreferredChannel, &item.Active)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.AuthorizedContact{}, ErrNotFound
		}
		return models.AuthorizedContact{}, fmt.Errorf("scan authorized client contact: %w", err)
	}
	if consent.Valid {
		item.ConsentRecordedAt = &consent.Time
	}
	return item, nil
}
func (s *Postgres) HasClientContact(ctx context.Context, clientID, contactID int64) (bool, error) {
	var exists bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM client_authorized_contacts WHERE client_id = $1 AND contact_id = $2 AND active = true)`, clientID, contactID).Scan(&exists)
	return exists, err
}
func (s *Postgres) DeactivateAuthorizedContact(ctx context.Context, clientID, contactID int64) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE client_authorized_contacts SET active = false, can_receive_updates = false, updated_at = now() WHERE client_id = $1 AND contact_id = $2 AND active = true`, clientID, contactID)
	if err != nil {
		return fmt.Errorf("deactivate authorized client contact: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Postgres) CreateClientCommunication(ctx context.Context, item models.ClientCommunication) (models.ClientCommunication, error) {
	var contactID any
	if item.ContactID != nil {
		contactID = *item.ContactID
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO client_communications (client_id, contact_id, initiated_by_user_id, channel, direction, summary, outcome, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, COALESCE($8, now()))
		RETURNING communication_id, client_id, contact_id, COALESCE(initiated_by_user_id, 0), channel, direction, summary, outcome, occurred_at`,
		item.ClientID, contactID, nullablePositiveID(item.InitiatedByUserID), item.Channel, item.Direction, item.Summary, item.Outcome, nullableTimestamp(item.OccurredAt))
	return scanClientCommunication(row)
}
func (s *Postgres) ListClientCommunications(ctx context.Context, clientID int64) ([]models.ClientCommunication, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT communication_id, client_id, contact_id, COALESCE(initiated_by_user_id, 0), channel, direction, summary, outcome, occurred_at FROM client_communications WHERE client_id = $1 ORDER BY occurred_at DESC, communication_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client communications: %w", err)
	}
	defer rows.Close()
	items := make([]models.ClientCommunication, 0)
	for rows.Next() {
		item, err := scanClientCommunication(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func scanClientCommunication(row rowScanner) (models.ClientCommunication, error) {
	var item models.ClientCommunication
	var contactID sql.NullInt64
	err := row.Scan(&item.ID, &item.ClientID, &contactID, &item.InitiatedByUserID, &item.Channel, &item.Direction, &item.Summary, &item.Outcome, &item.OccurredAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.ClientCommunication{}, ErrNotFound
		}
		return models.ClientCommunication{}, fmt.Errorf("scan client communication: %w", err)
	}
	if contactID.Valid {
		item.ContactID = &contactID.Int64
	}
	return item, nil
}

func (s *Postgres) ListUserNotifications(ctx context.Context, userID int64) ([]models.UserNotification, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT notification_id, recipient_user_id, client_id, notification_type, title, message, status, created_at, read_at, acknowledged_at FROM user_notifications WHERE recipient_user_id = $1 ORDER BY created_at DESC, notification_id DESC LIMIT 200`, userID)
	if err != nil {
		return nil, fmt.Errorf("list user notifications: %w", err)
	}
	defer rows.Close()
	items := make([]models.UserNotification, 0)
	for rows.Next() {
		var item models.UserNotification
		var clientID sql.NullInt64
		var readAt, acknowledgedAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.RecipientID, &clientID, &item.Type, &item.Title, &item.Message, &item.Status, &item.CreatedAt, &readAt, &acknowledgedAt); err != nil {
			return nil, err
		}
		if clientID.Valid {
			item.ClientID = &clientID.Int64
		}
		if readAt.Valid {
			item.ReadAt = &readAt.Time
		}
		if acknowledgedAt.Valid {
			item.AcknowledgedAt = &acknowledgedAt.Time
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (s *Postgres) UpdateNotificationStatus(ctx context.Context, userID, notificationID int64, status string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE user_notifications SET status = $3, read_at = CASE WHEN $3 IN ('read', 'acknowledged') THEN COALESCE(read_at, now()) ELSE read_at END,
		acknowledged_at = CASE WHEN $3 = 'acknowledged' THEN COALESCE(acknowledged_at, now()) ELSE acknowledged_at END WHERE recipient_user_id = $1 AND notification_id = $2`, userID, notificationID, status)
	if err != nil {
		return fmt.Errorf("update notification status: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Postgres) CreateInAppNotification(ctx context.Context, item models.UserNotification, dedupeKey string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO user_notifications (recipient_user_id, client_id, notification_type, title, message, dedupe_key)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')) ON CONFLICT (dedupe_key) DO NOTHING`, item.RecipientID, nullablePositiveIDPtr(item.ClientID), item.Type, item.Title, item.Message, dedupeKey)
	if err != nil {
		return fmt.Errorf("create in-app notification: %w", err)
	}
	return nil
}

func (s *Postgres) ListClientsForStaff(ctx context.Context, userID int64) ([]models.Client, error) {
	columns := "c." + strings.ReplaceAll(clientColumns, ", ", ", c.")
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT `+columns+` FROM clients c JOIN staff_client_assignments a ON a.client_id = c.client_id
		WHERE a.user_id = $1 AND a.status = 'active' AND a.starts_at <= now() AND (a.ends_at IS NULL OR a.ends_at >= now())
		ORDER BY c.full_name, c.client_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list assigned client profiles: %w", err)
	}
	defer rows.Close()
	items := make([]models.Client, 0)
	for rows.Next() {
		item, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Postgres) HasClientAddress(ctx context.Context, clientID int64, addressID string) (bool, error) {
	var exists bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM addresses WHERE client_id = $1 AND address_id = $2)`, clientID, addressID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("verify client visit address: %w", err)
	}
	return exists, nil
}

func (s *Postgres) SetCarePlanStatus(ctx context.Context, clientID, carePlanID, reviewerID int64, status string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin care plan review: %w", err)
	}
	defer tx.Rollback()
	var currentStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM care_plans WHERE care_plan_id = $1 AND client_id = $2 FOR UPDATE`, carePlanID, clientID).Scan(&currentStatus); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("lock care plan for review: %w", err)
	}
	if currentStatus == "superseded" || currentStatus == "archived" {
		return ErrConflict
	}
	if status == "active" {
		if _, err := tx.ExecContext(ctx, `UPDATE care_plans SET status = 'superseded', updated_at = now() WHERE client_id = $1 AND status = 'active' AND care_plan_id <> $2`, clientID, carePlanID); err != nil {
			return fmt.Errorf("supersede prior active care plan: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE care_plans SET status = $3, reviewed_by_user_id = $4, updated_at = now() WHERE care_plan_id = $1 AND client_id = $2`, carePlanID, clientID, status, nullablePositiveID(reviewerID)); err != nil {
		return fmt.Errorf("save care plan review: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit care plan review: %w", err)
	}
	return nil
}
