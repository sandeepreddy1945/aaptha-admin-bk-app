package httpapi

import (
	"mime"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/service"
)

const maxBillingRequestBytes = 1 << 20

func generateClientInvoice(billing *service.Billing) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input service.InvoiceInput
		if err := bindBillingJSON(c, &input); err != nil {
			return
		}
		pdf, err := billing.GenerateInvoice(c.Request.Context(), c.Param("id"), c.Param("invoiceId"), input)
		if err != nil {
			respondError(c, err, "Unable to generate the invoice PDF.")
			return
		}
		writePDF(c, "invoice-"+c.Param("invoiceId")+".pdf", pdf)
	}
}

func generateClientQuotation(billing *service.Billing) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input service.QuotationInput
		if err := bindBillingJSON(c, &input); err != nil {
			return
		}
		pdf, err := billing.GenerateQuotation(c.Request.Context(), c.Param("id"), c.Param("quotationId"), input)
		if err != nil {
			respondError(c, err, "Unable to generate the quotation PDF.")
			return
		}
		writePDF(c, "quotation-"+c.Param("quotationId")+".pdf", pdf)
	}
}

func bindBillingJSON(c *gin.Context, target any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBillingRequestBytes)
	if err := c.ShouldBindJSON(target); err != nil {
		if isMaxBytesError(err) {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Invoice or quotation request exceeds the 1 MiB limit."})
		} else {
			badRequest(c, "Invalid invoice or quotation JSON.")
		}
		return err
	}
	return nil
}

func writePDF(c *gin.Context, filename string, content []byte) {
	contentDisposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", contentDisposition)
	c.Header("Content-Length", strconv.Itoa(len(content)))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Data(http.StatusOK, "application/pdf", content)
}
