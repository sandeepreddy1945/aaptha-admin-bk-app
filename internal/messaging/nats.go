package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

// MessagesSubject is the NATS subject used by the sample publish endpoint and subscriber.
const MessagesSubject = "aaptha.messages"

var ErrNotConfigured = errors.New("NATS is not configured")

// Broker wraps a NATS connection. A nil *Broker means NATS is not configured.
type Broker struct {
	conn *nats.Conn
}

// Connect opens a NATS connection. A blank URL returns a nil Broker and no error.
func Connect(url string) (*Broker, error) {
	if strings.TrimSpace(url) == "" {
		return nil, nil
	}
	conn, err := nats.Connect(url, nats.Name("aaptha-admin-api"), nats.Timeout(5*time.Second))
	if err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}
	return &Broker{conn: conn}, nil
}

// Publish sends data on subject and waits until the server has accepted it.
func (b *Broker) Publish(ctx context.Context, subject string, data []byte) error {
	if b == nil {
		return ErrNotConfigured
	}
	if err := b.conn.Publish(subject, data); err != nil {
		return fmt.Errorf("publish to NATS: %w", err)
	}
	if err := b.conn.FlushWithContext(ctx); err != nil {
		return fmt.Errorf("flush NATS publish: %w", err)
	}
	return nil
}

// Subscribe calls handler for every message received on subject.
func (b *Broker) Subscribe(subject string, handler func(data []byte)) error {
	if b == nil {
		return ErrNotConfigured
	}
	if _, err := b.conn.Subscribe(subject, func(msg *nats.Msg) {
		handler(msg.Data)
	}); err != nil {
		return fmt.Errorf("subscribe to NATS: %w", err)
	}
	if err := b.conn.Flush(); err != nil {
		return fmt.Errorf("flush NATS subscription: %w", err)
	}
	return nil
}

// Close drains and closes the connection. It is safe to call on a nil Broker.
func (b *Broker) Close() error {
	if b == nil {
		return nil
	}
	b.conn.Close()
	return nil
}
