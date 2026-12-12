package googlegmail

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"

	"google.golang.org/api/gmail/v1"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/googleauth"
)

const (
	maxRecipients = 100
	maxSubjectLen = 255
)

// ErrInvalid marks a request that cannot be turned into an email.
var ErrInvalid = errors.New("invalid email")

// Email is one outgoing message. Body is plain text.
type Email struct {
	To      []string
	Cc      []string
	Subject string
	Body    string
}

// SentMessage identifies the message Gmail accepted.
type SentMessage struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
}

// Gmail sends mail as the configured sender through domain-wide delegation. A nil *Gmail means Gmail is not configured.
type Gmail struct {
	service *gmail.Service
	sender  string
}

// New builds the Gmail client from the service account key file, impersonating AAPTHA_GOOGLE_GMAIL_SENDER.
// It returns nil when Gmail is disabled (AAPTHA_GOOGLE_GMAIL_ENABLED=false) or Google credentials are not configured.
func New(ctx context.Context, cfg config.Config) (*Gmail, error) {
	if !cfg.GoogleGmailEnabled {
		return nil, nil
	}
	sender := strings.TrimSpace(cfg.GoogleGmailSender)
	clientOption, err := googleauth.DelegatedClientOption(ctx, cfg, sender, googleauth.GmailSendScope)
	if err != nil {
		return nil, err
	}
	if clientOption == nil {
		return nil, nil
	}
	service, err := gmail.NewService(ctx, clientOption)
	if err != nil {
		return nil, fmt.Errorf("create Gmail service: %w", err)
	}
	return &Gmail{service: service, sender: sender}, nil
}

// Send validates the email, builds an RFC 2822 message and sends it as the sender.
func (g *Gmail) Send(ctx context.Context, email Email) (SentMessage, error) {
	raw, err := g.buildMessage(email)
	if err != nil {
		return SentMessage{}, err
	}
	message, err := g.service.Users.Messages.Send("me", &gmail.Message{
		Raw: base64.URLEncoding.EncodeToString(raw),
	}).Context(ctx).Do()
	if err != nil {
		return SentMessage{}, fmt.Errorf("send email with Gmail: %w", err)
	}
	return SentMessage{ID: message.Id, ThreadID: message.ThreadId}, nil
}

func (g *Gmail) buildMessage(email Email) ([]byte, error) {
	to, err := parseAddresses("to", email.To, true)
	if err != nil {
		return nil, err
	}
	cc, err := parseAddresses("cc", email.Cc, false)
	if err != nil {
		return nil, err
	}
	if len(to)+len(cc) > maxRecipients {
		return nil, fmt.Errorf("%w: at most %d recipients are allowed", ErrInvalid, maxRecipients)
	}
	subject := strings.TrimSpace(email.Subject)
	if subject == "" {
		return nil, fmt.Errorf("%w: subject is required", ErrInvalid)
	}
	if len(subject) > maxSubjectLen || strings.ContainsAny(subject, "\r\n") {
		return nil, fmt.Errorf("%w: subject must be one line of at most %d characters", ErrInvalid, maxSubjectLen)
	}

	var builder strings.Builder
	builder.WriteString("From: " + g.sender + "\r\n")
	builder.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	if len(cc) > 0 {
		builder.WriteString("Cc: " + strings.Join(cc, ", ") + "\r\n")
	}
	builder.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n")
	builder.WriteString("MIME-Version: 1.0\r\n")
	builder.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n")
	builder.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")

	var body strings.Builder
	writer := quotedprintable.NewWriter(&body)
	if _, err := writer.Write([]byte(email.Body)); err != nil {
		return nil, fmt.Errorf("encode email body: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("encode email body: %w", err)
	}
	builder.WriteString(body.String())
	return []byte(builder.String()), nil
}

// parseAddresses returns bare addresses. Parsing rejects header line breaks, so recipients cannot inject headers.
func parseAddresses(field string, values []string, required bool) ([]string, error) {
	addresses := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		parsed, err := mail.ParseAddress(value)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid %s address %q", ErrInvalid, field, value)
		}
		addresses = append(addresses, parsed.Address)
	}
	if required && len(addresses) == 0 {
		return nil, fmt.Errorf("%w: at least one %s address is required", ErrInvalid, field)
	}
	return addresses, nil
}
