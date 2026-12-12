package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/models"
)

func (s *Postgres) CreateServiceEntry(ctx context.Context, item models.ServiceEntry) (models.ServiceEntry, error) {
	row := s.DB.QueryRowContext(ctx, `INSERT INTO service_entries (client_id, visit_id, description, quantity, unit_amount_minor, currency, recorded_by_user_id, service_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, COALESCE($8, now()))
		RETURNING service_entry_id, client_id, visit_id, description, quantity::double precision, unit_amount_minor, currency, status, COALESCE(recorded_by_user_id, 0), service_at`, item.ClientID, nullablePositiveIDPtr(item.VisitID), item.Description, item.Quantity, item.UnitAmountMinor, item.Currency, nullablePositiveID(item.RecordedByUserID), nullableTimestamp(item.ServiceAt))
	return scanServiceEntry(row)
}
func (s *Postgres) ListServiceEntries(ctx context.Context, clientID int64) ([]models.ServiceEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT service_entry_id, client_id, visit_id, description, quantity::double precision, unit_amount_minor, currency, status, COALESCE(recorded_by_user_id, 0), service_at FROM service_entries WHERE client_id = $1 ORDER BY service_at DESC, service_entry_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client service entries: %w", err)
	}
	defer rows.Close()
	items := make([]models.ServiceEntry, 0)
	for rows.Next() {
		item, err := scanServiceEntry(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func scanServiceEntry(row rowScanner) (models.ServiceEntry, error) {
	var item models.ServiceEntry
	var visitID sql.NullInt64
	err := row.Scan(&item.ID, &item.ClientID, &visitID, &item.Description, &item.Quantity, &item.UnitAmountMinor, &item.Currency, &item.Status, &item.RecordedByUserID, &item.ServiceAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.ServiceEntry{}, ErrNotFound
		}
		return models.ServiceEntry{}, fmt.Errorf("scan client service entry: %w", err)
	}
	if visitID.Valid {
		item.VisitID = &visitID.Int64
	}
	item.Currency = strings.TrimSpace(item.Currency)
	return item, nil
}
func (s *Postgres) UpdateServiceEntryStatus(ctx context.Context, clientID, entryID int64, status string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE service_entries SET status = $3, updated_at = now() WHERE client_id = $1 AND service_entry_id = $2 AND status = 'pending'`, clientID, entryID, status)
	if err != nil {
		return fmt.Errorf("update service entry status: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

func (s *Postgres) CreateServiceInvoice(ctx context.Context, clientID, creatorID int64, entryIDs []int64, discount int64, currency string, dueAt *time.Time) (models.ServiceInvoice, error) {
	if len(entryIDs) == 0 {
		return models.ServiceInvoice{}, fmt.Errorf("at least one service entry is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.ServiceInvoice{}, fmt.Errorf("begin service invoice creation: %w", err)
	}
	defer tx.Rollback()
	marks, args := make([]string, len(entryIDs)), []any{clientID}
	for i, id := range entryIDs {
		args = append(args, id)
		marks[i] = fmt.Sprintf("$%d", len(args))
	}
	rows, err := tx.QueryContext(ctx, `SELECT service_entry_id, quantity::double precision, unit_amount_minor, ROUND(quantity * unit_amount_minor)::bigint FROM service_entries WHERE client_id = $1 AND status = 'approved' AND service_entry_id IN (`+strings.Join(marks, ",")+`) FOR UPDATE`, args...)
	if err != nil {
		return models.ServiceInvoice{}, fmt.Errorf("lock approved service entries: %w", err)
	}
	type line struct {
		id           int64
		qty          float64
		rate, amount int64
	}
	lines := make([]line, 0, len(entryIDs))
	var subtotal int64
	for rows.Next() {
		var item line
		if err := rows.Scan(&item.id, &item.qty, &item.rate, &item.amount); err != nil {
			rows.Close()
			return models.ServiceInvoice{}, err
		}
		if item.amount < 0 || subtotal > math.MaxInt64-item.amount {
			rows.Close()
			return models.ServiceInvoice{}, fmt.Errorf("service invoice total exceeds supported range")
		}
		subtotal += item.amount
		lines = append(lines, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return models.ServiceInvoice{}, err
	}
	rows.Close()
	if len(lines) != len(entryIDs) {
		return models.ServiceInvoice{}, ErrConflict
	}
	if discount < 0 || discount > subtotal {
		return models.ServiceInvoice{}, fmt.Errorf("discount must not exceed the invoice subtotal")
	}
	var number string
	if err := tx.QueryRowContext(ctx, `SELECT next_entity_public_id('INV')`).Scan(&number); err != nil {
		return models.ServiceInvoice{}, fmt.Errorf("generate service invoice number: %w", err)
	}
	var due any
	if dueAt != nil {
		due = *dueAt
	}
	invoice, err := scanServiceInvoice(tx.QueryRowContext(ctx, `INSERT INTO service_invoices (invoice_number, client_id, status, currency, subtotal_minor, discount_minor, issued_at, due_at, created_by_user_id) VALUES ($1, $2, 'issued', $3, $4, $5, now(), $6, $7)
		RETURNING service_invoice_id, invoice_number, client_id, status, currency, subtotal_minor, discount_minor, issued_at, due_at, created_at`, number, clientID, currency, subtotal, discount, due, nullablePositiveID(creatorID)))
	if err != nil {
		return models.ServiceInvoice{}, err
	}
	ids, idMarks := make([]any, len(entryIDs)), make([]string, len(entryIDs))
	for i, id := range entryIDs {
		ids[i], idMarks[i] = id, fmt.Sprintf("$%d", i+1)
	}
	for _, item := range lines {
		if _, err := tx.ExecContext(ctx, `INSERT INTO service_invoice_entries (service_invoice_id, service_entry_id, quantity, unit_amount_minor) VALUES ($1, $2, $3, $4)`, invoice.ID, item.id, item.qty, item.rate); err != nil {
			return models.ServiceInvoice{}, fmt.Errorf("link service entry to invoice: %w", err)
		}
		invoice.Entries = append(invoice.Entries, models.ServiceInvoiceEntry{ServiceEntryID: item.id, Quantity: item.qty, UnitAmountMinor: item.rate})
	}
	if _, err := tx.ExecContext(ctx, `UPDATE service_entries SET status = 'invoiced', updated_at = now() WHERE service_entry_id IN (`+strings.Join(idMarks, ",")+`)`, ids...); err != nil {
		return models.ServiceInvoice{}, fmt.Errorf("mark service entries invoiced: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return models.ServiceInvoice{}, fmt.Errorf("commit service invoice: %w", err)
	}
	return invoice, nil
}
func (s *Postgres) ListServiceInvoices(ctx context.Context, clientID int64) ([]models.ServiceInvoice, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT service_invoice_id, invoice_number, client_id, status, currency, subtotal_minor, discount_minor, issued_at, due_at, created_at FROM service_invoices WHERE client_id = $1 ORDER BY created_at DESC, service_invoice_id DESC`, clientID)
	if err != nil {
		return nil, fmt.Errorf("list client service invoices: %w", err)
	}
	defer rows.Close()
	items := make([]models.ServiceInvoice, 0)
	for rows.Next() {
		item, err := scanServiceInvoice(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func scanServiceInvoice(row rowScanner) (models.ServiceInvoice, error) {
	var item models.ServiceInvoice
	var issued, due sql.NullTime
	err := row.Scan(&item.ID, &item.InvoiceNumber, &item.ClientID, &item.Status, &item.Currency, &item.SubtotalMinor, &item.DiscountMinor, &issued, &due, &item.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.ServiceInvoice{}, ErrNotFound
		}
		return models.ServiceInvoice{}, fmt.Errorf("scan service invoice: %w", err)
	}
	item.Currency = strings.TrimSpace(item.Currency)
	if issued.Valid {
		item.IssuedAt = &issued.Time
	}
	if due.Valid {
		item.DueAt = &due.Time
	}
	item.Entries = []models.ServiceInvoiceEntry{}
	return item, nil
}
func (s *Postgres) RecordServicePayment(ctx context.Context, clientID, invoiceID, actorID int64, payment models.ServicePayment) (models.ServicePayment, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.ServicePayment{}, fmt.Errorf("begin invoice payment: %w", err)
	}
	defer tx.Rollback()
	var status, currency string
	var subtotal, discount int64
	if err := tx.QueryRowContext(ctx, `SELECT status, currency, subtotal_minor, discount_minor FROM service_invoices WHERE service_invoice_id = $1 AND client_id = $2 FOR UPDATE`, invoiceID, clientID).Scan(&status, &currency, &subtotal, &discount); err != nil {
		if err == sql.ErrNoRows {
			return models.ServicePayment{}, ErrNotFound
		}
		return models.ServicePayment{}, fmt.Errorf("lock service invoice: %w", err)
	}
	if status == "void" || status == "draft" {
		return models.ServicePayment{}, ErrConflict
	}
	var paid int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_minor), 0) FROM service_payments WHERE service_invoice_id = $1 AND status = 'recorded'`, invoiceID).Scan(&paid); err != nil {
		return models.ServicePayment{}, err
	}
	balance := subtotal - discount - paid
	if payment.AmountMinor <= 0 || payment.AmountMinor > balance {
		return models.ServicePayment{}, fmt.Errorf("payment must be positive and no greater than the invoice balance")
	}
	created, err := scanServicePayment(tx.QueryRowContext(ctx, `INSERT INTO service_payments (service_invoice_id, amount_minor, currency, method, reference, recorded_by_user_id) VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING payment_id, service_invoice_id, amount_minor, currency, method, reference, status, received_at, COALESCE(recorded_by_user_id, 0)`, invoiceID, payment.AmountMinor, strings.TrimSpace(currency), payment.Method, payment.Reference, nullablePositiveID(actorID)))
	if err != nil {
		return models.ServicePayment{}, err
	}
	next := "partially_paid"
	if payment.AmountMinor == balance {
		next = "paid"
	}
	if _, err := tx.ExecContext(ctx, `UPDATE service_invoices SET status = $2, updated_at = now() WHERE service_invoice_id = $1`, invoiceID, next); err != nil {
		return models.ServicePayment{}, fmt.Errorf("update invoice status: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return models.ServicePayment{}, fmt.Errorf("commit invoice payment: %w", err)
	}
	return created, nil
}
func (s *Postgres) ListServicePayments(ctx context.Context, clientID, invoiceID int64) ([]models.ServicePayment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.payment_id, p.service_invoice_id, p.amount_minor, p.currency, p.method, p.reference, p.status, p.received_at, COALESCE(p.recorded_by_user_id, 0) FROM service_payments p JOIN service_invoices i USING (service_invoice_id) WHERE i.client_id = $1 AND i.service_invoice_id = $2 ORDER BY p.received_at DESC, p.payment_id DESC`, clientID, invoiceID)
	if err != nil {
		return nil, fmt.Errorf("list invoice payments: %w", err)
	}
	defer rows.Close()
	items := make([]models.ServicePayment, 0)
	for rows.Next() {
		item, err := scanServicePayment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func scanServicePayment(row rowScanner) (models.ServicePayment, error) {
	var item models.ServicePayment
	err := row.Scan(&item.ID, &item.InvoiceID, &item.AmountMinor, &item.Currency, &item.Method, &item.Reference, &item.Status, &item.ReceivedAt, &item.RecordedByUserID)
	if err != nil {
		if err == sql.ErrNoRows {
			return models.ServicePayment{}, ErrNotFound
		}
		return models.ServicePayment{}, fmt.Errorf("scan service payment: %w", err)
	}
	item.Currency = strings.TrimSpace(item.Currency)
	return item, nil
}
