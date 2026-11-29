package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

var ErrOnboardingStorageUnavailable = errors.New("onboarding document storage is unavailable")

type OnboardingRepository interface {
	EnsureOnboardingApplicant(context.Context, string, string, string) (models.EmployeeOnboarding, error)
	ListOnboardingDocumentTypes(context.Context, bool) ([]models.OnboardingDocumentType, error)
	SaveOnboardingDocumentType(context.Context, models.OnboardingDocumentType) error
	GetOnboardingByUID(context.Context, string) (models.EmployeeOnboarding, error)
	GetOnboarding(context.Context, int64) (models.EmployeeOnboarding, error)
	ListOnboarding(context.Context, string) ([]models.EmployeeOnboarding, error)
	GetOnboardingDocument(context.Context, int64) (models.EmployeeOnboardingDocument, string, error)
	SaveOnboardingDocument(context.Context, models.EmployeeOnboardingDocument, *int64) error
	SubmitOnboarding(context.Context, int64, *int64) error
	ReviewOnboarding(context.Context, int64, int64, models.OnboardingReview) error
	ReviewOnboardingDocument(context.Context, int64, int64, models.OnboardingDocumentReview) error
	UserIDByUID(context.Context, string) (int64, error)
}

type OnboardingObjectStorage interface {
	PutBinary(context.Context, string, string, string, int64, io.Reader) error
	GetBinary(context.Context, string) (io.ReadCloser, string, int64, error)
	DeleteBinary(context.Context, string) error
}

type Onboarding struct {
	repository OnboardingRepository
	storage    OnboardingObjectStorage
	maxBytes   int64
}

func NewOnboarding(repository OnboardingRepository, storage OnboardingObjectStorage, maxBytes int64) *Onboarding {
	return &Onboarding{repository: repository, storage: storage, maxBytes: maxBytes}
}

func (s *Onboarding) GetOrCreate(ctx context.Context, uid, email, displayName string) (models.EmployeeOnboarding, error) {
	if strings.TrimSpace(uid) == "" || strings.TrimSpace(email) == "" {
		return models.EmployeeOnboarding{}, invalid("a Firebase account with a verified email is required")
	}
	if _, err := s.repository.EnsureOnboardingApplicant(ctx, uid, email, displayName); err != nil {
		return models.EmployeeOnboarding{}, err
	}
	return s.repository.GetOnboardingByUID(ctx, uid)
}

func (s *Onboarding) ListDocumentTypes(ctx context.Context, includeDisabled bool) ([]models.OnboardingDocumentType, error) {
	return s.repository.ListOnboardingDocumentTypes(ctx, includeDisabled)
}

func (s *Onboarding) SaveDocumentType(ctx context.Context, item models.OnboardingDocumentType) error {
	item.Type = strings.TrimSpace(strings.ToLower(item.Type))
	item.DisplayName = strings.TrimSpace(item.DisplayName)
	if item.Type == "" || len(item.Type) > 64 || item.DisplayName == "" || utf8.RuneCountInString(item.DisplayName) > 120 {
		return invalid("document type and displayName are required and must be within limits")
	}
	if len(item.AllowedMIMETypes) == 0 || len(item.AllowedMIMETypes) > 20 {
		return invalid("allowedMimeTypes must contain between 1 and 20 MIME types")
	}
	for i, value := range item.AllowedMIMETypes {
		mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(value))
		if err != nil || !strings.Contains(mediaType, "/") || mediaType == "application/octet-stream" {
			return invalid("allowedMimeTypes contains an invalid MIME type")
		}
		item.AllowedMIMETypes[i] = mediaType
	}
	return s.repository.SaveOnboardingDocumentType(ctx, item)
}

func (s *Onboarding) UploadDocument(ctx context.Context, uid, email, displayName, documentType, filename, contentType string, size int64, body io.Reader) (models.EmployeeOnboarding, error) {
	if s.storage == nil {
		return models.EmployeeOnboarding{}, ErrOnboardingStorageUnavailable
	}
	if size <= 0 || (s.maxBytes > 0 && size > s.maxBytes) {
		return models.EmployeeOnboarding{}, invalid("document size must be greater than zero and within the configured upload limit")
	}
	documentType = strings.TrimSpace(strings.ToLower(documentType))
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "" || filename == "." || strings.ContainsAny(filename, "\r\n") || utf8.RuneCountInString(filename) > 255 {
		return models.EmployeeOnboarding{}, invalid("a valid filename of at most 255 characters is required")
	}
	contentType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return models.EmployeeOnboarding{}, invalid("a valid content type is required")
	}
	types, err := s.repository.ListOnboardingDocumentTypes(ctx, false)
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	var selected *models.OnboardingDocumentType
	for i := range types {
		if types[i].Type == documentType {
			selected = &types[i]
			break
		}
	}
	if selected == nil {
		return models.EmployeeOnboarding{}, invalid("documentType is not enabled")
	}
	allowed := false
	for _, value := range selected.AllowedMIMETypes {
		if value == contentType || value == "*/*" || (strings.HasSuffix(value, "/*") && strings.HasPrefix(contentType, strings.TrimSuffix(value, "*"))) {
			allowed = true
			break
		}
	}
	if !allowed {
		return models.EmployeeOnboarding{}, invalid("content type is not allowed for this document type")
	}
	application, err := s.GetOrCreate(ctx, uid, email, displayName)
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	actorID, err := s.repository.UserIDByUID(ctx, uid)
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		return models.EmployeeOnboarding{}, fmt.Errorf("generate private onboarding object key: %w", err)
	}
	key := fmt.Sprintf("employees/%d/%s", application.ID, hex.EncodeToString(randomBytes))
	if err := s.storage.PutBinary(ctx, key, contentType, filename, size, body); err != nil {
		return models.EmployeeOnboarding{}, err
	}
	document := models.EmployeeOnboardingDocument{
		OnboardingID: application.ID, DocumentType: documentType, ObjectKey: key,
		OriginalFilename: filename, ContentType: contentType, SizeBytes: size,
	}
	if err := s.repository.SaveOnboardingDocument(ctx, document, &actorID); err != nil {
		if cleanupErr := s.storage.DeleteBinary(ctx, key); cleanupErr != nil && !errors.Is(cleanupErr, store.ErrNotFound) {
			return models.EmployeeOnboarding{}, fmt.Errorf("save onboarding document: %w; orphan object cleanup failed: %v", err, cleanupErr)
		}
		return models.EmployeeOnboarding{}, err
	}
	return s.repository.GetOnboardingByUID(ctx, uid)
}

