package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aaptha-admin-bk-app/internal/models"
)

func (s *Postgres) EnsureOnboardingApplicant(ctx context.Context, uid, email, displayName string) (models.EmployeeOnboarding, error) {
	uid, email, displayName = strings.TrimSpace(uid), NormalizeEmail(email), strings.TrimSpace(displayName)
	if uid == "" || email == "" {
		return models.EmployeeOnboarding{}, fmt.Errorf("Firebase uid and email are required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.EmployeeOnboarding{}, fmt.Errorf("begin onboarding applicant transaction: %w", err)
	}
	defer tx.Rollback()

	var userID int64
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM user_profiles WHERE uid = $1 FOR UPDATE`, uid).Scan(&userID)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `SELECT user_id FROM user_profiles WHERE email_id = $1 FOR UPDATE`, email).Scan(&userID)
		if err == sql.ErrNoRows {
			err = tx.QueryRowContext(ctx, `INSERT INTO user_profiles (email_id, uid, email, role, account_status, employment_status, display_name, first_name)
				VALUES ($1, $2, $1, 'employee', 'pending', 'active', $3, $3)
				ON CONFLICT (email_id) DO UPDATE SET uid = COALESCE(user_profiles.uid, EXCLUDED.uid), email = EXCLUDED.email,
				display_name = CASE WHEN user_profiles.display_name = '' THEN EXCLUDED.display_name ELSE user_profiles.display_name END,
				first_name = CASE WHEN user_profiles.first_name = '' THEN EXCLUDED.first_name ELSE user_profiles.first_name END,
				record_updated_at = now() WHERE user_profiles.uid IS NULL OR user_profiles.uid = EXCLUDED.uid
				RETURNING user_id`, email, uid, displayName).Scan(&userID)
		} else if err == nil {
			var existingUID sql.NullString
			if err = tx.QueryRowContext(ctx, `SELECT uid FROM user_profiles WHERE user_id = $1`, userID).Scan(&existingUID); err == nil {
				if existingUID.Valid && existingUID.String != uid {
					return models.EmployeeOnboarding{}, ErrConflict
				}
				_, err = tx.ExecContext(ctx, `UPDATE user_profiles SET uid = $2, email = $3,
					display_name = CASE WHEN display_name = '' THEN $4 ELSE display_name END,
					first_name = CASE WHEN first_name = '' THEN $4 ELSE first_name END, record_updated_at = now() WHERE user_id = $1`, userID, uid, email, displayName)
			}
		}
	}
	if err != nil {
		if err == sql.ErrNoRows {
			return models.EmployeeOnboarding{}, ErrConflict
		}
		return models.EmployeeOnboarding{}, mapPostgresError("ensure onboarding employee profile", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO employee_onboarding (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return models.EmployeeOnboarding{}, fmt.Errorf("create employee onboarding draft: %w", err)
	}
	application, err := scanOnboarding(tx.QueryRowContext(ctx, `SELECT o.onboarding_id, o.user_id, u.public_id, u.email_id, u.first_name, u.last_name,
		o.status, o.reviewer_user_id, o.reviewer_notes, o.submitted_at, o.reviewed_at, o.created_at, o.updated_at
		FROM employee_onboarding o JOIN user_profiles u USING (user_id) WHERE o.user_id = $1`, userID))
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	if err := tx.Commit(); err != nil {
		return models.EmployeeOnboarding{}, fmt.Errorf("commit onboarding applicant: %w", err)
	}
	return application, nil
}

func (s *Postgres) ListOnboardingDocumentTypes(ctx context.Context, includeDisabled bool) ([]models.OnboardingDocumentType, error) {
	query := `SELECT document_type, display_name, required, enabled, to_json(allowed_mime_types)::text FROM onboarding_document_types`
	if !includeDisabled {
		query += ` WHERE enabled = true`
	}
	query += ` ORDER BY document_type`
	rows, err := s.DB.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list onboarding document types: %w", err)
	}
	defer rows.Close()
	items := make([]models.OnboardingDocumentType, 0)
	for rows.Next() {
		var item models.OnboardingDocumentType
		var allowedMIMETypesJSON string
		if err := rows.Scan(&item.Type, &item.DisplayName, &item.Required, &item.Enabled, &allowedMIMETypesJSON); err != nil {
			return nil, fmt.Errorf("scan onboarding document type: %w", err)
		}
		item.AllowedMIMETypes, err = decodeAllowedMIMETypes(allowedMIMETypesJSON)
		if err != nil {
			return nil, fmt.Errorf("decode allowed MIME types for onboarding document type %q: %w", item.Type, err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func decodeAllowedMIMETypes(encoded string) ([]string, error) {
	var mimeTypes []string
	if err := json.Unmarshal([]byte(encoded), &mimeTypes); err != nil {
		return nil, err
	}
	if mimeTypes == nil {
		mimeTypes = []string{}
	}
	return mimeTypes, nil
}

func (s *Postgres) SaveOnboardingDocumentType(ctx context.Context, item models.OnboardingDocumentType) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO onboarding_document_types (document_type, display_name, required, enabled, allowed_mime_types)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (document_type) DO UPDATE SET display_name = EXCLUDED.display_name,
		required = EXCLUDED.required, enabled = EXCLUDED.enabled, allowed_mime_types = EXCLUDED.allowed_mime_types, updated_at = now()`,
		item.Type, item.DisplayName, item.Required, item.Enabled, item.AllowedMIMETypes)
	if err != nil {
		return mapPostgresError("save onboarding document type", err)
	}
	return nil
}

