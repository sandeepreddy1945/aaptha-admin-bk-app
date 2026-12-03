package httpapi

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
)

func registerOnboardingRoutes(api *gin.RouterGroup, cfg config.Config, users *service.Users, onboarding *service.Onboarding) {
	routes := api.Group("/onboarding")
	staffOnly := requireRoles(cfg, users, "admin", "hr")
	routes.GET("/document-types", listOnboardingDocumentTypes(onboarding, false))
	routes.PUT("/document-types/:type", staffOnly, saveOnboardingDocumentType(onboarding))
	routes.GET("/me", getMyOnboarding(onboarding))
	routes.POST("/me/documents", uploadMyOnboardingDocument(cfg, onboarding))
	routes.POST("/me/submit", submitMyOnboarding(onboarding))
	routes.GET("/me/documents/:documentId", downloadMyOnboardingDocument(onboarding))
	routes.GET("/applications", staffOnly, listOnboardingApplications(onboarding))
	routes.GET("/applications/:id", staffOnly, getOnboardingApplication(onboarding))
	routes.PATCH("/applications/:id/review", staffOnly, reviewOnboardingApplication(users, onboarding))
	routes.PATCH("/documents/:documentId/review", staffOnly, reviewOnboardingDocument(users, onboarding))
	routes.GET("/documents/:documentId", staffOnly, downloadOnboardingDocument(onboarding))
}

func firebaseIdentity(c *gin.Context) (string, string, string, bool) {
	uidValue, _ := c.Get(uidContextKey)
	uid, ok := uidValue.(string)
	if !ok || strings.TrimSpace(uid) == "" {
		return "", "", "", false
	}
	claims, _ := c.Get(tokenContextKey)
	claimMap, _ := claims.(map[string]interface{})
	email, _ := claimMap["email"].(string)
	displayName, _ := claimMap["name"].(string)
	return uid, strings.TrimSpace(email), strings.TrimSpace(displayName), true
}

func getMyOnboarding(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, email, displayName, ok := firebaseIdentity(c)
		if !ok || email == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "A Firebase account with an email claim is required."})
			return
		}
		application, err := onboarding.GetOrCreate(c.Request.Context(), uid, email, displayName)
		if err != nil {
			respondError(c, err, "Unable to load the employee onboarding application.")
			return
		}
		types, err := onboarding.ListDocumentTypes(c.Request.Context(), false)
		if err != nil {
			internalError(c, "Unable to load onboarding requirements.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"application": application, "documentTypes": types})
	}
}

func listOnboardingDocumentTypes(onboarding *service.Onboarding, includeDisabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		types, err := onboarding.ListDocumentTypes(c.Request.Context(), includeDisabled)
		if err != nil {
			internalError(c, "Unable to load onboarding document types.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"documentTypes": types})
	}
}

func saveOnboardingDocumentType(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		var item models.OnboardingDocumentType
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid onboarding document type JSON.")
			return
		}
		pathType := strings.ToLower(strings.TrimSpace(c.Param("type")))
		if item.Type != "" && strings.ToLower(strings.TrimSpace(item.Type)) != pathType {
			badRequest(c, "Document type in the body must match the URL.")
			return
		}
		item.Type = pathType
		if err := onboarding.SaveDocumentType(c.Request.Context(), item); err != nil {
			respondError(c, err, "Unable to save the onboarding document type.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"documentType": item})
	}
}

func uploadMyOnboardingDocument(cfg config.Config, onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		if cfg.MaxClientFileBytes <= 0 || cfg.MaxClientFileBytes > int64(^uint64(0)>>1)-(1<<20) {
			internalError(c, "The onboarding upload limit is not configured correctly.")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, cfg.MaxClientFileBytes+(1<<20))
		header, err := c.FormFile("file")
		if err != nil {
			status := http.StatusBadRequest
			if isMaxBytesError(err) {
				status = http.StatusRequestEntityTooLarge
			}
			c.AbortWithStatusJSON(status, gin.H{"error": "Upload a document in multipart field 'file' and include documentType."})
			return
		}
		file, err := header.Open()
		if err != nil {
			internalError(c, "Unable to read the uploaded document.", err)
			return
		}
		defer file.Close()
		prefix := make([]byte, 512)
		n, readErr := io.ReadFull(file, prefix)
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			internalError(c, "Unable to inspect the uploaded document.", readErr)
			return
		}
		prefix = prefix[:n]
		contentType, _, _ := mime.ParseMediaType(http.DetectContentType(prefix))
		body := io.MultiReader(bytes.NewReader(prefix), file)
		uid, email, displayName, ok := firebaseIdentity(c)
		if !ok || email == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "A Firebase account with an email claim is required."})
			return
		}
		application, err := onboarding.UploadDocument(c.Request.Context(), uid, email, displayName,
			c.PostForm("documentType"), header.Filename, contentType, header.Size, body)
		if err != nil {
			if isMaxBytesError(err) {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "The uploaded document exceeds the configured size limit."})
				return
			}
			respondError(c, err, "Unable to store the onboarding document.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"application": application})
	}
}

