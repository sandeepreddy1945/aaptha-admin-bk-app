package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/aaptha-admin-bk-app/internal/models"
)

const workflowItemColumns = `workflow_item_id,tracking_number,parent_item_id,item_kind,title,description,status,priority,assigned_to_user_id,COALESCE(created_by_user_id,0),source_type,source_id,due_at,scheduled_at,created_at,updated_at,completed_at`

func formatWorkflowTaskKey(number int64) string { return fmt.Sprintf("TASK-%03d", number) }

func scanWorkflowItem(row rowScanner) (models.WorkflowItem, error) {
	var x models.WorkflowItem
	var trackingNumber int64
	var parent, assigned, source sql.NullInt64
	var due, scheduled, completed sql.NullTime
	err := row.Scan(&x.ID, &trackingNumber, &parent, &x.Kind, &x.Title, &x.Description, &x.Status, &x.Priority, &assigned, &x.CreatedByUserID, &x.SourceType, &source, &due, &scheduled, &x.CreatedAt, &x.UpdatedAt, &completed)
	if err != nil {
		if err == sql.ErrNoRows {
			return x, ErrNotFound
		}
		return x, fmt.Errorf("scan workflow item: %w", err)
	}
	x.TaskKey = formatWorkflowTaskKey(trackingNumber)
	if parent.Valid {
		x.ParentItemID = &parent.Int64
	}
	if assigned.Valid {
		x.AssignedToUserID = &assigned.Int64
	}
	if source.Valid {
		x.SourceID = &source.Int64
	}
	if due.Valid {
		x.DueAt = &due.Time
	}
	if scheduled.Valid {
		x.ScheduledAt = &scheduled.Time
	}
	if completed.Valid {
		x.CompletedAt = &completed.Time
	}
	return x, nil
}
func (s *Postgres) CreateWorkflowItem(ctx context.Context, item models.WorkflowItem, actor int64) (models.WorkflowItem, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return item, err
	}
	defer tx.Rollback()
	x, err := scanWorkflowItem(tx.QueryRowContext(ctx, `INSERT INTO workflow_items(parent_item_id,item_kind,title,description,status,priority,assigned_to_user_id,created_by_user_id,source_type,source_id,due_at,scheduled_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+workflowItemColumns, item.ParentItemID, item.Kind, item.Title, item.Description, item.Status, item.Priority, item.AssignedToUserID, nullablePositiveID(actor), item.SourceType, item.SourceID, item.DueAt, item.ScheduledAt))
	if err != nil {
		return item, err
	}
	if err = addWorkflowEvent(ctx, tx, x.ID, &actor, "created", map[string]any{"kind": x.Kind, "title": x.Title}); err != nil {
		return item, err
	}
	if x.AssignedToUserID != nil {
		if err = addWorkflowEvent(ctx, tx, x.ID, &actor, "assigned", map[string]any{"assignedToUserId": x.AssignedToUserID}); err != nil {
			return item, err
		}
	}
	if x.ParentItemID != nil {
		if err = addWorkflowEvent(ctx, tx, *x.ParentItemID, &actor, "action_created", map[string]any{"actionId": x.ID, "title": x.Title}); err != nil {
			return item, err
		}
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return x, nil
}
func (s *Postgres) GetWorkflowItem(ctx context.Context, id int64) (models.WorkflowItem, error) {
	x, err := scanWorkflowItem(s.DB.QueryRowContext(ctx, `SELECT `+workflowItemColumns+` FROM workflow_items WHERE workflow_item_id=$1`, id))
	if err != nil {
		return x, err
	}
	x.Actions, err = s.listWorkflowChildren(ctx, id)
	if err != nil {
		return x, err
	}
	x.Events, err = s.listWorkflowEvents(ctx, id)
	return x, err
}
func (s *Postgres) ListWorkflowItems(ctx context.Context, status string, assignee *int64, source string) ([]models.WorkflowItem, error) {
	q := `SELECT ` + workflowItemColumns + ` FROM workflow_items WHERE item_kind='task'`
	args := []any{}
	if status != "" {
		args = append(args, status)
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if assignee != nil {
		args = append(args, *assignee)
		q += fmt.Sprintf(" AND assigned_to_user_id=$%d", len(args))
	}
	if source != "" {
		args = append(args, source)
		q += fmt.Sprintf(" AND source_type=$%d", len(args))
	}
	q += ` ORDER BY due_at NULLS LAST,updated_at DESC LIMIT 200`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var x models.WorkflowItem
		x, err = scanWorkflowItem(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, x.ID)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	items := make([]models.WorkflowItem, 0, len(ids))
	for _, id := range ids {
		x, e := s.GetWorkflowItem(ctx, id)
		if e != nil {
			return nil, e
		}
		items = append(items, x)
	}
	return items, nil
}
func (s *Postgres) UpdateWorkflowItem(ctx context.Context, id, actor int64, p models.UpdateWorkflowItemInput) (models.WorkflowItem, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.WorkflowItem{}, err
	}
	defer tx.Rollback()
	var prev string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM workflow_items WHERE workflow_item_id=$1 FOR UPDATE`, id).Scan(&prev); err != nil {
		if err == sql.ErrNoRows {
			return models.WorkflowItem{}, ErrNotFound
		}
		return models.WorkflowItem{}, err
	}
	status := prev
	if p.Status != nil {
		status = *p.Status
	}
	priority := ""
	if p.Priority != nil {
		priority = *p.Priority
	}
	var due, scheduled, assigned any
	if p.DueAt != nil {
		due = *p.DueAt
	}
	if p.ScheduledAt != nil {
		scheduled = *p.ScheduledAt
	}
	if p.AssignedToUserID != nil {
		assigned = *p.AssignedToUserID
	}
	_, err = tx.ExecContext(ctx, `UPDATE workflow_items SET status=$2,priority=COALESCE(NULLIF($3,''),priority),assigned_to_user_id=COALESCE($4,assigned_to_user_id),due_at=COALESCE($5,due_at),scheduled_at=COALESCE($6,scheduled_at),updated_at=now(),completed_at=CASE WHEN $2='completed' THEN COALESCE(completed_at,now()) ELSE completed_at END WHERE workflow_item_id=$1`, id, status, priority, assigned, due, scheduled)
	if err != nil {
		return models.WorkflowItem{}, err
	}
	if status != prev {
		if err = addWorkflowEvent(ctx, tx, id, &actor, "status_changed", map[string]any{"from": prev, "to": status}); err != nil {
			return models.WorkflowItem{}, err
		}
	}
	if p.AssignedToUserID != nil {
		if err = addWorkflowEvent(ctx, tx, id, &actor, "assigned", map[string]any{"assignedToUserId": p.AssignedToUserID}); err != nil {
			return models.WorkflowItem{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return models.WorkflowItem{}, err
	}
	return s.GetWorkflowItem(ctx, id)
}
func (s *Postgres) listWorkflowChildren(ctx context.Context, parent int64) ([]models.WorkflowItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+workflowItemColumns+` FROM workflow_items WHERE parent_item_id=$1 ORDER BY due_at NULLS LAST,created_at`, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []models.WorkflowItem{}
	for rows.Next() {
		x, e := scanWorkflowItem(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (s *Postgres) listWorkflowEvents(ctx context.Context, id int64) ([]models.WorkflowItemEvent, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT event_id,workflow_item_id,actor_user_id,event_type,details,occurred_at FROM workflow_item_events WHERE workflow_item_id=$1 ORDER BY occurred_at DESC LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []models.WorkflowItemEvent{}
	for rows.Next() {
		var x models.WorkflowItemEvent
		var actor sql.NullInt64
		var raw []byte
		if err := rows.Scan(&x.ID, &x.WorkflowItemID, &actor, &x.EventType, &raw, &x.OccurredAt); err != nil {
			return nil, err
		}
		if actor.Valid {
			x.ActorUserID = &actor.Int64
		}
		if err := json.Unmarshal(raw, &x.Details); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (s *Postgres) IsActiveWorkflowAssignee(ctx context.Context, id int64) (bool, error) {
	var ok bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM user_profiles WHERE user_id=$1 AND account_status='approved' AND employment_status='active')`, id).Scan(&ok)
	return ok, err
}
func addWorkflowEvent(ctx context.Context, tx *sql.Tx, id int64, actor *int64, kind string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_item_events(workflow_item_id,actor_user_id,event_type,details) VALUES($1,$2,$3,$4::jsonb)`, id, actor, kind, string(raw))
	return err
}