func (s *Postgres) GetOnboardingByUID(ctx context.Context, uid string) (models.EmployeeOnboarding, error) {
	application, err := scanOnboarding(s.DB.QueryRowContext(ctx, `SELECT o.onboarding_id, o.user_id, u.public_id, u.email_id, u.first_name, u.last_name,
		o.status, o.reviewer_user_id, o.reviewer_notes, o.submitted_at, o.reviewed_at, o.created_at, o.updated_at
		FROM employee_onboarding o JOIN user_profiles u USING (user_id) WHERE u.uid = $1`, strings.TrimSpace(uid)))
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	application.Documents, err = s.ListOnboardingDocuments(ctx, application.ID)
	return application, err
}

func (s *Postgres) GetOnboarding(ctx context.Context, onboardingID int64) (models.EmployeeOnboarding, error) {
	application, err := scanOnboarding(s.DB.QueryRowContext(ctx, `SELECT o.onboarding_id, o.user_id, u.public_id, u.email_id, u.first_name, u.last_name,
		o.status, o.reviewer_user_id, o.reviewer_notes, o.submitted_at, o.reviewed_at, o.created_at, o.updated_at
		FROM employee_onboarding o JOIN user_profiles u USING (user_id) WHERE o.onboarding_id = $1`, onboardingID))
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	application.Documents, err = s.ListOnboardingDocuments(ctx, application.ID)
	return application, err
}

func (s *Postgres) ListOnboarding(ctx context.Context, status string) ([]models.EmployeeOnboarding, error) {
	query := `SELECT o.onboarding_id, o.user_id, u.public_id, u.email_id, u.first_name, u.last_name,
		o.status, o.reviewer_user_id, o.reviewer_notes, o.submitted_at, o.reviewed_at, o.created_at, o.updated_at
		FROM employee_onboarding o JOIN user_profiles u USING (user_id)`
	args := []any{}
	if status != "" {
		query += ` WHERE o.status = $1`
		args = append(args, status)
	}
	query += ` ORDER BY o.updated_at DESC, o.onboarding_id DESC`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list employee onboarding applications: %w", err)
	}
	defer rows.Close()
	applications := make([]models.EmployeeOnboarding, 0)
	for rows.Next() {
		application, err := scanOnboarding(rows)
		if err != nil {
			return nil, err
		}
		application.Documents, err = s.ListOnboardingDocuments(ctx, application.ID)
		if err != nil {
			return nil, err
		}
		applications = append(applications, application)
	}
	return applications, rows.Err()
}

