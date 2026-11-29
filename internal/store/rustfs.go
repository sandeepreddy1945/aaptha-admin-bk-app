package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithy "github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/models"
)

type RustFS struct {
	client *s3.Client
	bucket string
}

func NewRustFS(cfg config.Config) (*RustFS, error) {
	if strings.TrimSpace(cfg.RustFSEndpoint) == "" {
		if cfg.RustFSAccessKey != "" || cfg.RustFSSecretKey != "" || cfg.RustFSSecretKeyFile != "" {
			return nil, fmt.Errorf("RustFS credentials require AAPTHA_RUSTFS_ENDPOINT")
		}
		return nil, nil
	}
	endpoint, err := url.ParseRequestURI(cfg.RustFSEndpoint)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" || endpoint.User != nil {
		return nil, fmt.Errorf("AAPTHA_RUSTFS_ENDPOINT must be an absolute HTTP or HTTPS URL")
	}
	if strings.TrimSpace(cfg.RustFSBucket) == "" {
		return nil, fmt.Errorf("AAPTHA_RUSTFS_BUCKET is required when RustFS is configured")
	}
	secretKey := strings.TrimSpace(cfg.RustFSSecretKey)
	if secretKey == "" && strings.TrimSpace(cfg.RustFSSecretKeyFile) != "" {
		secretBytes, err := os.ReadFile(strings.TrimSpace(cfg.RustFSSecretKeyFile))
		if err != nil {
			return nil, fmt.Errorf("read RustFS secret key file: %w", err)
		}
		secretKey = strings.TrimSpace(string(secretBytes))
	}
	accessKey := strings.TrimSpace(cfg.RustFSAccessKey)
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("AAPTHA_RUSTFS_ACCESS_KEY and AAPTHA_RUSTFS_SECRET_KEY or AAPTHA_RUSTFS_SECRET_KEY_FILE are required when RustFS is configured")
	}
	region := strings.TrimSpace(cfg.RustFSRegion)
	if region == "" {
		region = "us-east-1"
	}
	awsConfig := aws.Config{
		Region:      region,
		Credentials: aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
	}
	client := s3.NewFromConfig(awsConfig, func(options *s3.Options) {
		options.BaseEndpoint = aws.String(strings.TrimRight(cfg.RustFSEndpoint, "/"))
		options.UsePathStyle = true
	})
	return &RustFS{client: client, bucket: cfg.RustFSBucket}, nil
}

func (s *RustFS) ForBucket(bucket string) (*RustFS, error) {
	if s == nil {
		return nil, nil
	}
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return nil, fmt.Errorf("RustFS bucket name is required")
	}
	return &RustFS{client: s.client, bucket: bucket}, nil
}

func (s *RustFS) GetPDF(ctx context.Context, key string) ([]byte, bool, error) {
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	if err != nil {
		if isMissingObject(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read PDF from RustFS: %w", err)
	}
	defer result.Body.Close()
	content, err := io.ReadAll(result.Body)
	if err != nil {
		return nil, false, fmt.Errorf("read PDF body from RustFS: %w", err)
	}
	return content, true, nil
}

func (s *RustFS) PutPDF(ctx context.Context, key string, content []byte) error {
	return s.PutBinary(ctx, key, "application/pdf", "", int64(len(content)), bytes.NewReader(content))
}

func (s *RustFS) PutBinary(ctx context.Context, key, contentType, filename string, size int64, body io.Reader) error {
	if err := s.ensureBucket(ctx); err != nil {
		return fmt.Errorf("ensure RustFS bucket: %w", err)
	}
	metadata := map[string]string{}
	if filename != "" {
		metadata["filename"] = url.QueryEscape(filename)
	}
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), Body: body,
		ContentLength: aws.Int64(size), ContentType: aws.String(contentType), Metadata: metadata,
	})
	if err != nil {
		return fmt.Errorf("upload object to RustFS: %w", err)
	}
	return nil
}

func (s *RustFS) GetBinary(ctx context.Context, key string) (io.ReadCloser, string, int64, error) {
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isMissingObject(err) {
			return nil, "", 0, ErrNotFound
		}
		return nil, "", 0, fmt.Errorf("read object from RustFS: %w", err)
	}
	contentType := "application/octet-stream"
	if result.ContentType != nil && *result.ContentType != "" {
		contentType = *result.ContentType
	}
	size := int64(0)
	if result.ContentLength != nil {
		size = *result.ContentLength
	}
	return result.Body, contentType, size, nil
}

func (s *RustFS) DeleteBinary(ctx context.Context, key string) error {
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isMissingObject(err) {
			return ErrNotFound
		}
		return fmt.Errorf("check object in RustFS: %w", err)
	}
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}); err != nil {
		return fmt.Errorf("delete object from RustFS: %w", err)
	}
	return nil
}

