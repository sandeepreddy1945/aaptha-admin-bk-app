package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aaptha-admin-bk-app/internal/documents"
)

var documentIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

var ErrInvoiceStorageUnavailable = errors.New("invoice storage is unavailable")

type InvoicePDFStorage interface {
	GetPDF(context.Context, string) ([]byte, bool, error)
	PutPDF(context.Context, string, []byte) error
}

type Billing struct {
	clients  *Clients
	invoices InvoicePDFStorage
}

type BillingLineItem struct {
	Description     string `json:"description"`
	Details         string `json:"details,omitempty"`
	Quantity        int64  `json:"quantity"`
	Unit            string `json:"unit,omitempty"`
	UnitAmountPaise int64  `json:"unitAmountPaise"`
}

type InvoiceInput struct {
	IssueDate     string            `json:"issueDate,omitempty"`
	DueDate       string            `json:"dueDate,omitempty"`
	ServicePeriod string            `json:"servicePeriod,omitempty"`
	Plan          string            `json:"plan,omitempty"`
	Reference     string            `json:"reference,omitempty"`
	Items         []BillingLineItem `json:"items"`
	DiscountPaise int64             `json:"discountPaise,omitempty"`
	Notes         string            `json:"notes,omitempty"`
	PaymentTerms  string            `json:"paymentTerms,omitempty"`
}

type QuotationInput struct {
	PreparedDate  string            `json:"preparedDate,omitempty"`
	ValidThrough  string            `json:"validThrough,omitempty"`
	ProposedStart string            `json:"proposedStart,omitempty"`
	EstimatedTerm string            `json:"estimatedTerm,omitempty"`
	Assessment    string            `json:"assessment,omitempty"`
	Items         []BillingLineItem `json:"items"`
	DiscountPaise int64             `json:"discountPaise,omitempty"`
	Notes         string            `json:"notes,omitempty"`
}

func NewBilling(clients *Clients, invoices InvoicePDFStorage) *Billing {
	return &Billing{clients: clients, invoices: invoices}
}

