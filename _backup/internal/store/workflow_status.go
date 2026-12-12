package store

func mapSourceWorkflowStatus(sourceType, sourceStatus string) (string, bool) {
	statuses := map[string]map[string]string{
		"contact_inquiry": {
			"new": "open", "in_progress": "in_progress", "awaiting_customer": "waiting",
			"visit_scheduled": "scheduled", "closed": "closed",
		},
		"employee_onboarding": {
			"submitted": "open", "under_review": "in_progress", "needs_resubmission": "waiting",
			"approved": "completed", "rejected": "completed",
		},
		"care_visit": {
			"scheduled": "scheduled", "confirmed": "scheduled", "in_progress": "in_progress",
			"completed": "completed", "missed": "closed", "cancelled": "cancelled",
		},
		"client_incident": {
			"open": "open", "reviewing": "in_progress", "resolved": "completed",
		},
	}
	mapped, ok := statuses[sourceType][sourceStatus]
	return mapped, ok
}