func (s *RustFS) Put(ctx context.Context, file models.ClientFile, body io.Reader) error {
	if err := s.ensureBucket(ctx); err != nil {
		return fmt.Errorf("ensure RustFS bucket: %w", err)
	}
	key := clientFileKey(file.ClientID, file.ID)
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          body,
		ContentLength: aws.Int64(file.Size),
		ContentType:   aws.String(file.ContentType),
		Metadata:      map[string]string{"filename": url.QueryEscape(file.Filename)},
	})
	if err != nil {
		return fmt.Errorf("upload client file to RustFS: %w", err)
	}
	return nil
}

func (s *RustFS) List(ctx context.Context, clientID string) ([]models.ClientFile, error) {
	prefix := "clients/" + clientID + "/"
	files := make([]models.ClientFile, 0)
	var continuationToken *string
	for {
		result, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket: aws.String(s.bucket), Prefix: aws.String(prefix), ContinuationToken: continuationToken,
		})
		if err != nil {
			return nil, fmt.Errorf("list client files in RustFS: %w", err)
		}
		for _, object := range result.Contents {
			if object.Key == nil || object.Size == nil {
				continue
			}
			fileID := strings.TrimPrefix(*object.Key, prefix)
			if len(fileID) != 32 || !isHex(fileID) {
				continue
			}
			head, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: object.Key})
			if err != nil {
				return nil, fmt.Errorf("read client file metadata from RustFS: %w", err)
			}
			filename, err := url.QueryUnescape(head.Metadata["filename"])
			if err != nil || filename == "" {
				filename = fileID
			}
			contentType := "application/octet-stream"
			if head.ContentType != nil && *head.ContentType != "" {
				contentType = *head.ContentType
			}
			uploadedAt := time.Time{}
			if object.LastModified != nil {
				uploadedAt = *object.LastModified
			}
			files = append(files, models.ClientFile{
				ID: fileID, ClientID: clientID, Filename: filename, ContentType: contentType,
				Size: *object.Size, UploadedAt: uploadedAt,
			})
		}
		if result.IsTruncated == nil || !*result.IsTruncated || result.NextContinuationToken == nil {
			break
		}
		continuationToken = result.NextContinuationToken
	}
	return files, nil
}

func (s *RustFS) Get(ctx context.Context, clientID, fileID string) (models.ClientFile, io.ReadCloser, error) {
	key := clientFileKey(clientID, fileID)
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isMissingObject(err) {
			return models.ClientFile{}, nil, ErrNotFound
		}
		return models.ClientFile{}, nil, fmt.Errorf("download client file from RustFS: %w", err)
	}
	filename, decodeErr := url.QueryUnescape(result.Metadata["filename"])
	if decodeErr != nil || filename == "" {
		filename = fileID
	}
	contentType := "application/octet-stream"
	if result.ContentType != nil && *result.ContentType != "" {
		contentType = *result.ContentType
	}
	file := models.ClientFile{ID: fileID, ClientID: clientID, Filename: filename, ContentType: contentType}
	if result.ContentLength != nil {
		file.Size = *result.ContentLength
	}
	if result.LastModified != nil {
		file.UploadedAt = *result.LastModified
	}
	return file, result.Body, nil
}

func (s *RustFS) Delete(ctx context.Context, clientID, fileID string) error {
	key := clientFileKey(clientID, fileID)
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isMissingObject(err) {
			return ErrNotFound
		}
		return fmt.Errorf("check client file in RustFS: %w", err)
	}
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}); err != nil {
		return fmt.Errorf("delete client file from RustFS: %w", err)
	}
	return nil
}

func (s *RustFS) ensureBucket(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	if err == nil {
		return nil
	}
	if !isMissingBucket(err) {
		return err
	}
	_, err = s.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(s.bucket)})
	if err != nil && !hasAPIErrorCode(err, "BucketAlreadyOwnedByYou") {
		return err
	}
	return nil
}

func clientFileKey(clientID, fileID string) string {
	return "clients/" + clientID + "/" + fileID
}

func isHex(value string) bool {
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func isMissingBucket(err error) bool {
	if hasAPIErrorCode(err, "NoSuchBucket", "NotFound") {
		return true
	}
	var responseError *smithyhttp.ResponseError
	return errors.As(err, &responseError) && responseError.HTTPStatusCode() == 404
}

func isMissingObject(err error) bool {
	if hasAPIErrorCode(err, "NoSuchKey", "NotFound") {
		return true
	}
	var responseError *smithyhttp.ResponseError
	return errors.As(err, &responseError) && responseError.HTTPStatusCode() == 404
}

func hasAPIErrorCode(err error, codes ...string) bool {
	var apiError smithy.APIError
	if !errors.As(err, &apiError) {
		return false
	}
	for _, code := range codes {
		if apiError.ErrorCode() == code {
			return true
		}
	}
	return false
}
