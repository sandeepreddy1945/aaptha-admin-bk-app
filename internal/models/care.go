package models

import "time"

type StaffClientAssignment struct {
	ID               int64     `json:"id"`
	ClientID         int64     `json:"clientId"`
	UserID           int64     `json:"userId"`
	AssignedByUserID int64     `json:"assignedByUserId,omitempty"`
	Role             string    `json:"role"`
	Status           string    `json:"status"`
	StartsAt         time.Time `json:"startsAt"`
	EndsAt           time.Time `json:"endsAt,omitempty"`
	CreatedAt        time.Time `json:"createdAt,omitempty"`
}

type Visit struct {
	ID              int64      `json:"id"`
	ClientID        int64      `json:"clientId"`
	AssignedUserID  int64      `json:"assignedUserId"`
	CreatedByUserID int64      `json:"createdByUserId,omitempty"`
	AddressID       string     `json:"addressId,omitempty"`
	ServiceType     string     `json:"serviceType"`
	ScheduledStart  time.Time  `json:"scheduledStart"`
	ScheduledEnd    time.Time  `json:"scheduledEnd"`
	ActualStart     *time.Time `json:"actualStart,omitempty"`
	ActualEnd       *time.Time `json:"actualEnd,omitempty"`
	Status          string     `json:"status"`
	HandoffNotes    string     `json:"handoffNotes,omitempty"`
	CreatedAt       time.Time  `json:"createdAt,omitempty"`
	UpdatedAt       time.Time  `json:"updatedAt,omitempty"`
}

type VisitEvent struct {
	ID          int64          `json:"id"`
	VisitID     int64          `json:"visitId"`
	ActorUserID int64          `json:"actorUserId,omitempty"`
	Type        string         `json:"type"`
	Details     map[string]any `json:"details,omitempty"`
	OccurredAt  time.Time      `json:"occurredAt"`
}

type CarePlan struct {
	ID               int64          `json:"id"`
	ClientID         int64          `json:"clientId"`
	Version          int            `json:"version"`
	Title            string         `json:"title"`
	Goals            string         `json:"goals,omitempty"`
	Instructions     string         `json:"instructions,omitempty"`
	Status           string         `json:"status"`
	EffectiveFrom    *time.Time     `json:"effectiveFrom,omitempty"`
	EffectiveUntil   *time.Time     `json:"effectiveUntil,omitempty"`
	CreatedByUserID  int64          `json:"createdByUserId,omitempty"`
	ReviewedByUserID int64          `json:"reviewedByUserId,omitempty"`
	CreatedAt        time.Time      `json:"createdAt,omitempty"`
	Tasks            []CarePlanTask `json:"tasks,omitempty"`
}

type CarePlanTask struct {
	ID          int64  `json:"id"`
	CarePlanID  int64  `json:"carePlanId"`
	Description string `json:"description"`
	Frequency   string `json:"frequency,omitempty"`
	Active      bool   `json:"active"`
}

type MedicationSchedule struct {
	ID              int64      `json:"id"`
	ClientID        int64      `json:"clientId"`
	MedicationName  string     `json:"medicationName"`
	Dose            string     `json:"dose"`
	Route           string     `json:"route,omitempty"`
	Schedule        string     `json:"schedule"`
	Instructions    string     `json:"instructions,omitempty"`
	StartsOn        time.Time  `json:"startsOn"`
	EndsOn          *time.Time `json:"endsOn,omitempty"`
	Status          string     `json:"status"`
	EnteredByUserID int64      `json:"enteredByUserId,omitempty"`
	CreatedAt       time.Time  `json:"createdAt,omitempty"`
}

type MedicationAdministration struct {
	ID                   int64     `json:"id"`
	MedicationScheduleID int64     `json:"medicationScheduleId"`
	ClientID             int64     `json:"clientId"`
	VisitID              *int64    `json:"visitId,omitempty"`
	AdministeredByUserID int64     `json:"administeredByUserId,omitempty"`
	ScheduledAt          time.Time `json:"scheduledAt"`
	RecordedAt           time.Time `json:"recordedAt,omitempty"`
	Outcome              string    `json:"outcome"`
	Notes                string    `json:"notes,omitempty"`
}

