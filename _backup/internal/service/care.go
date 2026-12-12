package service

import (
	"context"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aaptha-admin-bk-app/internal/models"
)

type CareRepository interface {
	HasActiveClientAssignment(context.Context, int64, int64) (bool, error)
	CreateStaffAssignment(context.Context, models.StaffClientAssignment) (models.StaffClientAssignment, error)
	ListStaffAssignments(context.Context, int64) ([]models.StaffClientAssignment, error)
	EndStaffAssignment(context.Context, int64) error
	CreateVisit(context.Context, models.Visit) (models.Visit, error)
	ListVisits(context.Context, int64, int64) ([]models.Visit, error)
	GetVisit(context.Context, int64) (models.Visit, error)
	UpdateVisitStatus(context.Context, int64, int64, string, string, map[string]any) (models.Visit, error)
	CreateMedicationSchedule(context.Context, models.MedicationSchedule) (models.MedicationSchedule, error)
	ListMedicationSchedules(context.Context, int64) ([]models.MedicationSchedule, error)
	UpdateMedicationScheduleStatus(context.Context, int64, int64, string) error
	RecordMedicationAdministration(context.Context, models.MedicationAdministration) (models.MedicationAdministration, error)
	ListMedicationAdministrations(context.Context, int64) ([]models.MedicationAdministration, error)
	CreateClientIncident(context.Context, models.ClientIncident) (models.ClientIncident, error)
	ListClientIncidents(context.Context, int64) ([]models.ClientIncident, error)
	UpdateIncidentStatus(context.Context, int64, int64, int64, string) error
	CreateClientObservation(context.Context, models.ClientObservation) (models.ClientObservation, error)
	ListClientObservations(context.Context, int64) ([]models.ClientObservation, error)
	CreateCarePlan(context.Context, models.CarePlan) (models.CarePlan, error)
	ListCarePlans(context.Context, int64) ([]models.CarePlan, error)
	SetCarePlanStatus(context.Context, int64, int64, int64, string) error
	CreateAuthorizedContact(context.Context, models.AuthorizedContact) (models.AuthorizedContact, error)
	ListAuthorizedContacts(context.Context, int64) ([]models.AuthorizedContact, error)
	DeactivateAuthorizedContact(context.Context, int64, int64) error
	HasClientContact(context.Context, int64, int64) (bool, error)
	CreateClientCommunication(context.Context, models.ClientCommunication) (models.ClientCommunication, error)
	ListClientCommunications(context.Context, int64) ([]models.ClientCommunication, error)
	ListUserNotifications(context.Context, int64) ([]models.UserNotification, error)
	UpdateNotificationStatus(context.Context, int64, int64, string) error
	ListClientsForStaff(context.Context, int64) ([]models.Client, error)
	HasClientAddress(context.Context, int64, string) (bool, error)
	CreateServiceEntry(context.Context, models.ServiceEntry) (models.ServiceEntry, error)
	ListServiceEntries(context.Context, int64) ([]models.ServiceEntry, error)
	UpdateServiceEntryStatus(context.Context, int64, int64, string) error
	CreateServiceInvoice(context.Context, int64, int64, []int64, int64, string, *time.Time) (models.ServiceInvoice, error)
	ListServiceInvoices(context.Context, int64) ([]models.ServiceInvoice, error)
	RecordServicePayment(context.Context, int64, int64, int64, models.ServicePayment) (models.ServicePayment, error)
	ListServicePayments(context.Context, int64, int64) ([]models.ServicePayment, error)
}

type Care struct{ repository CareRepository }

func NewCare(repository CareRepository) *Care { return &Care{repository: repository} }

func (s *Care) ListAssignedClients(ctx context.Context, userID int64) ([]models.Client, error) {
	if userID < 0 {
		return nil, invalid("user id must be a non-negative integer")
	}
	return s.repository.ListClientsForStaff(ctx, userID)
}