func scanOnboarding(row rowScanner) (models.EmployeeOnboarding, error) {
	var application models.EmployeeOnboarding
	var reviewerID sql.NullInt64
	var submittedAt, reviewedAt sql.NullTime
	err := row.Scan(&application.ID, &application.UserID, &application.PublicID, &application.Email,
		&application.FirstName, &application.LastName, &application.Status, &reviewerID,
		&application.ReviewerNotes, &submittedAt, &reviewedAt, &application.CreatedAt, &application.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.EmployeeOnboarding{}, ErrNotFound
		}
		return models.EmployeeOnboarding{}, fmt.Errorf("scan employee onboarding application: %w", err)
	}
	if reviewerID.Valid {
		application.ReviewerUserID = &reviewerID.Int64
	}
	if submittedAt.Valid {
		application.SubmittedAt = &submittedAt.Time
	}
	if reviewedAt.Valid {
		application.ReviewedAt = &reviewedAt.Time
	}
	application.Documents = []models.EmployeeOnboardingDocument{}
	return application, nil
}

func (s *Postgres) ListOnboardingDocuments(ctx context.Context, onboardingID int64) ([]models.EmployeeOnboardingDocument, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT onboarding_document_id, onboarding_id, document_type, object_key,
		original_filename, content_type, size_bytes, status, reviewer_notes, reviewed_by_user_id, uploaded_at, reviewed_at
		FROM employee_onboarding_documents WHERE onboarding_id = $1 ORDER BY uploaded_at DESC, onboarding_document_id DESC`, onboardingID)
	if err != nil {
		return nil, fmt.Errorf("list onboarding documents: %w", err)
	}
	defer rows.Close()
	documents := make([]models.EmployeeOnboardingDocument, 0)
	for rows.Next() {
		var document models.EmployeeOnboardingDocument
		var reviewerID sql.NullInt64
		var reviewedAt sql.NullTime
		if err := rows.Scan(&document.ID, &document.OnboardingID, &document.DocumentType, &document.ObjectKey,
			&document.OriginalFilename, &document.ContentType, &document.SizeBytes, &document.Status,
			&document.ReviewerNotes, &reviewerID, &document.UploadedAt, &reviewedAt); err != nil {
			return nil, fmt.Errorf("scan onboarding document: %w", err)
		}
		if reviewerID.Valid {
			document.ReviewedByUserID = &reviewerID.Int64
		}
		if reviewedAt.Valid {
			document.ReviewedAt = &reviewedAt.Time
		}
		documents = append(documents, document)
	}
	return documents, rows.Err()
}

func (s *Postgres) GetOnboardingDocument(ctx context.Context, documentID int64) (models.EmployeeOnboardingDocument, string, error) {
	var document models.EmployeeOnboardingDocument
	var reviewerID sql.NullInt64
	var reviewedAt sql.NullTime
	var uid string
	err := s.DB.QueryRowContext(ctx, `SELECT d.onboarding_document_id, d.onboarding_id, d.document_type, d.object_key,
		d.original_filename, d.content_type, d.size_bytes, d.status, d.reviewer_notes, d.reviewed_by_user_id,
		d.uploaded_at, d.reviewed_at, u.uid FROM employee_onboarding_documents d
		JOIN employee_onboarding o USING (onboarding_id) JOIN user_profiles u USING (user_id)
		WHERE d.onboarding_document_id = $1`, documentID).Scan(&document.ID, &document.OnboardingID,
		&document.DocumentType, &document.ObjectKey, &document.OriginalFilename, &document.ContentType,
		&document.SizeBytes, &document.Status, &document.ReviewerNotes, &reviewerID,
		&document.UploadedAt, &reviewedAt, &uid)
	if err == sql.ErrNoRows {
		return models.EmployeeOnboardingDocument{}, "", ErrNotFound
	}
	if err != nil {
		return models.EmployeeOnboardingDocument{}, "", fmt.Errorf("get onboarding document: %w", err)
	}
	if reviewerID.Valid {
		document.ReviewedByUserID = &reviewerID.Int64
	}
	if reviewedAt.Valid {
		document.ReviewedAt = &reviewedAt.Time
	}
	return document, uid, nil
}

func (s *Postgres) SaveOnboardingDocument(ctx context.Context, document models.EmployeeOnboardingDocument, actorID *int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin onboarding document transaction: %w", err)
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM employee_onboarding WHERE onboarding_id = $1 FOR UPDATE`, document.OnboardingID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("lock onboarding application for document upload: %w", err)
	}
	if status != "in_progress" && status != "needs_resubmission" {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO employee_onboarding_documents
		(onboarding_id, document_type, object_key, original_filename, content_type, size_bytes)
		VALUES ($1, $2, $3, $4, $5, $6)`, document.OnboardingID, document.DocumentType, document.ObjectKey,
		document.OriginalFilename, document.ContentType, document.SizeBytes); err != nil {
		return mapPostgresError("save onboarding document metadata", err)
	}
	if err := appendOnboardingEvent(ctx, tx, document.OnboardingID, actorID, "document_uploaded", map[string]any{"documentType": document.DocumentType}); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE employee_onboarding SET updated_at = now() WHERE onboarding_id = $1`, document.OnboardingID); err != nil {
		return fmt.Errorf("update onboarding application timestamp: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit onboarding document metadata: %w", err)
	}
	return nil
}

