package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/aaptha-admin-bk-app/internal/models"
)

var (
	ErrStorageUnavailable = errors.New("client file storage is unavailable")
	fileIDPattern         = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

type ClientFileStorage interface {
	Put(context.Context, models.ClientFile, io.Reader) error
	List(context.Context, string) ([]models.ClientFile, error)
	Get(context.Context, string, string) (models.ClientFile, io.ReadCloser, error)
	Delete(context.Context, string, string) error
}

type ClientFiles struct {
	clients *Clients
	storage ClientFileStorage
}

func NewClientFiles(clients *Clients, storage ClientFileStorage) *ClientFiles {
	return &ClientFiles{clients: clients, storage: storage}
}

func (s *ClientFiles) Upload(ctx context.Context, clientID, filename, contentType string, size int64, body io.Reader) (models.ClientFile, error) {
	client, err := s.clients.Get(ctx, clientID)
	if err != nil {
		return models.ClientFile{}, err
	}
	if s.storage == nil {
		return models.ClientFile{}, ErrStorageUnavailable
	}
	filename = normalizeClientFilename(filename)
	if filename == "" || len(filename) > 255 {
		return models.ClientFile{}, invalid("filename must be between 1 and 255 bytes")
	}
	if size < 0 {
		return models.ClientFile{}, invalid("file size must not be negative")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return models.ClientFile{}, fmt.Errorf("generate client file id: %w", err)
	}
	file := models.ClientFile{
		ID: hex.EncodeToString(idBytes), ClientID: strconv.FormatInt(client.ID, 10), Filename: filename,
		ContentType: contentType, Size: size, UploadedAt: time.Now().UTC(),
	}
	if err := s.storage.Put(ctx, file, body); err != nil {
		return models.ClientFile{}, err
	}
	return file, nil
}

func (s *ClientFiles) List(ctx context.Context, clientID string) ([]models.ClientFile, error) {
	client, err := s.clients.Get(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if s.storage == nil {
		return nil, ErrStorageUnavailable
	}
	return s.storage.List(ctx, strconv.FormatInt(client.ID, 10))
}

func (s *ClientFiles) Get(ctx context.Context, clientID, fileID string) (models.ClientFile, io.ReadCloser, error) {
	client, err := s.clients.Get(ctx, clientID)
	if err != nil {
		return models.ClientFile{}, nil, err
	}
	if !fileIDPattern.MatchString(fileID) {
		return models.ClientFile{}, nil, invalid("file id is invalid")
	}
	if s.storage == nil {
		return models.ClientFile{}, nil, ErrStorageUnavailable
	}
	return s.storage.Get(ctx, strconv.FormatInt(client.ID, 10), fileID)
}

func (s *ClientFiles) Delete(ctx context.Context, clientID, fileID string) error {
	client, err := s.clients.Get(ctx, clientID)
	if err != nil {
		return err
	}
	if !fileIDPattern.MatchString(fileID) {
		return invalid("file id is invalid")
	}
	if s.storage == nil {
		return ErrStorageUnavailable
	}
	return s.storage.Delete(ctx, strconv.FormatInt(client.ID, 10), fileID)
}

func normalizeClientFilename(filename string) string {
	filename = strings.ReplaceAll(filename, `\`, "/")
	filename = path.Base(strings.TrimSpace(filename))
	var clean strings.Builder
	for _, character := range filename {
		if !unicode.IsControl(character) {
			clean.WriteRune(character)
		}
	}
	return strings.TrimSpace(clean.String())
}
