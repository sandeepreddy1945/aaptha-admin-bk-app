package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aaptha-admin-bk-app/internal/models"
)

const inquiryColumns = `inquiry_id, customer_name, email, phone, query_text, preferred_channel, status, closed_reason, assigned_to_user_id, contact_attempt_count, unanswered_attempts, created_at, updated_at`

func scanInquiry(row rowScanner) (models.ContactInquiry, error) {
	var x models.ContactInquiry
	var closed sql.NullString
	var assigned sql.NullInt64
	err := row.Scan(&x.ID, &x.CustomerName, &x.Email, &x.Phone, &x.Query, &x.PreferredChannel, &x.Status, &closed, &assigned, &x.ContactAttemptCount, &x.UnansweredAttempts, &x.CreatedAt, &x.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return x, ErrNotFound
		}
		return x, fmt.Errorf("scan contact inquiry: %w", err)
	}
	x.ClosedReason = closed.String
	if assigned.Valid {
		x.AssignedToUserID = &assigned.Int64
	}
	return x, nil
}
func (s *Postgres) CreateContactInquiry(ctx context.Context, x models.ContactInquiry) (models.ContactInquiry, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	x, err = scanInquiry(tx.QueryRowContext(ctx, `INSERT INTO contact_inquiries(customer_name,email,phone,query_text,preferred_channel) VALUES($1,$2,$3,$4,$5) RETURNING `+inquiryColumns, x.CustomerName, x.Email, x.Phone, x.Query, x.PreferredChannel))
	if err != nil {
		return x, err
	}
	if err = addInquiryEvent(ctx, tx, x.ID, nil, "created", map[string]any{"source": "website"}); err != nil {
		return x, err
	}
	var workflowID int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO workflow_items(item_kind,title,description,status,priority,source_type,source_id) VALUES('task',$1,$2,'open','normal','contact_inquiry',$3) RETURNING workflow_item_id`, "Website inquiry: "+x.CustomerName, x.Query, x.ID).Scan(&workflowID); err != nil {
		return x, err
	}
	if err = addWorkflowEvent(ctx, tx, workflowID, nil, "created", map[string]any{"sourceType": "contact_inquiry", "sourceId": x.ID}); err != nil {
		return x, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO user_notifications(recipient_user_id,notification_type,title,message,dedupe_key)
	 SELECT u.user_id,'contact_inquiry','New website inquiry','A customer inquiry is ready for triage.','contact-inquiry:'||$1::text||':'||u.user_id::text FROM user_profiles u
	 WHERE u.account_status='approved' AND u.employment_status='active' AND EXISTS(SELECT 1 FROM unnest(regexp_split_to_array(lower(u.role),'[[:space:]]*,[[:space:]]*')) AS roles(role) WHERE role IN('admin','hr')) ON CONFLICT(dedupe_key) DO NOTHING`, x.ID)
	if err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return x, nil
}
func (s *Postgres) GetContactInquiry(ctx context.Context, id int64) (models.ContactInquiry, error) {
	x, err := scanInquiry(s.DB.QueryRowContext(ctx, `SELECT `+inquiryColumns+` FROM contact_inquiries WHERE inquiry_id=$1`, id))
	if err != nil {
		return x, err
	}
	x.Actions, err = s.inquiryActions(ctx, id)
	if err != nil {
		return x, err
	}
	x.Attempts, err = s.inquiryAttempts(ctx, id)
	if err != nil {
		return x, err
	}
	x.Events, err = s.inquiryEvents(ctx, id)
	return x, err
}
func (s *Postgres) ListContactInquiries(ctx context.Context, status string, assignee *int64) ([]models.ContactInquiry, error) {
	q := `SELECT ` + inquiryColumns + ` FROM contact_inquiries WHERE true`
	args := []any{}
	if status != "" {
		args = append(args, status)
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if assignee != nil {
		args = append(args, *assignee)
		q += fmt.Sprintf(" AND assigned_to_user_id=$%d", len(args))
	}
	q += ` ORDER BY updated_at DESC,inquiry_id DESC LIMIT 200`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		x, e := scanInquiry(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, x.ID)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	items := make([]models.ContactInquiry, 0, len(ids))
	for _, id := range ids {
		x, e := s.GetContactInquiry(ctx, id)
		if e != nil {
			return nil, e
		}
		items = append(items, x)
	}
	return items, nil
}
func (s *Postgres) IsEligibleInquiryAssignee(ctx context.Context, id int64, supervisor bool) (bool, error) {
	roles := `ARRAY['admin','hr']::text[]`
	if supervisor {
		roles = `ARRAY['supervisor']::text[]`
	}
	var ok bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM user_profiles u WHERE u.user_id=$1 AND u.account_status='approved' AND u.employment_status='active' AND regexp_split_to_array(lower(u.role),'[[:space:]]*,[[:space:]]*') && `+roles+`)`, id).Scan(&ok)
	return ok, err
}
func (s *Postgres) AssignContactInquiry(ctx context.Context, id, actor int64, assignee *int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM contact_inquiries WHERE inquiry_id=$1 FOR UPDATE`, id).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if status == "closed" {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE contact_inquiries SET assigned_to_user_id=$2,updated_at=now() WHERE inquiry_id=$1`, id, assignee); err != nil {
		return err
	}
	if err = addInquiryEvent(ctx, tx, id, &actor, "assigned", map[string]any{"assignedToUserId": assignee}); err != nil {
		return err
	}
	if err = syncInquiryWorkflowAssignee(ctx, tx, id, actor, assignee); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Postgres) UpdateContactInquiryStatus(ctx context.Context, id, actor int64, status, reason string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prev string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM contact_inquiries WHERE inquiry_id=$1 FOR UPDATE`, id).Scan(&prev); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	allowed := map[string]map[string]bool{"new": {"in_progress": true, "closed": true}, "in_progress": {"awaiting_customer": true, "visit_scheduled": true, "closed": true}, "awaiting_customer": {"in_progress": true, "visit_scheduled": true, "closed": true}, "visit_scheduled": {"in_progress": true, "closed": true}}
	if prev == "closed" || !allowed[prev][status] {
		return ErrConflict
	}
	var close any
	if status == "closed" {
		close = reason
	}
	if _, err = tx.ExecContext(ctx, `UPDATE contact_inquiries SET status=$2,closed_reason=$3,updated_at=now() WHERE inquiry_id=$1`, id, status, close); err != nil {
		return err
	}
	if err = addInquiryEvent(ctx, tx, id, &actor, "status_changed", map[string]any{"from": prev, "to": status, "closedReason": reason}); err != nil {
		return err
	}
	if err = syncInquiryWorkflowStatus(ctx, tx, id, actor, status); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Postgres) RecordContactAttempt(ctx context.Context, id, actor int64, input models.ContactAttemptInput) (models.ContactInquiry, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.ContactInquiry{}, err
	}
	defer tx.Rollback()
	var status string
	var total, unanswered int
	if err = tx.QueryRowContext(ctx, `SELECT status,contact_attempt_count,unanswered_attempts FROM contact_inquiries WHERE inquiry_id=$1 FOR UPDATE`, id).Scan(&status, &total, &unanswered); err != nil {
		if err == sql.ErrNoRows {
			return models.ContactInquiry{}, ErrNotFound
		}
		return models.ContactInquiry{}, err
	}
	if status == "closed" {
		return models.ContactInquiry{}, ErrConflict
	}
	total++
	if input.Result == "reached" {
		unanswered = 0
	} else {
		unanswered++
	}
	next, reason := status, ""
	if status == "new" {
		next = "in_progress"
	}
	if unanswered >= 3 {
		next, reason = "closed", "unreachable"
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO contact_inquiry_attempts(inquiry_id,actor_user_id,channel,result,notes,attempt_number) VALUES($1,$2,$3,$4,$5,$6)`, id, actor, input.Channel, input.Result, input.Notes, total); err != nil {
		return models.ContactInquiry{}, err
	}
	var closed any
	if reason != "" {
		closed = reason
	}
	if _, err = tx.ExecContext(ctx, `UPDATE contact_inquiries SET status=$2,closed_reason=$3,contact_attempt_count=$4,unanswered_attempts=$5,last_contact_at=now(),updated_at=now() WHERE inquiry_id=$1`, id, next, closed, total, unanswered); err != nil {
		return models.ContactInquiry{}, err
	}
	if err = addInquiryEvent(ctx, tx, id, &actor, "contact_attempt", map[string]any{"channel": input.Channel, "result": input.Result, "attemptNumber": total, "unansweredAttempts": unanswered}); err != nil {
		return models.ContactInquiry{}, err
	}
	if next != status {
		if err = addInquiryEvent(ctx, tx, id, &actor, "status_changed", map[string]any{"from": status, "to": next, "closedReason": reason}); err != nil {
			return models.ContactInquiry{}, err
		}
	}
	if err = syncInquiryWorkflowStatus(ctx, tx, id, actor, next); err != nil {
		return models.ContactInquiry{}, err
	}
	if err = tx.Commit(); err != nil {
		return models.ContactInquiry{}, err
	}
	return s.GetContactInquiry(ctx, id)
}
func (s *Postgres) AddContactInquiryAction(ctx context.Context, id, actor int64, input models.ContactInquiryActionInput) (models.ContactInquiryAction, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.ContactInquiryAction{}, err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM contact_inquiries WHERE inquiry_id=$1 FOR UPDATE`, id).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return models.ContactInquiryAction{}, ErrNotFound
		}
		return models.ContactInquiryAction{}, err
	}
	if status == "closed" {
		return models.ContactInquiryAction{}, ErrConflict
	}
	var due, scheduled any
	if input.DueAt != nil {
		due = *input.DueAt
	}
	if input.ScheduledAt != nil {
		scheduled = *input.ScheduledAt
	}
	var x models.ContactInquiryAction
	var assigned sql.NullInt64
	var d, sch, done sql.NullTime
	err = tx.QueryRowContext(ctx, `INSERT INTO contact_inquiry_actions(inquiry_id,created_by_user_id,assigned_to_user_id,action_type,description,due_at,scheduled_at) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING action_id,inquiry_id,COALESCE(created_by_user_id,0),assigned_to_user_id,action_type,description,status,due_at,scheduled_at,created_at,completed_at`, id, actor, input.AssignedToUserID, input.Type, input.Description, due, scheduled).Scan(&x.ID, &x.InquiryID, &x.CreatedByUserID, &assigned, &x.Type, &x.Description, &x.Status, &d, &sch, &x.CreatedAt, &done)
	if err != nil {
		return x, err
	}
	if assigned.Valid {
		x.AssignedToUserID = &assigned.Int64
	}
	if d.Valid {
		x.DueAt = &d.Time
	}
	if sch.Valid {
		x.ScheduledAt = &sch.Time
	}
	if done.Valid {
		x.CompletedAt = &done.Time
	}
	if err = createInquiryWorkflowAction(ctx, tx, id, x, actor); err != nil {
		return x, err
	}
	next := status
	if input.Type == "supervisor_visit" {
		next = "visit_scheduled"
	} else if input.Type == "follow_up" && status == "new" {
		next = "awaiting_customer"
	}
	if next != status {
		if _, err = tx.ExecContext(ctx, `UPDATE contact_inquiries SET status=$2,updated_at=now() WHERE inquiry_id=$1`, id, next); err != nil {
			return x, err
		}
	}
	if err = addInquiryEvent(ctx, tx, id, &actor, "action_created", map[string]any{"actionId": x.ID, "type": input.Type}); err != nil {
		return x, err
	}
	if next != status {
		if err = addInquiryEvent(ctx, tx, id, &actor, "status_changed", map[string]any{"from": status, "to": next}); err != nil {
			return x, err
		}
		if err = syncInquiryWorkflowStatus(ctx, tx, id, actor, next); err != nil {
			return x, err
		}
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return x, nil
}
func (s *Postgres) CompleteContactInquiryAction(ctx context.Context, id, actionID, actor int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, `UPDATE contact_inquiry_actions SET status='completed',completed_at=now() WHERE inquiry_id=$1 AND action_id=$2 AND status='open'`, id, actionID)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	if err = addInquiryEvent(ctx, tx, id, &actor, "action_completed", map[string]any{"actionId": actionID}); err != nil {
		return err
	}
	var workflowID int64
	err = tx.QueryRowContext(ctx, `UPDATE workflow_items SET status='completed',completed_at=now(),updated_at=now() WHERE source_type='contact_inquiry_action' AND source_id=$1 AND status NOT IN ('completed','cancelled','closed') RETURNING workflow_item_id`, actionID).Scan(&workflowID)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil {
		if err = addWorkflowEvent(ctx, tx, workflowID, &actor, "status_changed", map[string]any{"from": "active", "to": "completed"}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Postgres) inquiryActions(ctx context.Context, id int64) ([]models.ContactInquiryAction, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT action_id,inquiry_id,COALESCE(created_by_user_id,0),assigned_to_user_id,action_type,description,status,due_at,scheduled_at,created_at,completed_at FROM contact_inquiry_actions WHERE inquiry_id=$1 ORDER BY created_at DESC LIMIT 100`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []models.ContactInquiryAction{}
	for rows.Next() {
		var x models.ContactInquiryAction
		var a sql.NullInt64
		var d, sc, co sql.NullTime
		if err := rows.Scan(&x.ID, &x.InquiryID, &x.CreatedByUserID, &a, &x.Type, &x.Description, &x.Status, &d, &sc, &x.CreatedAt, &co); err != nil {
			return nil, err
		}
		if a.Valid {
			x.AssignedToUserID = &a.Int64
		}
		if d.Valid {
			x.DueAt = &d.Time
		}
		if sc.Valid {
			x.ScheduledAt = &sc.Time
		}
		if co.Valid {
			x.CompletedAt = &co.Time
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (s *Postgres) inquiryAttempts(ctx context.Context, id int64) ([]models.ContactInquiryAttempt, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT attempt_id,inquiry_id,COALESCE(actor_user_id,0),channel,result,notes,attempt_number,occurred_at FROM contact_inquiry_attempts WHERE inquiry_id=$1 ORDER BY occurred_at DESC LIMIT 100`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []models.ContactInquiryAttempt{}
	for rows.Next() {
		var x models.ContactInquiryAttempt
		if err := rows.Scan(&x.ID, &x.InquiryID, &x.ActorUserID, &x.Channel, &x.Result, &x.Notes, &x.AttemptNumber, &x.OccurredAt); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (s *Postgres) inquiryEvents(ctx context.Context, id int64) ([]models.ContactInquiryEvent, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT event_id,inquiry_id,actor_user_id,event_type,details,occurred_at FROM contact_inquiry_events WHERE inquiry_id=$1 ORDER BY occurred_at DESC LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []models.ContactInquiryEvent{}
	for rows.Next() {
		var x models.ContactInquiryEvent
		var actor sql.NullInt64
		var b []byte
		if err := rows.Scan(&x.ID, &x.InquiryID, &actor, &x.EventType, &b, &x.OccurredAt); err != nil {
			return nil, err
		}
		if actor.Valid {
			x.ActorUserID = &actor.Int64
		}
		if err := json.Unmarshal(b, &x.Details); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func addInquiryEvent(ctx context.Context, tx *sql.Tx, id int64, actor *int64, kind string, details map[string]any) error {
	b, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO contact_inquiry_events(inquiry_id,actor_user_id,event_type,details) VALUES($1,$2,$3,$4::jsonb)`, id, actor, kind, string(b))
	return err
}

func syncInquiryWorkflowStatus(ctx context.Context, tx *sql.Tx, inquiryID, actor int64, inquiryStatus string) error {
	workflowStatus := map[string]string{
		"new": "open", "in_progress": "in_progress", "awaiting_customer": "waiting",
		"visit_scheduled": "scheduled", "closed": "closed",
	}[inquiryStatus]
	if workflowStatus == "" {
		return fmt.Errorf("unsupported contact inquiry status %q", inquiryStatus)
	}
	var workflowID int64
	var previous string
	err := tx.QueryRowContext(ctx, `SELECT workflow_item_id,status FROM workflow_items WHERE item_kind='task' AND source_type='contact_inquiry' AND source_id=$1 ORDER BY workflow_item_id LIMIT 1 FOR UPDATE`, inquiryID).Scan(&workflowID, &previous)
	if err == sql.ErrNoRows || previous == workflowStatus {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_items SET status=$2,updated_at=now() WHERE workflow_item_id=$1`, workflowID, workflowStatus); err != nil {
		return err
	}
	return addWorkflowEvent(ctx, tx, workflowID, &actor, "status_changed", map[string]any{"from": previous, "to": workflowStatus})
}

func syncInquiryWorkflowAssignee(ctx context.Context, tx *sql.Tx, inquiryID, actor int64, assignee *int64) error {
	var workflowID int64
	err := tx.QueryRowContext(ctx, `UPDATE workflow_items SET assigned_to_user_id=$2,updated_at=now() WHERE item_kind='task' AND source_type='contact_inquiry' AND source_id=$1 RETURNING workflow_item_id`, inquiryID, assignee).Scan(&workflowID)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return addWorkflowEvent(ctx, tx, workflowID, &actor, "assigned", map[string]any{"assignedToUserId": assignee})
}

func createInquiryWorkflowAction(ctx context.Context, tx *sql.Tx, inquiryID int64, action models.ContactInquiryAction, actor int64) error {
	var parentID, workflowID int64
	err := tx.QueryRowContext(ctx, `SELECT workflow_item_id FROM workflow_items WHERE item_kind='task' AND source_type='contact_inquiry' AND source_id=$1 ORDER BY workflow_item_id LIMIT 1 FOR UPDATE`, inquiryID).Scan(&parentID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	title := strings.ReplaceAll(action.Type, "_", " ")
	err = tx.QueryRowContext(ctx, `INSERT INTO workflow_items(parent_item_id,item_kind,title,description,status,priority,assigned_to_user_id,created_by_user_id,source_type,source_id,due_at,scheduled_at) VALUES($1,'action',$2,$3,'open','normal',$4,$5,'contact_inquiry_action',$6,$7,$8) RETURNING workflow_item_id`, parentID, "Inquiry action: "+title, action.Description, action.AssignedToUserID, nullablePositiveID(actor), action.ID, action.DueAt, action.ScheduledAt).Scan(&workflowID)
	if err != nil {
		return err
	}
	if err = addWorkflowEvent(ctx, tx, workflowID, &actor, "created", map[string]any{"sourceType": "contact_inquiry_action", "sourceId": action.ID}); err != nil {
		return err
	}
	return addWorkflowEvent(ctx, tx, parentID, &actor, "action_created", map[string]any{"actionId": workflowID, "sourceActionId": action.ID, "title": title})
}