func (s *Postgres) SubmitOnboarding(ctx context.Context, onboardingID int64, actorID *int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin onboarding submission: %w", err)
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM employee_onboarding WHERE onboarding_id = $1 FOR UPDATE`, onboardingID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("lock onboarding application for submission: %w", err)
	}
	if status != "in_progress" && status != "needs_resubmission" {
		return ErrConflict
	}
	var missing []string
	rows, err := tx.QueryContext(ctx, `SELECT t.document_type FROM onboarding_document_types t
		LEFT JOIN LATERAL (SELECT d.status FROM employee_onboarding_documents d
			WHERE d.onboarding_id = $1 AND d.document_type = t.document_type ORDER BY d.uploaded_at DESC, d.onboarding_document_id DESC LIMIT 1) latest ON true
		WHERE t.enabled = true AND t.required = true AND (latest.status IS NULL OR latest.status IN ('needs_resubmission', 'rejected'))`, onboardingID)
	if err != nil {
		return fmt.Errorf("check onboarding required documents: %w", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("scan missing onboarding document: %w", err)
		}
		missing = append(missing, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate missing onboarding documents: %w", err)
	}
	rows.Close()
	if len(missing) > 0 {
		return fmt.Errorf("%w: required documents missing or need replacement: %s", ErrRequirementsIncomplete, strings.Join(missing, ", "))
	}
	if _, err := tx.ExecContext(ctx, `UPDATE employee_onboarding SET status = 'submitted', submitted_at = now(), updated_at = now(), reviewer_notes = '' WHERE onboarding_id = $1`, onboardingID); err != nil {
		return fmt.Errorf("submit onboarding application: %w", err)
	}
	if err := appendOnboardingEvent(ctx, tx, onboardingID, actorID, "submitted", map[string]any{}); err != nil {
		return err
	}
	if err := syncOnboardingWorkflowItem(ctx, tx, onboardingID, actorID, "submitted"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Postgres) ReviewOnboarding(ctx context.Context, onboardingID, reviewerID int64, review models.OnboardingReview) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin onboarding review: %w", err)
	}
	defer tx.Rollback()
	var userID int64
	var previousStatus string
	if err := tx.QueryRowContext(ctx, `SELECT user_id, status FROM employee_onboarding WHERE onboarding_id = $1 FOR UPDATE`, onboardingID).Scan(&userID, &previousStatus); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("lock onboarding application for review: %w", err)
	}
	if previousStatus == "approved" || previousStatus == "rejected" {
		return ErrConflict
	}
	if previousStatus != "submitted" && previousStatus != "under_review" && review.Status != "needs_resubmission" {
		return ErrConflict
	}
	if review.Status == "approved" {
		var missingRequired bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM onboarding_document_types t
			LEFT JOIN LATERAL (SELECT d.status FROM employee_onboarding_documents d
				WHERE d.onboarding_id = $1 AND d.document_type = t.document_type
				ORDER BY d.uploaded_at DESC, d.onboarding_document_id DESC LIMIT 1) latest ON true
			WHERE t.enabled = true AND t.required = true AND latest.status IS DISTINCT FROM 'accepted'
		)`, onboardingID).Scan(&missingRequired); err != nil {
			return fmt.Errorf("verify required documents before onboarding approval: %w", err)
		}
		if missingRequired {
			return fmt.Errorf("all required documents must be accepted before approval")
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE employee_onboarding SET status = $2, reviewer_user_id = $3,
		reviewer_notes = $4, reviewed_at = now(), updated_at = now() WHERE onboarding_id = $1`, onboardingID,
		review.Status, reviewerID, strings.TrimSpace(review.ReviewerNotes)); err != nil {
		return fmt.Errorf("save onboarding review: %w", err)
	}
	if review.Status == "approved" {
		if _, err := tx.ExecContext(ctx, `UPDATE user_profiles SET account_status = 'approved', record_updated_at = now() WHERE user_id = $1`, userID); err != nil {
			return fmt.Errorf("approve employee account: %w", err)
		}
	} else if review.Status == "rejected" {
		if _, err := tx.ExecContext(ctx, `UPDATE user_profiles SET account_status = 'rejected', record_updated_at = now() WHERE user_id = $1 AND account_status = 'pending'`, userID); err != nil {
			return fmt.Errorf("reject pending employee account: %w", err)
		}
	}
	if err := appendOnboardingEvent(ctx, tx, onboardingID, &reviewerID, "application_reviewed", map[string]any{"status": review.Status, "notes": review.ReviewerNotes}); err != nil {
		return err
	}
	if err := syncOnboardingWorkflowItem(ctx, tx, onboardingID, &reviewerID, review.Status); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Postgres) ReviewOnboardingDocument(ctx context.Context, documentID, reviewerID int64, review models.OnboardingDocumentReview) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin onboarding document review: %w", err)
	}
	defer tx.Rollback()
	var onboardingID int64
	var appStatus string
	if err := tx.QueryRowContext(ctx, `SELECT d.onboarding_id, o.status FROM employee_onboarding_documents d
		JOIN employee_onboarding o USING (onboarding_id) WHERE d.onboarding_document_id = $1 FOR UPDATE OF d, o`, documentID).Scan(&onboardingID, &appStatus); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("lock onboarding document for review: %w", err)
	}
	if appStatus == "approved" || appStatus == "rejected" {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE employee_onboarding_documents SET status = $2, reviewer_notes = $3,
		reviewed_by_user_id = $4, reviewed_at = now() WHERE onboarding_document_id = $1`, documentID,
		review.Status, strings.TrimSpace(review.ReviewerNotes), reviewerID); err != nil {
		return fmt.Errorf("save onboarding document review: %w", err)
	}
	if review.Status == "needs_resubmission" || review.Status == "rejected" {
		if _, err := tx.ExecContext(ctx, `UPDATE employee_onboarding SET status = 'needs_resubmission', reviewer_user_id = $2,
			reviewer_notes = $3, updated_at = now() WHERE onboarding_id = $1`, onboardingID, reviewerID, strings.TrimSpace(review.ReviewerNotes)); err != nil {
			return fmt.Errorf("request onboarding document resubmission: %w", err)
		}
	}
	if err := appendOnboardingEvent(ctx, tx, onboardingID, &reviewerID, "document_reviewed", map[string]any{"documentId": documentID, "status": review.Status, "notes": review.ReviewerNotes}); err != nil {
		return err
	}
	if review.Status == "needs_resubmission" || review.Status == "rejected" {
		if err := syncOnboardingWorkflowItem(ctx, tx, onboardingID, &reviewerID, "needs_resubmission"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func appendOnboardingEvent(ctx context.Context, tx *sql.Tx, onboardingID int64, actorID *int64, eventType string, details map[string]any) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode onboarding event details: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO employee_onboarding_events (onboarding_id, actor_user_id, event_type, details)
		VALUES ($1, $2, $3, $4::jsonb)`, onboardingID, actorID, eventType, string(encoded)); err != nil {
		return fmt.Errorf("record onboarding event: %w", err)
	}
	return nil
}

func syncOnboardingWorkflowItem(ctx context.Context, tx *sql.Tx, onboardingID int64, actorID *int64, sourceStatus string) error {
	workflowStatus, ok := mapSourceWorkflowStatus("employee_onboarding", sourceStatus)
	if !ok {
		return fmt.Errorf("unsupported onboarding status %q", sourceStatus)
	}

	var workflowID int64
	var previousStatus string
	err := tx.QueryRowContext(ctx, `SELECT workflow_item_id, status FROM workflow_items
		WHERE item_kind = 'task' AND source_type = 'employee_onboarding' AND source_id = $1
		ORDER BY workflow_item_id LIMIT 1 FOR UPDATE`, onboardingID).Scan(&workflowID, &previousStatus)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `INSERT INTO workflow_items
			(item_kind, title, description, status, priority, source_type, source_id, completed_at)
			VALUES ('task', 'Review employee onboarding', 'Review the submitted onboarding application and required documents.', $2, 'normal', 'employee_onboarding', $1,
				CASE WHEN $2 = 'completed' THEN now() ELSE NULL END)
			RETURNING workflow_item_id`, onboardingID, workflowStatus).Scan(&workflowID)
		if err != nil {
			return fmt.Errorf("create onboarding workflow item: %w", err)
		}
		return addWorkflowEvent(ctx, tx, workflowID, actorID, "created", map[string]any{
			"sourceType": "employee_onboarding", "sourceId": onboardingID, "sourceStatus": sourceStatus,
		})
	}
	if err != nil {
		return fmt.Errorf("load onboarding workflow item: %w", err)
	}
	if previousStatus == workflowStatus {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_items SET status = $2,
		completed_at = CASE WHEN $2 = 'completed' THEN COALESCE(completed_at, now()) ELSE NULL END,
		updated_at = now() WHERE workflow_item_id = $1`, workflowID, workflowStatus); err != nil {
		return fmt.Errorf("update onboarding workflow item: %w", err)
	}
	return addWorkflowEvent(ctx, tx, workflowID, actorID, "source_status_changed", map[string]any{
		"from": previousStatus, "to": workflowStatus, "sourceStatus": sourceStatus,
	})
}

func (s *Postgres) OnboardingUserID(ctx context.Context, onboardingID int64) (int64, error) {
	var userID int64
	err := s.DB.QueryRowContext(ctx, `SELECT user_id FROM employee_onboarding WHERE onboarding_id = $1`, onboardingID).Scan(&userID)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return userID, err
}

func (s *Postgres) UserIDByUID(ctx context.Context, uid string) (int64, error) {
	var userID int64
	err := s.DB.QueryRowContext(ctx, `SELECT user_id FROM user_profiles WHERE uid = $1`, strings.TrimSpace(uid)).Scan(&userID)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return userID, err
}

func (s *Postgres) HasActiveClientAssignment(ctx context.Context, userID, clientID int64) (bool, error) {
	var exists bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM staff_client_assignments
		WHERE user_id = $1 AND client_id = $2 AND status = 'active' AND starts_at <= now()
		AND (ends_at IS NULL OR ends_at >= now()))`, userID, clientID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check assigned client access: %w", err)
	}
	return exists, nil
}
