package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"text/template"

	"github.com/aaptha-admin-bk-app/internal/googlegmail"
)

const (
	onboardingOrganization = "Aaptha"
	onboardingSubject      = "Welcome to Aaptha - Complete Your Onboarding Form"
	maxInviteNameLength    = 200
)

var onboardingInviteTemplate = template.Must(template.New("onboarding_invite").Parse(`Hello {{.Name}},

Welcome to {{.Organization}}! We are glad to have you join us.

To complete your onboarding, please fill in the onboarding form using the link below:

{{.FormURL}}

Please complete the form at your earliest convenience. If you have any questions, reply to this email.

Thank you,
{{.Organization}} HR Team
`))

// OnboardingInvites sends the onboarding form link to a new employee through Gmail.
type OnboardingInvites struct {
	mailer  *googlegmail.Gmail
	formURL string
}

// InviteRequest is one onboarding invite.
type InviteRequest struct {
	Name  string
	Email string
	Cc    []string
}

// NewOnboardingInvites returns nil when Gmail or the onboarding form URL is not configured.
func NewOnboardingInvites(mailer *googlegmail.Gmail, formURL string) (*OnboardingInvites, error) {
	formURL = strings.TrimSpace(formURL)
	if mailer == nil || formURL == "" {
		return nil, nil
	}
	parsed, err := url.ParseRequestURI(formURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("AAPTHA_ONBOARDING_FORM_URL must be an absolute HTTP or HTTPS URL")
	}
	return &OnboardingInvites{mailer: mailer, formURL: formURL}, nil
}

// Invite renders the onboarding template and sends it to the employee.
func (o *OnboardingInvites) Invite(ctx context.Context, request InviteRequest) (googlegmail.SentMessage, error) {
	name := strings.TrimSpace(request.Name)
	if name == "" {
		return googlegmail.SentMessage{}, invalid("name is required")
	}
	if len(name) > maxInviteNameLength || strings.ContainsAny(name, "\r\n") {
		return googlegmail.SentMessage{}, invalid(fmt.Sprintf("name must be one line of at most %d characters", maxInviteNameLength))
	}
	email := strings.TrimSpace(request.Email)
	if email == "" {
		return googlegmail.SentMessage{}, invalid("email is required")
	}
	var body bytes.Buffer
	if err := onboardingInviteTemplate.Execute(&body, map[string]string{
		"Name":         name,
		"Organization": onboardingOrganization,
		"FormURL":      o.formURL,
	}); err != nil {
		return googlegmail.SentMessage{}, fmt.Errorf("render onboarding invite: %w", err)
	}
	sent, err := o.mailer.Send(ctx, googlegmail.Email{
		To:      []string{email},
		Cc:      request.Cc,
		Subject: onboardingSubject,
		Body:    body.String(),
	})
	if errors.Is(err, googlegmail.ErrInvalid) {
		return googlegmail.SentMessage{}, invalid(err.Error())
	}
	return sent, err
}
