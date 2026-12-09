package messaging

import "time"

// Message is the JSON envelope published on MessagesSubject.
type Message struct {
	Message string    `json:"message"`
	SentAt  time.Time `json:"sentAt"`
}
