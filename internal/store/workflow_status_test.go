package store

import "testing"

func TestFormatWorkflowTaskKey(t *testing.T) {
	tests := []struct {
		number int64
		want   string
	}{
		{number: 1, want: "TASK-001"},
		{number: 12, want: "TASK-012"},
		{number: 999, want: "TASK-999"},
		{number: 1000, want: "TASK-1000"},
		{number: 99999, want: "TASK-99999"},
		{number: 100000, want: "TASK-100000"},
	}
	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			if got := formatWorkflowTaskKey(test.number); got != test.want {
				t.Errorf("formatWorkflowTaskKey(%d) = %q, want %q", test.number, got, test.want)
			}
		})
	}
}

func TestMapSourceWorkflowStatus(t *testing.T) {
	tests := []struct {
		sourceType   string
		sourceStatus string
		want         string
	}{
		{"contact_inquiry", "new", "open"},
		{"contact_inquiry", "awaiting_customer", "waiting"},
		{"contact_inquiry", "visit_scheduled", "scheduled"},
		{"contact_inquiry", "closed", "closed"},
		{"employee_onboarding", "submitted", "open"},
		{"employee_onboarding", "under_review", "in_progress"},
		{"employee_onboarding", "needs_resubmission", "waiting"},
		{"employee_onboarding", "approved", "completed"},
		{"employee_onboarding", "rejected", "completed"},
		{"care_visit", "scheduled", "scheduled"},
		{"care_visit", "confirmed", "scheduled"},
		{"care_visit", "in_progress", "in_progress"},
		{"care_visit", "missed", "closed"},
		{"care_visit", "cancelled", "cancelled"},
		{"client_incident", "open", "open"},
		{"client_incident", "reviewing", "in_progress"},
		{"client_incident", "resolved", "completed"},
	}
	for _, test := range tests {
		t.Run(test.sourceType+"/"+test.sourceStatus, func(t *testing.T) {
			got, ok := mapSourceWorkflowStatus(test.sourceType, test.sourceStatus)
			if !ok || got != test.want {
				t.Errorf("mapSourceWorkflowStatus(%q, %q) = (%q, %t), want (%q, true)", test.sourceType, test.sourceStatus, got, ok, test.want)
			}
		})
	}
	if got, ok := mapSourceWorkflowStatus("care_visit", "unknown"); ok || got != "" {
		t.Errorf("unknown source status = (%q, %t), want empty,false", got, ok)
	}
}
