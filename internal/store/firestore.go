package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	firebaseRemoteConfig "firebase.google.com/go/v4/remoteconfig"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/models"
)

type Firestore struct {
	DB           *firestore.Client
	Auth         *auth.Client
	RemoteConfig *firebaseRemoteConfig.Client
}

func NewFirestore(ctx context.Context, cfg config.Config) (*Firestore, error) {
	firebaseConfig := &firebase.Config{}
	if cfg.ProjectID != "" {
		firebaseConfig.ProjectID = cfg.ProjectID
	}
	options := make([]option.ClientOption, 0, 1)
	if cfg.CredentialsFile != "" {
		options = append(options, option.WithCredentialsFile(cfg.CredentialsFile))
	}
	app, err := firebase.NewApp(ctx, firebaseConfig, options...)
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase Admin SDK: %w", err)
	}
	db, err := app.Firestore(ctx)
	if err != nil {
		return nil, fmt.Errorf("initialize Firestore: %w", err)
	}
	authClient, err := app.Auth(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize Firebase Auth: %w", err)
	}
	var remoteConfigClient *firebaseRemoteConfig.Client
	if cfg.RemoteConfigEnabled {
		remoteConfigClient, err = app.RemoteConfig(ctx)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("initialize Firebase Remote Config: %w", err)
		}
	}
	return &Firestore{DB: db, Auth: authClient, RemoteConfig: remoteConfigClient}, nil
}

func (s *Firestore) Close() error { return s.DB.Close() }

func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func decodeUserDocument(snapshot *firestore.DocumentSnapshot, user *models.UserProfile) error {
	if err := snapshot.DataTo(user); err != nil {
		return err
	}
	data := snapshot.Data()
	roles, err := parseFirestoreRoles(data["roles"])
	if err != nil {
		return err
	}
	user.Roles = roles
	if len(roles) > 0 {
		user.Role = strings.Join(roles, ",")
	}
	return nil
}

func parseFirestoreRoles(value any) ([]string, error) {
	var values []string
	switch roles := value.(type) {
	case nil:
		return nil, nil
	case string:
		values = strings.Split(roles, ",")
	case []string:
		values = roles
	case []any:
		values = make([]string, 0, len(roles))
		for _, role := range roles {
			value, ok := role.(string)
			if !ok {
				return nil, fmt.Errorf("roles must contain strings, got %T", role)
			}
			values = append(values, value)
		}
	default:
		return nil, fmt.Errorf("roles must be a string or string array, got %T", value)
	}
	parsed := make([]string, 0, len(values))
	for _, role := range values {
		if role = strings.TrimSpace(role); role != "" {
			parsed = append(parsed, role)
		}
	}
	return parsed, nil
}

func (s *Firestore) ListUsers(ctx context.Context) ([]models.UserProfile, error) {
	iter := s.DB.Collection("users").Documents(ctx)
	defer iter.Stop()
	users := make([]models.UserProfile, 0)
	for {
		snapshot, err := iter.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("list Firestore user documents: %w", err)
		}
		var user models.UserProfile
		if err := decodeUserDocument(snapshot, &user); err != nil {
			return nil, fmt.Errorf("decode user document %q: %w", snapshot.Ref.ID, err)
		}
		if user.EmailID == "" {
			user.EmailID = snapshot.Ref.ID
		}
		data := snapshot.Data()
		for _, field := range []string{
			"firstName", "middleName", "lastName", "alternateEmail", "primaryPhone", "secondaryPhone",
			"phoneNumber", "address", "employeeId", "aadhaarNumber",
		} {
			if _, ok := data[field]; ok {
				user.LegacyProfile = true
				break
			}
		}
		users = append(users, user)
	}
	return users, nil
}

func (s *Firestore) GetUserAccess(ctx context.Context, emailID string) (models.UserProfile, error) {
	id := NormalizeEmail(emailID)
	snapshot, err := s.DB.Collection("users").Doc(id).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return models.UserProfile{}, ErrNotFound
		}
		return models.UserProfile{}, fmt.Errorf("get Firestore user access data: %w", err)
	}
	var user models.UserProfile
	if err := decodeUserDocument(snapshot, &user); err != nil {
		return models.UserProfile{}, fmt.Errorf("decode Firestore user access data: %w", err)
	}
	if user.EmailID == "" {
		user.EmailID = id
	}
	return user, nil
}

