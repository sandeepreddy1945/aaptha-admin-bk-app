package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/messaging"
)

const maxNATSMessageLength = 1024

type publishMessageRequest struct {
	Message string `json:"message"`
}

func publishMessage(broker *messaging.Broker) gin.HandlerFunc {
	return func(c *gin.Context) {
		var payload publishMessageRequest
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid message JSON; message is required.")
			return
		}
		text := strings.TrimSpace(payload.Message)
		if text == "" || len(text) > maxNATSMessageLength {
			badRequest(c, "message must be between 1 and 1024 characters.")
			return
		}
		body, err := json.Marshal(messaging.Message{Message: text, SentAt: time.Now().UTC()})
		if err != nil {
			internalError(c, "Unable to encode the message.", err)
			return
		}
		if err := broker.Publish(c.Request.Context(), messaging.MessagesSubject, body); err != nil {
			if errors.Is(err, messaging.ErrNotConfigured) {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "NATS is not configured."})
				return
			}
			internalError(c, "Unable to publish the message.", err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "published", "subject": messaging.MessagesSubject})
	}
}