type ClientIncident struct {
	ID               int64      `json:"id"`
	ClientID         int64      `json:"clientId"`
	VisitID          *int64     `json:"visitId,omitempty"`
	ReportedByUserID int64      `json:"reportedByUserId,omitempty"`
	AssignedToUserID *int64     `json:"assignedToUserId,omitempty"`
	Type             string     `json:"type"`
	Severity         string     `json:"severity"`
	Description      string     `json:"description"`
	ImmediateActions string     `json:"immediateActions,omitempty"`
	Status           string     `json:"status"`
	OccurredAt       time.Time  `json:"occurredAt"`
	ResolvedAt       *time.Time `json:"resolvedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt,omitempty"`
}

type ClientObservation struct {
	ID               int64     `json:"id"`
	ClientID         int64     `json:"clientId"`
	VisitID          *int64    `json:"visitId,omitempty"`
	RecordedByUserID int64     `json:"recordedByUserId,omitempty"`
	Type             string    `json:"type"`
	NumericValue     *float64  `json:"numericValue,omitempty"`
	TextValue        string    `json:"textValue,omitempty"`
	Unit             string    `json:"unit,omitempty"`
	Notes            string    `json:"notes,omitempty"`
	ObservedAt       time.Time `json:"observedAt"`
}

type AuthorizedContact struct {
	ID                int64      `json:"id"`
	ClientID          int64      `json:"clientId"`
	Name              string     `json:"name"`
	Relationship      string     `json:"relationship,omitempty"`
	Phone             string     `json:"phone,omitempty"`
	Email             string     `json:"email,omitempty"`
	IsEmergency       bool       `json:"isEmergency"`
	CanReceiveUpdates bool       `json:"canReceiveUpdates"`
	ConsentRecordedAt *time.Time `json:"consentRecordedAt,omitempty"`
	PreferredChannel  string     `json:"preferredChannel,omitempty"`
	Active            bool       `json:"active"`
}

type ClientCommunication struct {
	ID                int64     `json:"id"`
	ClientID          int64     `json:"clientId"`
	ContactID         *int64    `json:"contactId,omitempty"`
	InitiatedByUserID int64     `json:"initiatedByUserId,omitempty"`
	Channel           string    `json:"channel"`
	Direction         string    `json:"direction"`
	Summary           string    `json:"summary"`
	Outcome           string    `json:"outcome,omitempty"`
	OccurredAt        time.Time `json:"occurredAt"`
}

type ServiceEntry struct {
	ID               int64     `json:"id"`
	ClientID         int64     `json:"clientId"`
	VisitID          *int64    `json:"visitId,omitempty"`
	Description      string    `json:"description"`
	Quantity         float64   `json:"quantity"`
	UnitAmountMinor  int64     `json:"unitAmountMinor"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	RecordedByUserID int64     `json:"recordedByUserId,omitempty"`
	ServiceAt        time.Time `json:"serviceAt"`
}

type ServiceInvoiceEntry struct {
	ServiceEntryID  int64   `json:"serviceEntryId"`
	Quantity        float64 `json:"quantity"`
	UnitAmountMinor int64   `json:"unitAmountMinor"`
}

type ServiceInvoice struct {
	ID            int64                 `json:"id"`
	InvoiceNumber string                `json:"invoiceNumber"`
	ClientID      int64                 `json:"clientId"`
	Status        string                `json:"status"`
	Currency      string                `json:"currency"`
	SubtotalMinor int64                 `json:"subtotalMinor"`
	DiscountMinor int64                 `json:"discountMinor"`
	IssuedAt      *time.Time            `json:"issuedAt,omitempty"`
	DueAt         *time.Time            `json:"dueAt,omitempty"`
	CreatedAt     time.Time             `json:"createdAt,omitempty"`
	Entries       []ServiceInvoiceEntry `json:"entries,omitempty"`
}

type ServicePayment struct {
	ID               int64     `json:"id"`
	InvoiceID        int64     `json:"invoiceId"`
	AmountMinor      int64     `json:"amountMinor"`
	Currency         string    `json:"currency"`
	Method           string    `json:"method,omitempty"`
	Reference        string    `json:"reference,omitempty"`
	Status           string    `json:"status"`
	ReceivedAt       time.Time `json:"receivedAt"`
	RecordedByUserID int64     `json:"recordedByUserId,omitempty"`
}

type UserNotification struct {
	ID             int64      `json:"id"`
	RecipientID    int64      `json:"recipientUserId"`
	ClientID       *int64     `json:"clientId,omitempty"`
	Type           string     `json:"type"`
	Title          string     `json:"title"`
	Message        string     `json:"message"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	ReadAt         *time.Time `json:"readAt,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
}