func (s *Firestore) SetAuthDisabled(ctx context.Context, user models.UserProfile, disabled bool) error {
	uid := strings.TrimSpace(user.UID)
	if uid == "" {
		authUser, err := s.Auth.GetUserByEmail(ctx, NormalizeEmail(user.EmailID))
		if err != nil {
			return fmt.Errorf("find Firebase account for profile: %w", err)
		}
		uid = authUser.UID
	}
	if _, err := s.Auth.UpdateUser(ctx, uid, (&auth.UserToUpdate{}).Disabled(disabled)); err != nil {
		return fmt.Errorf("update Firebase account disabled status: %w", err)
	}
	return nil
}

// UpsertUser replaces the Firestore document with access and identity fields only.
func (s *Firestore) UpsertUser(ctx context.Context, user models.UserProfile) error {
	user.EmailID = NormalizeEmail(user.EmailID)
	if user.EmailID == "" {
		return errors.New("emailId is required to write Firestore user access data")
	}
	ref := s.DB.Collection("users").Doc(user.EmailID)
	var current models.UserProfile
	snapshot, err := ref.Get(ctx)
	if err == nil {
		if err := decodeUserDocument(snapshot, &current); err != nil {
			return fmt.Errorf("decode existing Firestore access data: %w", err)
		}
	} else if status.Code(err) != codes.NotFound {
		return fmt.Errorf("read existing Firestore access data: %w", err)
	}
	if user.UID == "" {
		user.UID = current.UID
	}
	if user.Email == "" {
		user.Email = current.Email
	}
	if user.Email == "" {
		user.Email = user.EmailID
	}
	if user.DisplayName == "" {
		user.DisplayName = current.DisplayName
	}
	if user.PhotoURL == "" {
		user.PhotoURL = current.PhotoURL
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = current.CreatedAt
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	if user.UpdatedAt.IsZero() || current.UpdatedAt.After(user.UpdatedAt) {
		user.UpdatedAt = current.UpdatedAt
	}
	if user.UpdatedAt.IsZero() {
		user.UpdatedAt = time.Now().UTC()
	}
	if user.AccountStatus == "" {
		user.AccountStatus = current.AccountStatus
	}
	if user.AccountStatus == "" {
		user.AccountStatus = "approved"
	}
	if user.EmploymentStatus == "" {
		user.EmploymentStatus = current.EmploymentStatus
	}
	if user.EmploymentStatus == "" {
		user.EmploymentStatus = "active"
	}
	if user.Role == "" && len(user.Roles) == 0 {
		user.Role = current.Role
		user.Roles = current.Roles
	}
	data := map[string]any{
		"uid": user.UID, "emailId": user.EmailID, "email": user.Email,
		"displayName": user.DisplayName, "photoURL": user.PhotoURL,
		"createdAt": user.CreatedAt, "updatedAt": user.UpdatedAt,
		"accountStatus": user.AccountStatus, "employmentStatus": user.EmploymentStatus,
		"previousAccountStatus": user.PreviousAccountStatus,
	}
	if user.Role != "" {
		data["role"] = user.Role
	}
	if len(user.Roles) > 0 {
		data["roles"] = user.Roles
	}
	if _, err := ref.Set(ctx, data); err != nil {
		return fmt.Errorf("write minimal Firestore user access data: %w", err)
	}
	return nil
}

func (s *Firestore) SetUserRoles(ctx context.Context, emailID string, roles []string) error {
	ref := s.DB.Collection("users").Doc(NormalizeEmail(emailID))
	_, err := ref.Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return ErrNotFound
		}
		return fmt.Errorf("read Firestore user before role update: %w", err)
	}
	role := strings.Join(roles, ",")
	_, err = ref.Update(ctx, []firestore.Update{
		{Path: "role", Value: role},
		{Path: "roles", Value: roles},
		{Path: "updatedAt", Value: time.Now().UTC()},
	})
	if err != nil {
		return fmt.Errorf("update Firestore user roles: %w", err)
	}
	return nil
}

func (s *Firestore) DeleteMirroredUser(ctx context.Context, emailID string) error {
	if _, err := s.DB.Collection("users").Doc(NormalizeEmail(emailID)).Delete(ctx); err != nil {
		return fmt.Errorf("delete Firestore user access document: %w", err)
	}
	return nil
}
