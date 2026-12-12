package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/store"
)

const maxFileUploadBytes = 100 << 20

// downloadFile streams one object. The wildcard path is the full object key, including the file name.
func downloadFile(files *store.RustFS) gin.HandlerFunc {
	return func(c *gin.Context) {
		if files == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "RustFS is not configured."})
			return
		}
		bucketStore, err := files.ForBucket(c.Param("bucket"))
		if err != nil {
			badRequest(c, err.Error())
			return
		}
		key, err := normalizeStoragePath(c.Param("path"))
		if err != nil || key == "" {
			badRequest(c, "A valid file path is required.")
			return
		}
		body, contentType, size, err := bucketStore.GetBinary(c.Request.Context(), key)
		if errors.Is(err, store.ErrNotFound) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The file was not found."})
			return
		}
		if err != nil {
			internalError(c, "Unable to download the file.", err)
			return
		}
		defer body.Close()
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)})
		c.DataFromReader(http.StatusOK, size, contentType, body, map[string]string{"Content-Disposition": disposition})
	}
}

// uploadFile stores the multipart field "file" under the folder in the path. The folder is created when it does not exist.
func uploadFile(files *store.RustFS) gin.HandlerFunc {
	return func(c *gin.Context) {
		if files == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "RustFS is not configured."})
			return
		}
		bucket := c.Param("bucket")
		bucketStore, err := files.ForBucket(bucket)
		if err != nil {
			badRequest(c, err.Error())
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
		key := filename
		if folder != "" {
			key = folder + "/" + filename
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

		ctx := c.Request.Context()
		if err := bucketStore.EnsureFolder(ctx, folder); err != nil {
			internalError(c, "Unable to create the folder.", err)
			return
		}
		if err := bucketStore.PutBinary(ctx, key, contentType, filename, header.Size, src); err != nil {
			internalError(c, "Unable to upload the file.", err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{
			"bucket":      bucket,
			"key":         key,
			"filename":    filename,
			"size":        header.Size,
			"contentType": contentType,
		})
	}
}

// normalizeStoragePath trims surrounding slashes and rejects empty, "." and ".." segments. An empty result is the bucket root.
func normalizeStoragePath(raw string) (string, error) {
	trimmed := strings.Trim(raw, "/")
	if trimmed == "" {
		return "", nil
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", errors.New("invalid storage path")
		}
	}
	return trimmed, nil
}
