package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/googlegmail"
)

type sendEmailRequest struct {
	To      []string `json:"to"`
	Cc      []string `json:"cc"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
}

// sendGmailEmail sends one plain-text email as the configured Gmail sender.
func sendGmailEmail(gmailClient *googlegmail.Gmail) gin.HandlerFunc {
	return func(c *gin.Context) {
		if gmailClient == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "Gmail is not configured."})
			return
		}
		var request sendEmailRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			badRequest(c, "Invalid email JSON; expected to, cc, subject and body.")
			return
		}
		sent, err := gmailClient.Send(c.Request.Context(), googlegmail.Email{
			To:      request.To,
			Cc:      request.Cc,
			Subject: request.Subject,
			Body:    request.Body,
		})
		if errors.Is(err, googlegmail.ErrInvalid) {
			badRequest(c, err.Error())
			return
		}
		if err != nil {
			internalError(c, "Unable to send the email.", err)
			return
		}
		c.JSON(http.StatusOK, sent)
	}
}