func (s *Care) HasClientAccess(ctx context.Context, userID, clientID int64) (bool, error) {
	if userID < 0 || clientID < 0 {
		return false, invalid("user and client ids must be non-negative integers")
	}
	return s.repository.HasActiveClientAssignment(ctx, userID, clientID)
}
func (s *Care) AssignStaff(ctx context.Context, item models.StaffClientAssignment) (models.StaffClientAssignment, error) {
	if item.ClientID < 0 || item.UserID < 0 || item.AssignedByUserID < 0 {
		return models.StaffClientAssignment{}, invalid("client and user ids must be non-negative integers")
	}
	item.Role = strings.ToLower(strings.TrimSpace(item.Role))
	if item.Role == "" {
		item.Role = "caregiver"
	}
	if item.Role != "caregiver" && item.Role != "supervisor" {
		return models.StaffClientAssignment{}, invalid("assignment role must be caregiver or supervisor")
	}
	if item.Status == "" {
		item.Status = "active"
	}
	if item.Status != "active" {
		return models.StaffClientAssignment{}, invalid("new assignments must start active")
	}
	if item.StartsAt.IsZero() {
		item.StartsAt = time.Now().UTC()
	}
	if !item.EndsAt.IsZero() && item.EndsAt.Before(item.StartsAt) {
		return models.StaffClientAssignment{}, invalid("endsAt cannot precede startsAt")
	}
	return s.repository.CreateStaffAssignment(ctx, item)
}
func (s *Care) ListAssignments(ctx context.Context, clientID int64) ([]models.StaffClientAssignment, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListStaffAssignments(ctx, clientID)
}
func (s *Care) EndAssignment(ctx context.Context, assignmentID int64) error {
	if assignmentID < 0 {
		return invalid("assignment id must be a non-negative integer")
	}
	return s.repository.EndStaffAssignment(ctx, assignmentID)
}
func (s *Care) ScheduleVisit(ctx context.Context, item models.Visit) (models.Visit, error) {
	if item.ClientID < 0 || item.AssignedUserID < 0 || item.CreatedByUserID < 0 || strings.TrimSpace(item.ServiceType) == "" || item.ScheduledStart.IsZero() || item.ScheduledEnd.IsZero() || !item.ScheduledEnd.After(item.ScheduledStart) {
		return models.Visit{}, invalid("clientId, assignedUserId, serviceType, and a valid scheduled time range are required")
	}
	item.ServiceType, item.HandoffNotes = strings.TrimSpace(item.ServiceType), strings.TrimSpace(item.HandoffNotes)
	if !textWithin(item.ServiceType, 120) || !textWithin(item.HandoffNotes, 2000) {
		return models.Visit{}, invalid("visit text fields exceed their maximum length")
	}
	assigned, err := s.repository.HasActiveClientAssignment(ctx, item.AssignedUserID, item.ClientID)
	if err != nil {
		return models.Visit{}, err
	}
	if !assigned {
		return models.Visit{}, invalid("assignedUserId must have an active assignment to this client")
	}
	if item.AddressID != "" {
		validAddress, err := s.repository.HasClientAddress(ctx, item.ClientID, item.AddressID)
		if err != nil {
			return models.Visit{}, err
		}
		if !validAddress {
			return models.Visit{}, invalid("addressId must belong to this client")
		}
	}
	item.Status = "scheduled"
	return s.repository.CreateVisit(ctx, item)
}
func (s *Care) ListVisits(ctx context.Context, clientID, assignedUserID int64) ([]models.Visit, error) {
	if clientID < -1 || assignedUserID < -1 {
		return nil, invalid("client and assigned user filters must be -1 (unfiltered) or non-negative integers")
	}
	return s.repository.ListVisits(ctx, clientID, assignedUserID)
}
func (s *Care) GetVisit(ctx context.Context, visitID int64) (models.Visit, error) {
	if visitID < 0 {
		return models.Visit{}, invalid("visit id must be a non-negative integer")
	}
	return s.repository.GetVisit(ctx, visitID)
}
func (s *Care) UpdateVisitStatus(ctx context.Context, visitID, actorID int64, status, notes string, details map[string]any) (models.Visit, error) {
	if visitID < 0 || actorID < 0 {
		return models.Visit{}, invalid("visit and actor ids must be non-negative integers")
	}
	status = strings.TrimSpace(status)
	if status != "confirmed" && status != "in_progress" && status != "completed" && status != "missed" && status != "cancelled" {
		return models.Visit{}, invalid("unsupported visit status")
	}
	if !textWithin(notes, 2000) {
		return models.Visit{}, invalid("notes must be at most 2000 characters")
	}
	if details == nil {
		details = map[string]any{}
	}
	return s.repository.UpdateVisitStatus(ctx, visitID, actorID, status, notes, details)
}
func (s *Care) CreateMedicationSchedule(ctx context.Context, item models.MedicationSchedule) (models.MedicationSchedule, error) {
	item.MedicationName = strings.TrimSpace(item.MedicationName)
	item.Dose, item.Route = strings.TrimSpace(item.Dose), strings.TrimSpace(item.Route)
	item.Schedule, item.Instructions = strings.TrimSpace(item.Schedule), strings.TrimSpace(item.Instructions)
	if item.ClientID < 0 || item.MedicationName == "" || item.Dose == "" || item.Schedule == "" || item.StartsOn.IsZero() {
		return models.MedicationSchedule{}, invalid("clientId, medicationName, dose, schedule, and startsOn are required")
	}
	if item.Status == "" {
		item.Status = "active"
	}
	if item.Status != "active" && item.Status != "paused" && item.Status != "ended" {
		return models.MedicationSchedule{}, invalid("medication schedule status must be active, paused, or ended")
	}
	if item.EndsOn != nil && item.EndsOn.Before(item.StartsOn) {
		return models.MedicationSchedule{}, invalid("endsOn cannot precede startsOn")
	}
	if !textWithin(item.MedicationName, 120) || !textWithin(item.Dose, 120) || !textWithin(item.Route, 80) || !textWithin(item.Schedule, 300) || !textWithin(item.Instructions, 1000) {
		return models.MedicationSchedule{}, invalid("medication schedule fields exceed their maximum length")
	}
	return s.repository.CreateMedicationSchedule(ctx, item)
}
func (s *Care) ListMedicationSchedules(ctx context.Context, clientID int64) ([]models.MedicationSchedule, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListMedicationSchedules(ctx, clientID)
}
func (s *Care) UpdateMedicationScheduleStatus(ctx context.Context, clientID, scheduleID int64, status string) error {
	if clientID < 0 || scheduleID < 0 {
		return invalid("client and medication schedule ids must be non-negative integers")
	}
	status = strings.TrimSpace(status)
	if status != "active" && status != "paused" && status != "ended" {
		return invalid("status must be active, paused, or ended")
	}
	return s.repository.UpdateMedicationScheduleStatus(ctx, clientID, scheduleID, status)
}
func (s *Care) RecordMedicationAdministration(ctx context.Context, item models.MedicationAdministration) (models.MedicationAdministration, error) {
	if item.ClientID < 0 || item.MedicationScheduleID < 0 || item.AdministeredByUserID < 0 || item.ScheduledAt.IsZero() {
		return models.MedicationAdministration{}, invalid("clientId, medicationScheduleId, and scheduledAt are required")
	}
	item.Outcome = strings.TrimSpace(item.Outcome)
	if item.Outcome != "given" && item.Outcome != "declined" && item.Outcome != "missed" && item.Outcome != "held" {
		return models.MedicationAdministration{}, invalid("outcome must be given, declined, missed, or held")
	}
	if !textWithin(item.Notes, 2000) {
		return models.MedicationAdministration{}, invalid("notes must be at most 2000 characters")
	}
	return s.repository.RecordMedicationAdministration(ctx, item)
}
func (s *Care) ListMedicationAdministrations(ctx context.Context, clientID int64) ([]models.MedicationAdministration, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListMedicationAdministrations(ctx, clientID)
}
func (s *Care) ReportIncident(ctx context.Context, item models.ClientIncident) (models.ClientIncident, error) {
	item.Type, item.Description, item.ImmediateActions = strings.TrimSpace(item.Type), strings.TrimSpace(item.Description), strings.TrimSpace(item.ImmediateActions)
	item.Severity = strings.TrimSpace(item.Severity)
	if item.ClientID < 0 || item.ReportedByUserID < 0 || item.Type == "" || item.Description == "" {
		return models.ClientIncident{}, invalid("clientId, type, and description are required")
	}
	if item.Severity != "low" && item.Severity != "moderate" && item.Severity != "high" && item.Severity != "critical" {
		return models.ClientIncident{}, invalid("severity must be low, moderate, high, or critical")
	}
	if !textWithin(item.Type, 100) || !textWithin(item.Description, 5000) || !textWithin(item.ImmediateActions, 2000) {
		return models.ClientIncident{}, invalid("incident fields exceed their maximum length")
	}
	if item.VisitID != nil {
		visit, err := s.repository.GetVisit(ctx, *item.VisitID)
		if err != nil {
			return models.ClientIncident{}, err
		}
		if visit.ClientID != item.ClientID {
			return models.ClientIncident{}, invalid("visitId must identify a visit for this client")
		}
	}
	if item.AssignedToUserID != nil {
		assigned, err := s.repository.HasActiveClientAssignment(ctx, *item.AssignedToUserID, item.ClientID)
		if err != nil {
			return models.ClientIncident{}, err
		}
		if !assigned {
			return models.ClientIncident{}, invalid("assignedToUserId must have an active assignment to this client")
		}
	}
	return s.repository.CreateClientIncident(ctx, item)
}
func (s *Care) ListIncidents(ctx context.Context, clientID int64) ([]models.ClientIncident, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListClientIncidents(ctx, clientID)
}
func (s *Care) UpdateIncidentStatus(ctx context.Context, clientID, incidentID, actorID int64, status string) error {
	if clientID < 0 || incidentID < 0 || actorID < 0 {
		return invalid("client, incident, and actor ids must be non-negative integers")
	}
	status = strings.TrimSpace(status)
	if status != "open" && status != "reviewing" && status != "resolved" {
		return invalid("incident status must be open, reviewing, or resolved")
	}
	return s.repository.UpdateIncidentStatus(ctx, clientID, incidentID, actorID, status)
}
func (s *Care) RecordObservation(ctx context.Context, item models.ClientObservation) (models.ClientObservation, error) {
	item.Type, item.TextValue, item.Unit, item.Notes = strings.TrimSpace(item.Type), strings.TrimSpace(item.TextValue), strings.TrimSpace(item.Unit), strings.TrimSpace(item.Notes)
	if item.ClientID < 0 || item.RecordedByUserID < 0 || item.Type == "" || (item.NumericValue == nil && item.TextValue == "") {
		return models.ClientObservation{}, invalid("clientId, type, and a numericValue or textValue are required")
	}
	if !textWithin(item.Type, 100) || !textWithin(item.TextValue, 1000) || !textWithin(item.Unit, 40) || !textWithin(item.Notes, 2000) {
		return models.ClientObservation{}, invalid("observation fields exceed their maximum length")
	}
	if item.NumericValue != nil && (math.IsNaN(*item.NumericValue) || math.IsInf(*item.NumericValue, 0)) {
		return models.ClientObservation{}, invalid("numericValue must be finite")
	}
	if item.VisitID != nil {
		visit, err := s.repository.GetVisit(ctx, *item.VisitID)
		if err != nil {
			return models.ClientObservation{}, err
		}
		if visit.ClientID != item.ClientID {
			return models.ClientObservation{}, invalid("visitId must identify a visit for this client")
		}
	}
	return s.repository.CreateClientObservation(ctx, item)
}
func (s *Care) ListObservations(ctx context.Context, clientID int64) ([]models.ClientObservation, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListClientObservations(ctx, clientID)
}
func textWithin(value string, max int) bool {
	return utf8.RuneCountInString(value) <= max && !strings.ContainsRune(value, '\x00')
}