func (s *Billing) GenerateInvoice(ctx context.Context, clientID, invoiceID string, input InvoiceInput) ([]byte, error) {
	if err := validateDocumentID(invoiceID, "invoiceId"); err != nil {
		return nil, err
	}
	client, err := s.clients.Get(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if s.invoices == nil {
		return nil, ErrInvoiceStorageUnavailable
	}
	key := fmt.Sprintf("clients/%d/invoices/%s.pdf", client.ID, invoiceID)
	cached, found, err := s.invoices.GetPDF(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("check cached invoice PDF: %w", err)
	}
	if found {
		return cached, nil
	}

	issueDate, err := parseDateOrDefault(input.IssueDate, time.Now().UTC())
	if err != nil {
		return nil, invalid("issueDate must use YYYY-MM-DD format")
	}
	dueDate, err := parseDateOrDefault(input.DueDate, issueDate.AddDate(0, 0, 14))
	if err != nil || dueDate.Before(issueDate) {
		return nil, invalid("dueDate must use YYYY-MM-DD format and not precede issueDate")
	}
	items, subtotal, err := validateBillingItems(input.Items)
	if err != nil {
		return nil, err
	}
	if input.DiscountPaise < 0 || input.DiscountPaise > subtotal {
		return nil, invalid("discountPaise must be between zero and the invoice subtotal")
	}
	if !validBillingText(input.ServicePeriod, 100) || !validBillingText(input.Plan, 120) ||
		!validBillingText(input.Reference, 100) || !validBillingText(input.Notes, 1200) || !validBillingText(input.PaymentTerms, 300) {
		return nil, invalid("invoice text fields exceed their maximum length")
	}
	pdf, err := documents.GenerateInvoicePDF(documents.Invoice{
		Number: invoiceID, ClientName: client.FullName, ClientAddress: client.Address, ClientPhone: client.PhoneNumber,
		IssueDate: issueDate, DueDate: dueDate, ServicePeriod: strings.TrimSpace(input.ServicePeriod),
		Plan: strings.TrimSpace(input.Plan), Reference: strings.TrimSpace(input.Reference), Items: items,
		SubtotalPaise: subtotal, DiscountPaise: input.DiscountPaise, Notes: strings.TrimSpace(input.Notes),
		PaymentTerms: strings.TrimSpace(input.PaymentTerms),
	})
	if err != nil {
		return nil, fmt.Errorf("generate invoice PDF: %w", err)
	}
	if err := s.invoices.PutPDF(ctx, key, pdf); err != nil {
		return nil, fmt.Errorf("store invoice PDF: %w", err)
	}
	return pdf, nil
}

func (s *Billing) GenerateQuotation(ctx context.Context, clientID, quotationID string, input QuotationInput) ([]byte, error) {
	if err := validateDocumentID(quotationID, "quotationId"); err != nil {
		return nil, err
	}
	client, err := s.clients.Get(ctx, clientID)
	if err != nil {
		return nil, err
	}
	preparedDate, err := parseDateOrDefault(input.PreparedDate, time.Now().UTC())
	if err != nil {
		return nil, invalid("preparedDate must use YYYY-MM-DD format")
	}
	validThrough, err := parseDateOrDefault(input.ValidThrough, preparedDate.AddDate(0, 0, 15))
	if err != nil || validThrough.Before(preparedDate) {
		return nil, invalid("validThrough must use YYYY-MM-DD format and not precede preparedDate")
	}
	items, subtotal, err := validateBillingItems(input.Items)
	if err != nil {
		return nil, err
	}
	if input.DiscountPaise < 0 || input.DiscountPaise > subtotal {
		return nil, invalid("discountPaise must be between zero and the quotation subtotal")
	}
	if !validBillingText(input.ProposedStart, 100) || !validBillingText(input.EstimatedTerm, 100) ||
		!validBillingText(input.Assessment, 300) || !validBillingText(input.Notes, 1200) {
		return nil, invalid("quotation text fields exceed their maximum length")
	}
	return documents.GenerateQuotationPDF(documents.Quotation{
		Number: quotationID, ClientName: client.FullName, ClientAddress: client.Address, ClientPhone: client.PhoneNumber,
		PreparedDate: preparedDate, ValidThrough: validThrough, ProposedStart: strings.TrimSpace(input.ProposedStart),
		EstimatedTerm: strings.TrimSpace(input.EstimatedTerm), Assessment: strings.TrimSpace(input.Assessment),
		Items: items, SubtotalPaise: subtotal, DiscountPaise: input.DiscountPaise, Notes: strings.TrimSpace(input.Notes),
	})
}

func validateBillingItems(input []BillingLineItem) ([]documents.LineItem, int64, error) {
	if len(input) == 0 || len(input) > 100 {
		return nil, 0, invalid("items must contain between 1 and 100 entries")
	}
	items := make([]documents.LineItem, 0, len(input))
	var subtotal int64
	for index, item := range input {
		item.Description = strings.TrimSpace(item.Description)
		item.Details = strings.TrimSpace(item.Details)
		item.Unit = strings.TrimSpace(item.Unit)
		if item.Description == "" || !validBillingText(item.Description, 120) || !validBillingText(item.Details, 120) ||
			!validBillingText(item.Unit, 24) || item.Quantity < 1 || item.Quantity > 1_000_000 || item.UnitAmountPaise < 0 {
			return nil, 0, invalid(fmt.Sprintf("item %d contains invalid text, quantity, or unitAmountPaise", index+1))
		}
		if item.UnitAmountPaise > 0 && item.Quantity > math.MaxInt64/item.UnitAmountPaise {
			return nil, 0, invalid(fmt.Sprintf("item %d amount exceeds the supported range", index+1))
		}
		amount := item.Quantity * item.UnitAmountPaise
		if subtotal > math.MaxInt64-amount {
			return nil, 0, invalid("item totals exceed the supported range")
		}
		subtotal += amount
		items = append(items, documents.LineItem{
			Description: item.Description, Details: item.Details, Quantity: item.Quantity,
			Unit: item.Unit, UnitAmountPaise: item.UnitAmountPaise,
		})
	}
	return items, subtotal, nil
}

func parseDateOrDefault(value string, fallback time.Time) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Date(fallback.Year(), fallback.Month(), fallback.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	return parsed, err
}

func validateDocumentID(value, field string) error {
	if !documentIDPattern.MatchString(value) || strings.Contains(value, "..") {
		return invalid(field + " must be 1–64 letters, numbers, dots, underscores, or hyphens")
	}
	return nil
}

func validBillingText(value string, max int) bool {
	for _, character := range value {
		if unicode.IsControl(character) && character != '\n' && character != '\r' && character != '\t' {
			return false
		}
	}
	return utf8.RuneCountInString(value) <= max
}
