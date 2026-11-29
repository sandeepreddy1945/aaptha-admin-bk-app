package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
)

func listServiceEntries(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListServiceEntries(c.Request.Context(), clientID)
		if err != nil {
			respondError(c, err, "Unable to list client service entries.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"serviceEntries": items})
	}
}
func createServiceEntry(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.ServiceEntry
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid service entry JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.RecordedByUserID = clientID, actorID
		created, err := care.CreateServiceEntry(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to create the service entry.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"serviceEntry": created})
	}
}
func updateServiceEntryStatus(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		entryID, ok := parseNonNegativeID(c, "entryId", "entryId")
		if !ok {
			return
		}
		var payload struct {
			Status string `json:"status"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid service entry status JSON.")
			return
		}
		if err := care.UpdateServiceEntryStatus(c.Request.Context(), clientID, entryID, payload.Status); err != nil {
			respondError(c, err, "Unable to update service entry status.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
func listServiceInvoices(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListServiceInvoices(c.Request.Context(), clientID)
		if err != nil {
			respondError(c, err, "Unable to list service invoices.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"invoices": items})
	}
}
func createServiceInvoice(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var payload struct {
			EntryIDs      []int64    `json:"entryIds"`
			DiscountMinor int64      `json:"discountMinor"`
			Currency      string     `json:"currency"`
			DueAt         *time.Time `json:"dueAt"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid service invoice JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		invoice, err := care.CreateServiceInvoice(c.Request.Context(), clientID, actorID, payload.EntryIDs, payload.DiscountMinor, payload.Currency, payload.DueAt)
		if err != nil {
			respondError(c, err, "Unable to create the service invoice.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"invoice": invoice})
	}
}
func listServicePayments(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		invoiceID, ok := parseNonNegativeID(c, "invoiceId", "invoiceId")
		if !ok {
			return
		}
		items, err := care.ListServicePayments(c.Request.Context(), clientID, invoiceID)
		if err != nil {
			respondError(c, err, "Unable to list invoice payments.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"payments": items})
	}
}
func recordServicePayment(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		invoiceID, ok := parseNonNegativeID(c, "invoiceId", "invoiceId")
		if !ok {
			return
		}
		var payment models.ServicePayment
		if err := c.ShouldBindJSON(&payment); err != nil {
			badRequest(c, "Invalid service payment JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		created, err := care.RecordServicePayment(c.Request.Context(), clientID, invoiceID, actorID, payment)
		if err != nil {
			respondError(c, err, "Unable to record the service payment.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"payment": created})
	}
}
