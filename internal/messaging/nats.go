package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/aaptha-admin-bk-app/internal/models"
)

// MessagesSubject is the NATS subject used by the sample publish endpoint and subscriber.
const MessagesSubject = "aaptha.messages"

const (
	// LocationStreamName is the JetStream stream that stores every published location record.
	LocationStreamName = "emp_location_stream"
	// LocationSubject is the subject location records are published on. It matches LocationStreamName's subjects.
	LocationSubject  = "emp.location.created"
	locationSubjects = "emp.location.>"
)

var ErrNotConfigured = errors.New("NATS is not configured")

// Broker wraps a NATS connection and its JetStream context. A nil *Broker means NATS is not configured.
type Broker struct {
	conn *nats.Conn
	js   jetstream.JetStream
}

// Connect opens a NATS connection and ensures the JetStream location stream exists. A blank URL returns a nil Broker and no error.
func Connect(url string) (*Broker, error) {
	if strings.TrimSpace(url) == "" {
		return nil, nil
	}
	conn, err := nats.Connect(url, nats.Name("aaptha-admin-api"), nats.Timeout(5*time.Second))
	if err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}
	js, err := jetstream.New(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("create JetStream context: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      LocationStreamName,
		Subjects:  []string{locationSubjects},
		Storage:   jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy,
	}); err != nil {
		conn.Close()
		return nil, fmt.Errorf("ensure JetStream stream %s: %w", LocationStreamName, err)
	}
	return &Broker{conn: conn, js: js}, nil
}

// PublishLocations publishes each record to the location stream as its own JSON message.
// The location id is the JetStream message id, so JetStream drops duplicate publishes within its dedupe window.
// It returns once JetStream has acknowledged every message or ctx is done.
func (b *Broker) PublishLocations(ctx context.Context, locations []models.Location) error {
	if b == nil {
		return ErrNotConfigured
	}
	futures := make([]jetstream.PubAckFuture, 0, len(locations))
	for _, location := range locations {
		payload, err := json.Marshal(location)
		if err != nil {
			return fmt.Errorf("encode location %s: %w", location.ID, err)
		}
		future, err := b.js.PublishAsync(LocationSubject, payload, jetstream.WithMsgID(location.ID))
		if err != nil {
			return fmt.Errorf("publish location %s to JetStream: %w", location.ID, err)
		}
		futures = append(futures, future)
	}
	for _, future := range futures {
		select {
		case <-future.Ok():
		case err := <-future.Err():
			return fmt.Errorf("JetStream rejected a location publish: %w", err)
		case <-ctx.Done():
			return fmt.Errorf("wait for JetStream acknowledgements: %w", ctx.Err())
		}
	}
	return nil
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