func (s *Care) CreateCarePlan(ctx context.Context, item models.CarePlan) (models.CarePlan, error) {
	item.Title, item.Goals, item.Instructions = strings.TrimSpace(item.Title), strings.TrimSpace(item.Goals), strings.TrimSpace(item.Instructions)
	if item.ClientID < 0 || item.CreatedByUserID < 0 || item.Title == "" || !textWithin(item.Title, 160) || !textWithin(item.Goals, 3000) || !textWithin(item.Instructions, 5000) {
		return models.CarePlan{}, invalid("clientId and a valid care plan title are required")
	}
	if item.EffectiveFrom != nil && item.EffectiveUntil != nil && item.EffectiveUntil.Before(*item.EffectiveFrom) {
		return models.CarePlan{}, invalid("effectiveUntil cannot precede effectiveFrom")
	}
	if len(item.Tasks) > 100 {
		return models.CarePlan{}, invalid("a care plan may contain at most 100 tasks")
	}
	for i := range item.Tasks {
		item.Tasks[i].Description = strings.TrimSpace(item.Tasks[i].Description)
		item.Tasks[i].Frequency = strings.TrimSpace(item.Tasks[i].Frequency)
		if item.Tasks[i].Description == "" || !textWithin(item.Tasks[i].Description, 500) || !textWithin(item.Tasks[i].Frequency, 120) {
			return models.CarePlan{}, invalid("care plan tasks require a description and supported field lengths")
		}
		item.Tasks[i].Active = true
	}
	return s.repository.CreateCarePlan(ctx, item)
}
func (s *Care) ListCarePlans(ctx context.Context, clientID int64) ([]models.CarePlan, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListCarePlans(ctx, clientID)
}
func (s *Care) SetCarePlanStatus(ctx context.Context, clientID, planID, reviewerID int64, status string) error {
	if clientID < 0 || planID < 0 || reviewerID < 0 {
		return invalid("client, plan, and reviewer ids must be non-negative integers")
	}
	status = strings.TrimSpace(status)
	if status != "active" && status != "archived" {
		return invalid("care plan status must be active or archived")
	}
	return s.repository.SetCarePlanStatus(ctx, clientID, planID, reviewerID, status)
}
func (s *Care) CreateAuthorizedContact(ctx context.Context, item models.AuthorizedContact) (models.AuthorizedContact, error) {
	item.Name, item.Relationship = strings.TrimSpace(item.Name), strings.TrimSpace(item.Relationship)
	item.Phone, item.Email = strings.TrimSpace(item.Phone), strings.ToLower(strings.TrimSpace(item.Email))
	item.PreferredChannel = strings.TrimSpace(item.PreferredChannel)
	if item.ClientID < 0 || item.Name == "" || !textWithin(item.Name, 160) || !textWithin(item.Relationship, 100) || !textWithin(item.Phone, 40) || !textWithin(item.Email, 254) {
		return models.AuthorizedContact{}, invalid("clientId and valid contact details are required")
	}
	if item.PreferredChannel != "" && item.PreferredChannel != "phone" && item.PreferredChannel != "email" && item.PreferredChannel != "sms" {
		return models.AuthorizedContact{}, invalid("preferredChannel must be phone, email, or sms")
	}
	if item.CanReceiveUpdates && item.ConsentRecordedAt == nil {
		return models.AuthorizedContact{}, invalid("consentRecordedAt is required before sharing updates")
	}
	item.Active = true
	return s.repository.CreateAuthorizedContact(ctx, item)
}
func (s *Care) ListAuthorizedContacts(ctx context.Context, clientID int64) ([]models.AuthorizedContact, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListAuthorizedContacts(ctx, clientID)
}
func (s *Care) DeactivateAuthorizedContact(ctx context.Context, clientID, contactID int64) error {
	if clientID < 0 || contactID < 0 {
		return invalid("client and contact ids must be non-negative integers")
	}
	return s.repository.DeactivateAuthorizedContact(ctx, clientID, contactID)
}
func (s *Care) RecordCommunication(ctx context.Context, item models.ClientCommunication) (models.ClientCommunication, error) {
	item.Channel, item.Direction = strings.TrimSpace(item.Channel), strings.TrimSpace(item.Direction)
	item.Summary, item.Outcome = strings.TrimSpace(item.Summary), strings.TrimSpace(item.Outcome)
	if item.ClientID < 0 || item.InitiatedByUserID < 0 || item.Summary == "" || !textWithin(item.Summary, 2000) || !textWithin(item.Outcome, 1000) {
		return models.ClientCommunication{}, invalid("clientId and a valid communication summary are required")
	}
	if item.Channel != "phone" && item.Channel != "email" && item.Channel != "sms" && item.Channel != "in_person" && item.Channel != "in_app" {
		return models.ClientCommunication{}, invalid("channel is not supported")
	}
	if item.Direction != "outbound" && item.Direction != "inbound" {
		return models.ClientCommunication{}, invalid("direction must be inbound or outbound")
	}
	if item.ContactID != nil {
		exists, err := s.repository.HasClientContact(ctx, item.ClientID, *item.ContactID)
		if err != nil {
			return models.ClientCommunication{}, err
		}
		if !exists {
			return models.ClientCommunication{}, invalid("contactId must identify an active contact for this client")
		}
	}
	return s.repository.CreateClientCommunication(ctx, item)
}
func (s *Care) ListCommunications(ctx context.Context, clientID int64) ([]models.ClientCommunication, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListClientCommunications(ctx, clientID)
}
func (s *Care) ListNotifications(ctx context.Context, userID int64) ([]models.UserNotification, error) {
	if userID < 0 {
		return nil, invalid("user id must be a non-negative integer")
	}
	return s.repository.ListUserNotifications(ctx, userID)
}
func (s *Care) UpdateNotification(ctx context.Context, userID, notificationID int64, status string) error {
	if userID < 0 || notificationID < 0 {
		return invalid("user and notification ids must be non-negative integers")
	}
	status = strings.TrimSpace(status)
	if status != "read" && status != "acknowledged" {
		return invalid("status must be read or acknowledged")
	}
	return s.repository.UpdateNotificationStatus(ctx, userID, notificationID, status)
}