func submitMyOnboarding(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, _, _, ok := firebaseIdentity(c)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		application, err := onboarding.Submit(c.Request.Context(), uid)
		if err != nil {
			respondError(c, err, "Unable to submit the onboarding application.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"application": application})
	}
}

func listOnboardingApplications(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		applications, err := onboarding.List(c.Request.Context(), c.Query("status"))
		if err != nil {
			respondError(c, err, "Unable to list onboarding applications.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"applications": applications})
	}
}

func getOnboardingApplication(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "onboarding id")
		if !ok {
			return
		}
		application, err := onboarding.Get(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to load the onboarding application.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"application": application})
	}
}

func reviewOnboardingApplication(users *service.Users, onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "onboarding id")
		if !ok {
			return
		}
		var review models.OnboardingReview
		if err := c.ShouldBindJSON(&review); err != nil {
			badRequest(c, "Invalid onboarding review JSON.")
			return
		}
		reviewerID, ok := reviewerUserID(c, users)
		if !ok {
			return
		}
		application, err := onboarding.Review(c.Request.Context(), id, reviewerID, review)
		if err == nil {
			if profile, lookupErr := users.GetByID(c.Request.Context(), application.UserID); lookupErr == nil {
				users.InvalidateCache(c.Request.Context(), profile)
			} else {
				logging.Errorf("onboarding review succeeded but employee cache invalidation lookup failed: %v", lookupErr)
			}
		}
		if err != nil {
			respondError(c, err, "Unable to review the onboarding application.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"application": application})
	}
}

func reviewOnboardingDocument(users *service.Users, onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		documentID, ok := parseNonNegativeID(c, "documentId", "document id")
		if !ok {
			return
		}
		var review models.OnboardingDocumentReview
		if err := c.ShouldBindJSON(&review); err != nil {
			badRequest(c, "Invalid onboarding document review JSON.")
			return
		}
		reviewerID, ok := reviewerUserID(c, users)
		if !ok {
			return
		}
		if err := onboarding.ReviewDocument(c.Request.Context(), documentID, reviewerID, review); err != nil {
			respondError(c, err, "Unable to review the onboarding document.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func reviewerUserID(c *gin.Context, users *service.Users) (int64, bool) {
	uidValue, _ := c.Get(uidContextKey)
	uid, ok := uidValue.(string)
	if !ok || uid == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
		return 0, false
	}
	user, err := users.GetByUID(c.Request.Context(), uid)
	if err != nil {
		respondError(c, err, "Unable to load the reviewer profile.")
		return 0, false
	}
	return user.ID, true
}

func downloadMyOnboardingDocument(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		documentID, ok := parseNonNegativeID(c, "documentId", "document id")
		if !ok {
			return
		}
		uidValue, _ := c.Get(uidContextKey)
		uid, _ := uidValue.(string)
		document, body, err := onboarding.DownloadForUID(c.Request.Context(), uid, documentID)
		if err != nil {
			respondError(c, err, "Unable to download the onboarding document.")
			return
		}
		defer body.Close()
		streamOnboardingDocument(c, document, body)
	}
}

func downloadOnboardingDocument(onboarding *service.Onboarding) gin.HandlerFunc {
	return func(c *gin.Context) {
		documentID, ok := parseNonNegativeID(c, "documentId", "document id")
		if !ok {
			return
		}
		document, body, err := onboarding.Download(c.Request.Context(), documentID)
		if err != nil {
			respondError(c, err, "Unable to download the onboarding document.")
			return
		}
		defer body.Close()
		streamOnboardingDocument(c, document, body)
	}
}

func streamOnboardingDocument(c *gin.Context, document models.EmployeeOnboardingDocument, body io.Reader) {
	filename := mime.FormatMediaType("attachment", map[string]string{"filename": document.OriginalFilename})
	c.Header("Content-Disposition", filename)
	c.DataFromReader(http.StatusOK, document.SizeBytes, document.ContentType, body, nil)
}

func parseNonNegativeID(c *gin.Context, parameter, label string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(parameter), 10, 64)
	if err != nil || id < 0 {
		badRequest(c, fmt.Sprintf("%s must be a non-negative integer.", label))
		return 0, false
	}
	return id, true
}