func (s *Onboarding) Submit(ctx context.Context, uid string) (models.EmployeeOnboarding, error) {
	application, err := s.repository.GetOnboardingByUID(ctx, uid)
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	actorID, err := s.repository.UserIDByUID(ctx, uid)
	if err != nil {
		return models.EmployeeOnboarding{}, err
	}
	if err := s.repository.SubmitOnboarding(ctx, application.ID, &actorID); err != nil {
		if errors.Is(err, store.ErrRequirementsIncomplete) {
			return models.EmployeeOnboarding{}, invalid(err.Error())
		}
		return models.EmployeeOnboarding{}, err
	}
	return s.repository.GetOnboardingByUID(ctx, uid)
}

func (s *Onboarding) List(ctx context.Context, status string) ([]models.EmployeeOnboarding, error) {
	status = strings.TrimSpace(status)
	valid := map[string]bool{"": true, "in_progress": true, "submitted": true, "under_review": true, "needs_resubmission": true, "approved": true, "rejected": true}
	if !valid[status] {
		return nil, invalid("status is not a supported onboarding status")
	}
	return s.repository.ListOnboarding(ctx, status)
}

func (s *Onboarding) Get(ctx context.Context, onboardingID int64) (models.EmployeeOnboarding, error) {
	if onboardingID < 0 {
		return models.EmployeeOnboarding{}, invalid("onboarding id must be a non-negative integer")
	}
	return s.repository.GetOnboarding(ctx, onboardingID)
}

func (s *Onboarding) Review(ctx context.Context, onboardingID, reviewerID int64, review models.OnboardingReview) (models.EmployeeOnboarding, error) {
	if onboardingID < 0 || reviewerID < 0 {
		return models.EmployeeOnboarding{}, invalid("onboarding and reviewer ids must be non-negative integers")
	}
	review.Status = strings.TrimSpace(review.Status)
	if review.Status != "under_review" && review.Status != "needs_resubmission" && review.Status != "approved" && review.Status != "rejected" {
		return models.EmployeeOnboarding{}, invalid("status must be under_review, needs_resubmission, approved, or rejected")
	}
	if utf8.RuneCountInString(review.ReviewerNotes) > 2000 {
		return models.EmployeeOnboarding{}, invalid("reviewerNotes must be at most 2000 characters")
	}
	if err := s.repository.ReviewOnboarding(ctx, onboardingID, reviewerID, review); err != nil {
		return models.EmployeeOnboarding{}, err
	}
	return s.repository.GetOnboarding(ctx, onboardingID)
}

func (s *Onboarding) ReviewDocument(ctx context.Context, documentID, reviewerID int64, review models.OnboardingDocumentReview) error {
	if documentID < 0 || reviewerID < 0 {
		return invalid("document and reviewer ids must be non-negative integers")
	}
	review.Status = strings.TrimSpace(review.Status)
	if review.Status != "accepted" && review.Status != "needs_resubmission" && review.Status != "rejected" {
		return invalid("status must be accepted, needs_resubmission, or rejected")
	}
	if utf8.RuneCountInString(review.ReviewerNotes) > 2000 {
		return invalid("reviewerNotes must be at most 2000 characters")
	}
	return s.repository.ReviewOnboardingDocument(ctx, documentID, reviewerID, review)
}

func (s *Onboarding) DownloadForUID(ctx context.Context, uid string, documentID int64) (models.EmployeeOnboardingDocument, io.ReadCloser, error) {
	document, ownerUID, err := s.repository.GetOnboardingDocument(ctx, documentID)
	if err != nil {
		return models.EmployeeOnboardingDocument{}, nil, err
	}
	if ownerUID != strings.TrimSpace(uid) {
		return models.EmployeeOnboardingDocument{}, nil, store.ErrNotFound
	}
	return s.download(ctx, document)
}

func (s *Onboarding) Download(ctx context.Context, documentID int64) (models.EmployeeOnboardingDocument, io.ReadCloser, error) {
	document, _, err := s.repository.GetOnboardingDocument(ctx, documentID)
	if err != nil {
		return models.EmployeeOnboardingDocument{}, nil, err
	}
	return s.download(ctx, document)
}

func (s *Onboarding) download(ctx context.Context, document models.EmployeeOnboardingDocument) (models.EmployeeOnboardingDocument, io.ReadCloser, error) {
	if s.storage == nil {
		return models.EmployeeOnboardingDocument{}, nil, ErrOnboardingStorageUnavailable
	}
	body, contentType, _, err := s.storage.GetBinary(ctx, document.ObjectKey)
	if err != nil {
		return models.EmployeeOnboardingDocument{}, nil, err
	}
	document.ContentType = contentType
	return document, body, nil
}