func (s *Care) CreateServiceEntry(ctx context.Context, item models.ServiceEntry) (models.ServiceEntry, error) {
	item.Description = strings.TrimSpace(item.Description)
	item.Currency = strings.ToUpper(strings.TrimSpace(item.Currency))
	if item.Currency == "" {
		item.Currency = "INR"
	}
	if item.ClientID < 0 || item.RecordedByUserID < 0 || item.Description == "" || !textWithin(item.Description, 500) || item.Quantity <= 0 || item.Quantity > 999999999.999 || math.IsNaN(item.Quantity) || math.IsInf(item.Quantity, 0) || item.UnitAmountMinor < 0 || !validCurrencyCode(item.Currency) {
		return models.ServiceEntry{}, invalid("service entry fields are invalid")
	}
	if item.VisitID != nil {
		visit, err := s.repository.GetVisit(ctx, *item.VisitID)
		if err != nil {
			return models.ServiceEntry{}, err
		}
		if visit.ClientID != item.ClientID {
			return models.ServiceEntry{}, invalid("visitId must identify a visit for this client")
		}
	}
	return s.repository.CreateServiceEntry(ctx, item)
}
func (s *Care) ListServiceEntries(ctx context.Context, clientID int64) ([]models.ServiceEntry, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListServiceEntries(ctx, clientID)
}
func (s *Care) UpdateServiceEntryStatus(ctx context.Context, clientID, entryID int64, status string) error {
	if clientID < 0 || entryID < 0 {
		return invalid("client and service entry ids must be non-negative integers")
	}
	status = strings.TrimSpace(status)
	if status != "approved" && status != "void" {
		return invalid("status must be approved or void")
	}
	return s.repository.UpdateServiceEntryStatus(ctx, clientID, entryID, status)
}
func (s *Care) CreateServiceInvoice(ctx context.Context, clientID, creatorID int64, entryIDs []int64, discount int64, currency string, dueAt *time.Time) (models.ServiceInvoice, error) {
	if clientID < 0 || creatorID < 0 || len(entryIDs) == 0 || len(entryIDs) > 100 || discount < 0 {
		return models.ServiceInvoice{}, invalid("invoice client, entries, and discount are invalid")
	}
	seen := map[int64]bool{}
	for _, id := range entryIDs {
		if id < 0 || seen[id] {
			return models.ServiceInvoice{}, invalid("entryIds must be unique non-negative integers")
		}
		seen[id] = true
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		currency = "INR"
	}
	if !validCurrencyCode(currency) {
		return models.ServiceInvoice{}, invalid("currency must be a three-letter code")
	}
	if dueAt != nil && dueAt.Before(time.Now().UTC().Truncate(24*time.Hour)) {
		return models.ServiceInvoice{}, invalid("dueAt cannot be in the past")
	}
	return s.repository.CreateServiceInvoice(ctx, clientID, creatorID, entryIDs, discount, currency, dueAt)
}
func (s *Care) ListServiceInvoices(ctx context.Context, clientID int64) ([]models.ServiceInvoice, error) {
	if clientID < 0 {
		return nil, invalid("client id must be a non-negative integer")
	}
	return s.repository.ListServiceInvoices(ctx, clientID)
}
func (s *Care) RecordServicePayment(ctx context.Context, clientID, invoiceID, actorID int64, payment models.ServicePayment) (models.ServicePayment, error) {
	if clientID < 0 || invoiceID < 0 || actorID < 0 || payment.AmountMinor <= 0 {
		return models.ServicePayment{}, invalid("payment client, invoice, and positive amount are required")
	}
	payment.Method = strings.TrimSpace(payment.Method)
	payment.Reference = strings.TrimSpace(payment.Reference)
	if payment.Method != "" && payment.Method != "cash" && payment.Method != "bank_transfer" && payment.Method != "card" && payment.Method != "other" {
		return models.ServicePayment{}, invalid("payment method is not supported")
	}
	if !textWithin(payment.Reference, 160) {
		return models.ServicePayment{}, invalid("payment reference must be at most 160 characters")
	}
	payment.Status = "recorded"
	return s.repository.RecordServicePayment(ctx, clientID, invoiceID, actorID, payment)
}
func (s *Care) ListServicePayments(ctx context.Context, clientID, invoiceID int64) ([]models.ServicePayment, error) {
	if clientID < 0 || invoiceID < 0 {
		return nil, invalid("client and invoice ids must be non-negative integers")
	}
	return s.repository.ListServicePayments(ctx, clientID, invoiceID)
}
func validCurrencyCode(value string) bool {
	if len(value) != 3 {
		return false
	}
	for _, character := range value {
		if character < 'A' || character > 'Z' {
			return false
		}
	}
	return true
}
