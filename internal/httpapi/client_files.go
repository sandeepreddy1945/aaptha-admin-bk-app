package httpapi

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/service"
)

func listClientFiles(files *service.ClientFiles) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := files.List(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, err, "Unable to list client files.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"files": result})
	}
}

func uploadClientFile(cfg config.Config, files *service.ClientFiles) gin.HandlerFunc {
	return func(c *gin.Context) {
		maxFileBytes := cfg.MaxClientFileBytes
		if maxFileBytes <= 0 {
			maxFileBytes = 20 << 20
		}
		maxRequestBytes := maxFileBytes
		maxInt64 := int64(^uint64(0) >> 1)
		if maxRequestBytes <= maxInt64-(1<<20) {
			maxRequestBytes += 1 << 20
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)
		file, header, err := c.Request.FormFile("file")
		if err != nil {
			if isMaxBytesError(err) {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Client file upload exceeds the configured size limit."})
				return
			}
			badRequest(c, "Upload a file in the multipart field named 'file'.")
			return
		}
		defer file.Close()
		if header.Size > maxFileBytes {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Client file upload exceeds the configured size limit."})
			return
		}
		contentType := "application/octet-stream"
		if rawContentType := strings.TrimSpace(header.Header.Get("Content-Type")); rawContentType != "" {
			parsedType, _, err := mime.ParseMediaType(rawContentType)
			if err != nil {
				badRequest(c, "Uploaded file has an invalid content type.")
				return
			}
			contentType = parsedType
		}
		result, err := files.Upload(c.Request.Context(), c.Param("id"), header.Filename, contentType, header.Size, file)
		if err != nil {
			if isMaxBytesError(err) {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Client file upload exceeds the configured size limit."})
				return
			}
			respondError(c, err, "Unable to upload the client file.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"file": result})
	}
}

func downloadClientFile(files *service.ClientFiles) gin.HandlerFunc {
	return func(c *gin.Context) {
		file, body, err := files.Get(c.Request.Context(), c.Param("id"), c.Param("fileId"))
		if err != nil {
			respondError(c, err, "Unable to download the client file.")
			return
		}
		defer body.Close()
		contentDisposition := mime.FormatMediaType("attachment", map[string]string{"filename": file.Filename})
		if contentDisposition == "" {
			contentDisposition = fmt.Sprintf("attachment; filename=%q", "download")
		}
		c.Header("Content-Type", file.ContentType)
		c.Header("Content-Disposition", contentDisposition)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "private, no-store")
		c.Header("Content-Length", strconv.FormatInt(file.Size, 10))
		if !file.UploadedAt.IsZero() {
			c.Header("Last-Modified", file.UploadedAt.UTC().Format(http.TimeFormat))
		}
		c.Status(http.StatusOK)
		if _, err := io.Copy(c.Writer, body); err != nil {
			logging.Errorf("stream client file download failed: %v", err)
		}
	}
}

func deleteClientFile(files *service.ClientFiles) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := files.Delete(c.Request.Context(), c.Param("id"), c.Param("fileId")); err != nil {
			respondError(c, err, "Unable to delete the client file.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
