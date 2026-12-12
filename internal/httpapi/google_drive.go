package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/googledrive"
)

// downloadDriveFile streams one Drive file. The wildcard path is the folder path plus the file name.
func downloadDriveFile(googleDrive *googledrive.Drive) gin.HandlerFunc {
	return func(c *gin.Context) {
		if googleDrive == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "Google Drive is not configured."})
			return
		}
		filePath, err := normalizeStoragePath(c.Param("path"))
		if err != nil || filePath == "" {
			badRequest(c, "A valid file path is required.")
			return
		}
		body, file, err := googleDrive.Download(c.Request.Context(), filePath)
		if errors.Is(err, googledrive.ErrNotFound) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The file was not found."})
			return
		}
		if err != nil {
			internalError(c, "Unable to download the file from Google Drive.", err)
			return
		}
		defer body.Close()
		contentType := file.MimeType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(filePath)})
		c.DataFromReader(http.StatusOK, file.Size, contentType, body, map[string]string{"Content-Disposition": disposition})
	}
}

// uploadDriveFile stores the multipart field "file" in the Drive folder given by the path. Missing folders are created.
func uploadDriveFile(googleDrive *googledrive.Drive) gin.HandlerFunc {
	return func(c *gin.Context) {
		if googleDrive == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "Google Drive is not configured."})
			return
		}
		folder, err := normalizeStoragePath(c.Param("path"))
		if err != nil {
			badRequest(c, "A valid folder path is required.")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxFileUploadBytes)
		header, err := c.FormFile("file")
		if err != nil {
			badRequest(c, "A multipart file field named \"file\" is required.")
			return
		}
		if header.Size > maxFileUploadBytes {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "The file exceeds the upload size limit."})
			return
		}
		filename := strings.TrimSpace(filepath.Base(header.Filename))
		if filename == "" || filename == "." || filename == ".." || filename == string(filepath.Separator) {
			badRequest(c, "A valid file name is required.")
			return
		}
		contentType := header.Header.Get("Content-Type")
		if contentType == "" {
			contentType = mime.TypeByExtension(filepath.Ext(filename))
		}
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		src, err := header.Open()
		if err != nil {
			internalError(c, "Unable to read the uploaded file.", err)
			return
		}
		defer src.Close()

		file, err := googleDrive.Upload(c.Request.Context(), folder, filename, contentType, src)
		if err != nil {
			internalError(c, "Unable to upload the file to Google Drive.", err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{
			"folder": folder,
			"file":   file,
		})
	}
}
