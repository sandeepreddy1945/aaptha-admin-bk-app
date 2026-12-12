package service

import (
	"context"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/aaptha-admin-bk-app/internal/models"
)

type ContactInquiryRepository interface {
	CreateContactInquiry(context.Context, models.ContactInquiry) (models.ContactInquiry, error)
	ListContactInquiries(context.Context, string, *int64) ([]models.ContactInquiry, error)
	GetContactInquiry(context.Context, int64) (models.ContactInquiry, error)
	IsEligibleInquiryAssignee(context.Context, int64, bool) (bool, error)
	AssignContactInquiry(context.Context, int64, int64, *int64) error
	UpdateContactInquiryStatus(context.Context, int64, int64, string, string) error
	RecordContactAttempt(context.Context, int64, int64, models.ContactAttemptInput) (models.ContactInquiry, error)
	AddContactInquiryAction(context.Context, int64, int64, models.ContactInquiryActionInput) (models.ContactInquiryAction, error)
	CompleteContactInquiryAction(context.Context, int64, int64, int64) error
}
type ContactInquiries struct{ repository ContactInquiryRepository }

func NewContactInquiries(repository ContactInquiryRepository) *ContactInquiries {
	return &ContactInquiries{repository: repository}
}

func (s *ContactInquiries) SubmitPublic(ctx context.Context, item models.ContactInquiry) (models.ContactInquiry, error) {
	item.CustomerName = strings.TrimSpace(item.CustomerName)
	item.Email = strings.ToLower(strings.TrimSpace(item.Email))
	item.Phone = strings.TrimSpace(item.Phone)
	item.Query = strings.TrimSpace(item.Query)
	item.PreferredChannel = strings.ToLower(strings.TrimSpace(item.PreferredChannel))
	parsed, err := mail.ParseAddress(item.Email)
	if item.CustomerName == "" || utf8.RuneCountInString(item.CustomerName) > 120 || err != nil || parsed.Address != item.Email || len(item.Email) > 254 || !validContactPhone(item.Phone) || utf8.RuneCountInString(item.Query) < 5 || utf8.RuneCountInString(item.Query) > 5000 {
		return models.ContactInquiry{}, invalid("name, valid email and phone, and query text (5–5000 characters) are required")
	}
	if item.PreferredChannel == "" {
		item.PreferredChannel = "either"
	}
	if item.PreferredChannel != "email" && item.PreferredChannel != "phone" && item.PreferredChannel != "either" {
		return models.ContactInquiry{}, invalid("preferredChannel must be email, phone, or either")
	}
	return s.repository.CreateContactInquiry(ctx, item)
}
func validContactPhone(v string) bool {
	n := 0
	for _, r := range v {
		if r >= '0' && r <= '9' {
			n++
		} else if r != '+' && r != '(' && r != ')' && r != '-' && r != '.' && r != ' ' {
			return false
		}
	}
	return n >= 7 && n <= 15
}
func (s *ContactInquiries) List(ctx context.Context, status string, assignee *int64) ([]models.ContactInquiry, error) {
	status = strings.TrimSpace(status)
	ok := map[string]bool{"": true, "new": true, "in_progress": true, "awaiting_customer": true, "visit_scheduled": true, "closed": true}
	if !ok[status] {
		return nil, invalid("status is not a valid contact inquiry stage")
	}
	if assignee != nil && *assignee < 0 {
		return nil, invalid("assignedToUserId must be non-negative")
	}
	return s.repository.ListContactInquiries(ctx, status, assignee)
}
func (s *ContactInquiries) Get(ctx context.Context, id int64) (models.ContactInquiry, error) {
	if id < 0 {
		return models.ContactInquiry{}, invalid("inquiry id must be non-negative")
	}
	return s.repository.GetContactInquiry(ctx, id)
}
func (s *ContactInquiries) Assign(ctx context.Context, id, actor int64, to *int64) error {
	if id < 0 || actor < 0 || (to != nil && *to < 0) {
		return invalid("inquiry and user ids must be non-negative")
	}
	if to != nil {
		ok, err := s.repository.IsEligibleInquiryAssignee(ctx, *to, false)
		if err != nil {
			return err
		}
		if !ok {
			return invalid("assignee must be an approved active admin or HR user")
		}
	}
	return s.repository.AssignContactInquiry(ctx, id, actor, to)
}
func (s *ContactInquiries) UpdateStatus(ctx context.Context, id, actor int64, p models.ContactInquiryStatusUpdate) error {
	if id < 0 || actor < 0 {
		return invalid("inquiry and actor ids must be non-negative")
	}
	p.Status = strings.TrimSpace(p.Status)
	p.ClosedReason = strings.TrimSpace(p.ClosedReason)
	if p.Status != "new" && p.Status != "in_progress" && p.Status != "awaiting_customer" && p.Status != "visit_scheduled" && p.Status != "closed" {
		return invalid("status is not a supported stage")
	}
	if p.Status == "closed" {
		if p.ClosedReason != "converted" && p.ClosedReason != "not_proceeding" && p.ClosedReason != "unreachable" && p.ClosedReason != "invalid_contact" {
			return invalid("closedReason must be converted, not_proceeding, unreachable, or invalid_contact")
		}
	} else if p.ClosedReason != "" {
		return invalid("closedReason is only valid when closing an inquiry")
	}
	return s.repository.UpdateContactInquiryStatus(ctx, id, actor, p.Status, p.ClosedReason)
}
func (s *ContactInquiries) RecordAttempt(ctx context.Context, id, actor int64, p models.ContactAttemptInput) (models.ContactInquiry, error) {
	if id < 0 || actor < 0 {
		return models.ContactInquiry{}, invalid("inquiry and actor ids must be non-negative")
	}
	p.Channel = strings.TrimSpace(p.Channel)
	p.Result = strings.TrimSpace(p.Result)
	p.Notes = strings.TrimSpace(p.Notes)
	if p.Channel != "email" && p.Channel != "phone" {
		return models.ContactInquiry{}, invalid("channel must be email or phone")
	}
	if p.Result != "reached" && p.Result != "no_answer" && p.Result != "invalid_contact" {
		return models.ContactInquiry{}, invalid("result must be reached, no_answer, or invalid_contact")
	}
	if !textWithin(p.Notes, 2000) {
		return models.ContactInquiry{}, invalid("notes must be at most 2000 characters")
	}
	return s.repository.RecordContactAttempt(ctx, id, actor, p)
}
func (s *ContactInquiries) AddAction(ctx context.Context, id, actor int64, p models.ContactInquiryActionInput) (models.ContactInquiryAction, error) {
	if id < 0 || actor < 0 {
		return models.ContactInquiryAction{}, invalid("inquiry and actor ids must be non-negative")
	}
	p.Type = strings.TrimSpace(p.Type)
	p.Description = strings.TrimSpace(p.Description)
	if p.Type != "note" && p.Type != "follow_up" && p.Type != "supervisor_visit" {
		return models.ContactInquiryAction{}, invalid("type must be note, follow_up, or supervisor_visit")
	}
	if p.Description == "" || !textWithin(p.Description, 2000) {
		return models.ContactInquiryAction{}, invalid("description is required and limited to 2000 characters")
	}
	if p.AssignedToUserID != nil && *p.AssignedToUserID < 0 {
		return models.ContactInquiryAction{}, invalid("assignedToUserId must be non-negative")
	}
	if p.Type == "supervisor_visit" {
		if p.AssignedToUserID == nil || p.ScheduledAt == nil {
			return models.ContactInquiryAction{}, invalid("supervisor visit requires assignedToUserId and scheduledAt")
		}
		ok, err := s.repository.IsEligibleInquiryAssignee(ctx, *p.AssignedToUserID, true)
		if err != nil {
			return models.ContactInquiryAction{}, err
		}
		if !ok {
			return models.ContactInquiryAction{}, invalid("visit assignee must be an approved active supervisor")
		}
	} else if p.AssignedToUserID != nil {
		ok, err := s.repository.IsEligibleInquiryAssignee(ctx, *p.AssignedToUserID, false)
		if err != nil {
			return models.ContactInquiryAction{}, err
		}
		if !ok {
			return models.ContactInquiryAction{}, invalid("action assignee must be an approved active admin or HR user")
		}
	}
	return s.repository.AddContactInquiryAction(ctx, id, actor, p)
}
func (s *ContactInquiries) CompleteAction(ctx context.Context, id, action, actor int64) error {
	if id < 0 || action < 0 || actor < 0 {
		return invalid("inquiry, action, and actor ids must be non-negative")
	}
	return s.repository.CompleteContactInquiryAction(ctx, id, action, actor)
}
