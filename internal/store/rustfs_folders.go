package store

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// EnsureFolder creates the bucket if needed, then creates the folder as a zero-byte "<folder>/" object when no object exists under it.
// S3 has no real folders, so an existing prefix with any object counts as an existing folder. An empty folder is the bucket root and needs nothing.
func (s *RustFS) EnsureFolder(ctx context.Context, folder string) error {
	folder = strings.Trim(folder, "/")
	if folder == "" {
		return nil
	}
	if err := s.ensureBucket(ctx); err != nil {
		return fmt.Errorf("ensure RustFS bucket: %w", err)
	}
	prefix := folder + "/"
	result, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket), Prefix: aws.String(prefix), MaxKeys: aws.Int32(1),
	})
	if err != nil {
		return fmt.Errorf("check RustFS folder: %w", err)
	}
	if len(result.Contents) > 0 {
		return nil
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(prefix), Body: bytes.NewReader(nil), ContentLength: aws.Int64(0),
	})
	if err != nil {
		return fmt.Errorf("create RustFS folder: %w", err)
	}
	return nil
}
