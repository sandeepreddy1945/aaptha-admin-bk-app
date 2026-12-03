package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

var (
	ErrValidation      = errors.New("validation error")
	ErrConflict        = store.ErrConflict
	ErrPartialMutation = errors.New("partial mutation")
)

func invalid(message string) error { return fmt.Errorf("%w: %s", ErrValidation, message) }

type UserRepository interface {
	ListUsers(context.Context) ([]models.UserProfile, error)
	GetUser(context.Context, string) (models.UserProfile, error)
	GetUserByID(context.Context, int64) (models.UserProfile, error)
	GeneratePublicID(context.Context, string) (string, error)
	GetUserByUID(context.Context, string) (models.UserProfile, error)
	GetUserByEmployeeID(context.Context, string) (models.UserProfile, error)
	ImportLegacyUser(context.Context, models.UserProfile) error
	SetUserUIDIfMissing(context.Context, string, string) error
	SetUserRole(context.Context, string, string) error
	CreateUser(context.Context, models.UserProfile) error
	UpdateUser(context.Context, models.UserProfile) error
	DeleteUser(context.Context, string) error
	BulkUpsertUsers(context.Context, []models.UserProfile) error
}

type UserMirror interface {
	ListUsers(context.Context) ([]models.UserProfile, error)
	GetUserAccess(context.Context, string) (models.UserProfile, error)
	UpsertUser(context.Context, models.UserProfile) error
	SetUserRoles(context.Context, string, []string) error
	SetAuthDisabled(context.Context, models.UserProfile, bool) error
	DeleteMirroredUser(context.Context, string) error
}

type UserCache interface {
	GetByEmail(context.Context, string) (models.UserProfile, bool, error)
	GetByUID(context.Context, string) (models.UserProfile, bool, error)
	GetByEmployeeID(context.Context, string) (models.UserProfile, bool, error)
	SetUser(context.Context, models.UserProfile, time.Duration) error
	InvalidateUser(context.Context, models.UserProfile) error
}

type Users struct {
	repository UserRepository
	mirror     UserMirror
	cache      UserCache
	cacheTTL   time.Duration
}

func NewUsers(repository UserRepository) *Users {
	return NewUsersWithMirror(repository, nil)
}

func NewUsersWithMirror(repository UserRepository, mirror UserMirror) *Users {
	return NewUsersWithMirrorAndCache(repository, mirror, nil, 0)
}

func NewUsersWithMirrorAndCache(repository UserRepository, mirror UserMirror, cache UserCache, cacheTTL time.Duration) *Users {
	return &Users{repository: repository, mirror: mirror, cache: cache, cacheTTL: cacheTTL}
}

func (s *Users) cachedProfile(ctx context.Context, lookup string, value string) (models.UserProfile, bool) {
	if s.cache == nil {
		return models.UserProfile{}, false
	}
	var user models.UserProfile
	var found bool
	var err error
	switch lookup {
	case "email":
		user, found, err = s.cache.GetByEmail(ctx, value)
	case "uid":
		user, found, err = s.cache.GetByUID(ctx, value)
	case "employeeId":
		user, found, err = s.cache.GetByEmployeeID(ctx, value)
	}
	if err != nil {
		logging.Errorf("read user profile cache failed: %v", err)
		return models.UserProfile{}, false
	}
	return user, found
}

func (s *Users) cacheProfile(ctx context.Context, user models.UserProfile) {
	if s.cache == nil || s.cacheTTL <= 0 {
		return
	}
	if err := s.cache.SetUser(ctx, user, s.cacheTTL); err != nil {
		logging.Errorf("write user profile cache failed: %v", err)
	}
}

func (s *Users) invalidateCachedProfile(ctx context.Context, user models.UserProfile) {
	if s.cache == nil {
		return
	}
	if err := s.cache.InvalidateUser(ctx, user); err != nil {
		logging.Errorf("invalidate user profile cache failed: %v", err)
	}
}

func (s *Users) InvalidateCache(ctx context.Context, user models.UserProfile) {
	s.invalidateCachedProfile(ctx, user)
}

func (s *Users) syncMirror(ctx context.Context, email string) error {
	if s.mirror == nil {
		return nil
	}
	user, err := s.repository.GetUser(ctx, email)
	if err != nil {
		return fmt.Errorf("read PostgreSQL profile for Firestore access sync: %w", err)
	}
	if err := s.mirror.UpsertUser(ctx, user); err != nil {
		return fmt.Errorf("write Firestore user access data: %w", err)
	}
	return nil
}

// MigrateLegacyProfiles imports profile-bearing Firestore users once, then replaces each
// migrated Firestore document with identity and access metadata only.
func (s *Users) MigrateLegacyProfiles(ctx context.Context) error {
	if s.mirror == nil {
		return nil
	}
	legacyUsers, err := s.mirror.ListUsers(ctx)
	if err != nil {
		return fmt.Errorf("list Firestore users for profile migration: %w", err)
	}
	for _, legacy := range legacyUsers {
		legacy.EmailID = store.NormalizeEmail(legacy.EmailID)
		if legacy.EmailID == "" {
			continue
		}
		if hasProfileDetails(legacy) {
			if err := s.repository.ImportLegacyUser(ctx, legacy); err != nil {
				return fmt.Errorf("import legacy Firestore profile %q: %w", legacy.EmailID, err)
			}
		}
		user, err := s.repository.GetUser(ctx, legacy.EmailID)
		if errors.Is(err, store.ErrNotFound) {
			// Keep identity-only documents that do not have a legacy profile row.
			continue
		}
		if err != nil {
			return fmt.Errorf("read PostgreSQL profile after migration for %q: %w", legacy.EmailID, err)
		}
		if user.UID == "" && legacy.UID != "" {
			if err := s.repository.SetUserUIDIfMissing(ctx, user.EmailID, legacy.UID); err != nil {
				return fmt.Errorf("link Firebase UID for migrated profile %q: %w", legacy.EmailID, err)
			}
			user.UID = legacy.UID
		}
		legacyRole := strings.TrimSpace(legacy.Role)
		if legacyRole == "" && len(legacy.Roles) > 0 {
			legacyRole = strings.Join(legacy.Roles, ",")
		}
		if legacyRole != "" {
			if err := s.repository.SetUserRole(ctx, user.EmailID, legacyRole); err != nil {
				return fmt.Errorf("save PostgreSQL roles for migrated profile %q: %w", legacy.EmailID, err)
			}
			user.Role = legacyRole
		}
		user.Roles = legacy.Roles
		if user.DisplayName == "" {
			user.DisplayName = legacy.DisplayName
		}
		if user.PhotoURL == "" {
			user.PhotoURL = legacy.PhotoURL
		}
		if err := s.mirror.UpsertUser(ctx, user); err != nil {
			return fmt.Errorf("reduce Firestore profile %q to access data: %w", legacy.EmailID, err)
		}
		s.invalidateCachedProfile(ctx, legacy)
		s.invalidateCachedProfile(ctx, user)
	}
	return nil
}

func (s *Users) List(ctx context.Context) ([]models.UserProfile, error) {
	users, err := s.repository.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	for index := range users {
		users[index], err = s.hydrateAccess(ctx, users[index])
		if err != nil {
			return nil, err
		}
	}
	return users, nil
}

func (s *Users) Get(ctx context.Context, email string) (models.UserProfile, error) {
	if user, found := s.cachedProfile(ctx, "email", email); found {
		return s.hydrateAccess(ctx, user)
	}
	user, err := s.repository.GetUser(ctx, email)
	if err != nil {
		return models.UserProfile{}, err
	}
	s.cacheProfile(ctx, user)
	return s.hydrateAccess(ctx, user)
}

func (s *Users) GetByID(ctx context.Context, id int64) (models.UserProfile, error) {
	if id < 0 {
		return models.UserProfile{}, invalid("user id must be a non-negative integer")
	}
	user, err := s.repository.GetUserByID(ctx, id)
	if err != nil {
		return models.UserProfile{}, err
	}
	return s.hydrateAccess(ctx, user)
}

func (s *Users) GetByUID(ctx context.Context, uid string) (models.UserProfile, error) {
	if user, found := s.cachedProfile(ctx, "uid", uid); found {
		return s.hydrateAccess(ctx, user)
	}
	user, err := s.repository.GetUserByUID(ctx, uid)
	if err != nil {
		return models.UserProfile{}, err
	}
	s.cacheProfile(ctx, user)
	return s.hydrateAccess(ctx, user)
}

func (s *Users) GetByEmployeeID(ctx context.Context, employeeID string) (models.UserProfile, error) {
	employeeID = strings.TrimSpace(employeeID)
	if employeeID == "" {
		return models.UserProfile{}, invalid("employeeId is required")
	}
	if user, found := s.cachedProfile(ctx, "employeeId", employeeID); found {
		return s.hydrateAccess(ctx, user)
	}
	user, err := s.repository.GetUserByEmployeeID(ctx, employeeID)
	if err != nil {
		return models.UserProfile{}, err
	}
	s.cacheProfile(ctx, user)
	return s.hydrateAccess(ctx, user)
}

func (s *Users) hydrateAccess(ctx context.Context, user models.UserProfile) (models.UserProfile, error) {
	if s.mirror == nil {
		return user, nil
	}
	access, err := s.mirror.GetUserAccess(ctx, user.EmailID)
	if errors.Is(err, store.ErrNotFound) {
		return user, nil
	}
	if err != nil {
		return models.UserProfile{}, fmt.Errorf("load Firestore user access data: %w", err)
	}
	user.Role = access.Role
	user.Roles = access.Roles
	if user.UID == "" {
		user.UID = access.UID
	}
	if user.Email == "" {
		user.Email = access.Email
	}
	if user.DisplayName == "" {
		user.DisplayName = access.DisplayName
	}
	if user.PhotoURL == "" {
		user.PhotoURL = access.PhotoURL
	}
	return user, nil
}

func hasProfileDetails(user models.UserProfile) bool {
	return user.LegacyProfile || user.DisplayName != "" || user.FirstName != "" || user.MiddleName != "" || user.LastName != "" ||
		user.AlternateEmail != "" || user.PrimaryPhone != "" || user.SecondaryPhone != "" ||
		user.PhoneNumber != "" || user.Address != "" || user.EmployeeID != "" || user.AadhaarNumber != ""
}

func (s *Users) SetRoles(ctx context.Context, actorUID, email string, requestedRoles []string) (models.UserProfile, error) {
	roles, err := normalizeAccessRoles(requestedRoles)
	if err != nil {
		return models.UserProfile{}, err
	}
	user, err := s.Get(ctx, email)
	if err != nil {
		return models.UserProfile{}, err
	}
	if actorUID != "" && user.UID == actorUID && containsRole(currentRoles(user), "admin") && !containsRole(roles, "admin") {
		return models.UserProfile{}, ErrConflict
	}
	if s.mirror == nil {
		return models.UserProfile{}, errors.New("Firestore access store is required to update roles")
	}
	role := strings.Join(roles, ",")
	if err := s.repository.SetUserRole(ctx, user.EmailID, role); err != nil {
		return models.UserProfile{}, err
	}
	user.Role = role
	user.Roles = roles
	s.invalidateCachedProfile(ctx, user)
	if err := s.mirror.SetUserRoles(ctx, user.EmailID, roles); err != nil {
		return user, fmt.Errorf("%w: PostgreSQL roles were updated but Firestore role synchronization failed: %v", ErrPartialMutation, err)
	}
	return user, nil
}

func (s *Users) DeactivateByEmployeeID(ctx context.Context, employeeID, actorUID string) (models.UserProfile, error) {
	user, err := s.GetByEmployeeID(ctx, employeeID)
	if err != nil {
		return models.UserProfile{}, err
	}
	if actorUID != "" && user.UID == actorUID {
		return models.UserProfile{}, store.ErrConflict
	}
	if user.EmploymentStatus != "deactivated" {
		user.PreviousAccountStatus = user.AccountStatus
		if user.PreviousAccountStatus == "" {
			user.PreviousAccountStatus = "approved"
		}
		user.AccountStatus = "rejected"
		user.EmploymentStatus = "deactivated"
		user.DeactivatedAt = time.Now().UTC()
		if err := s.repository.UpdateUser(ctx, user); err != nil {
			return models.UserProfile{}, err
		}
		s.invalidateCachedProfile(ctx, user)
	}
	if err := s.syncMirror(ctx, user.EmailID); err != nil {
		return user, fmt.Errorf("%w: profile was blocked but Firestore access synchronization failed: %v", ErrPartialMutation, err)
	}
	if s.mirror == nil {
		return user, fmt.Errorf("%w: Firebase Auth store is unavailable", ErrPartialMutation)
	}
	if err := s.mirror.SetAuthDisabled(ctx, user, true); err != nil {
		return user, fmt.Errorf("%w: profile is blocked, but disabling its Firebase Auth account failed: %v", ErrPartialMutation, err)
	}
	return user, nil
}

func (s *Users) ActivateByEmployeeID(ctx context.Context, employeeID string) (models.UserProfile, error) {
	user, err := s.GetByEmployeeID(ctx, employeeID)
	if err != nil {
		return models.UserProfile{}, err
	}
	if user.EmploymentStatus != "deactivated" {
		return models.UserProfile{}, ErrConflict
	}
	if s.mirror == nil {
		return models.UserProfile{}, errors.New("Firebase Auth store is unavailable")
	}
	if err := s.mirror.SetAuthDisabled(ctx, user, false); err != nil {
		return models.UserProfile{}, err
	}
	user.AccountStatus = user.PreviousAccountStatus
	if user.AccountStatus == "" {
		user.AccountStatus = "approved"
	}
	user.EmploymentStatus = "active"
	user.ActivatedAt = time.Now().UTC()
	user.PreviousAccountStatus = ""
	if err := s.repository.UpdateUser(ctx, user); err != nil {
		return models.UserProfile{}, fmt.Errorf("%w: Firebase Auth account re-enabled, but saving profile activation failed: %v", ErrPartialMutation, err)
	}
	s.invalidateCachedProfile(ctx, user)
	if err := s.syncMirror(ctx, user.EmailID); err != nil {
		return user, fmt.Errorf("%w: profile and Firebase Auth account were reactivated but Firestore access synchronization failed: %v", ErrPartialMutation, err)
	}
	return user, nil
}

func normalizeAccessRoles(values []string) ([]string, error) {
	allowed := map[string]struct{}{"admin": {}, "hr": {}, "user": {}, "employee": {}, "caregiver": {}, "supervisor": {}}
	roles := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		role := strings.ToLower(strings.TrimSpace(value))
		if _, ok := allowed[role]; !ok {
			return nil, invalid("roles may only contain admin, hr, user, employee, caregiver, or supervisor")
		}
		if _, ok := seen[role]; ok {
			continue
		}
		seen[role] = struct{}{}
		roles = append(roles, role)
	}
	if len(roles) == 0 {
		return nil, invalid("at least one role is required")
	}
	return roles, nil
}

func userPublicIDPrefix(roles []string) string {
	if containsRole(roles, "admin") {
		return "ADM"
	}
	if containsRole(roles, "hr") {
		return "HR"
	}
	if containsRole(roles, "employee") || containsRole(roles, "caregiver") || containsRole(roles, "supervisor") {
		return "EMP"
	}
	return "USR"
}

func currentRoles(user models.UserProfile) []string {
	values := append([]string(nil), user.Roles...)
	if user.Role != "" {
		values = append(values, strings.Split(user.Role, ",")...)
	}
	roles := make([]string, 0, len(values))
	for _, role := range values {
		if role = strings.ToLower(strings.TrimSpace(role)); role != "" {
			roles = append(roles, role)
		}
	}
	return roles
}

func containsRole(roles []string, target string) bool {
	for _, role := range roles {
		if role == target {
			return true
		}
	}
	return false
}

func (s *Users) Create(ctx context.Context, user models.UserProfile) error {
	if user.ID != 0 {
		return invalid("user id is generated by the server")
	}
	if err := validateUser(&user); err != nil {
		return err
	}
	if user.AccountStatus == "" {
		user.AccountStatus = "approved"
	}
	if user.EmploymentStatus == "" {
		user.EmploymentStatus = "active"
	}
	roleValues := user.Roles
	if len(roleValues) == 0 && user.Role != "" {
		roleValues = strings.Split(user.Role, ",")
	}
	if len(roleValues) == 0 {
		roleValues = []string{"employee"}
	}
	roles, err := normalizeAccessRoles(roleValues)
	if err != nil {
		return err
	}
	user.Roles = roles
	user.Role = strings.Join(user.Roles, ",")
	if user.PublicID != "" {
		if err := validatePublicID(user.PublicID, userPublicIDPrefix(user.Roles)); err != nil {
			return err
		}
	}
	user.Email = user.EmailID
	initializeRoles := false
	if s.mirror != nil {
		access, accessErr := s.mirror.GetUserAccess(ctx, user.EmailID)
		switch {
		case errors.Is(accessErr, store.ErrNotFound):
			initializeRoles = true
		case accessErr != nil:
			return accessErr
		default:
			initializeRoles = access.Role == "" && len(access.Roles) == 0
		}
	}
	if err := s.repository.CreateUser(ctx, user); err != nil {
		return err
	}
	s.invalidateCachedProfile(ctx, user)
	if err := s.syncMirror(ctx, user.EmailID); err != nil {
		return fmt.Errorf("%w: PostgreSQL profile was created but Firestore access sync failed: %v", ErrPartialMutation, err)
	}
	if initializeRoles && s.mirror != nil {
		if err := s.mirror.SetUserRoles(ctx, user.EmailID, user.Roles); err != nil {
			return fmt.Errorf("%w: PostgreSQL profile was created but Firestore role assignment failed: %v", ErrPartialMutation, err)
		}
	}
	return nil
}

func (s *Users) Update(ctx context.Context, user models.UserProfile) error {
	if err := validateUser(&user); err != nil {
		return err
	}
	current, err := s.repository.GetUser(ctx, user.EmailID)
	if err != nil {
		return err
	}
	user.UID = current.UID
	user.Email = current.EmailID
	if user.Role == "" {
		user.Role = current.Role
	}
	if len(user.Roles) == 0 {
		user.Roles = current.Roles
	}
	if user.Role == "" && len(user.Roles) > 0 {
		user.Role = strings.Join(user.Roles, ",")
	}
	if user.AccountStatus == "" {
		user.AccountStatus = current.AccountStatus
	}
	if user.EmploymentStatus == "" {
		user.EmploymentStatus = current.EmploymentStatus
	}
	if user.PreviousAccountStatus == "" {
		user.PreviousAccountStatus = current.PreviousAccountStatus
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = current.CreatedAt
	}
	if user.Providers == nil {
		user.Providers = current.Providers
	}
	if user.DeactivatedAt.IsZero() {
		user.DeactivatedAt = current.DeactivatedAt
	}
	if user.ActivatedAt.IsZero() {
		user.ActivatedAt = current.ActivatedAt
	}
	if err := s.repository.UpdateUser(ctx, user); err != nil {
		return err
	}
	s.invalidateCachedProfile(ctx, current)
	s.invalidateCachedProfile(ctx, user)
	if err := s.syncMirror(ctx, user.EmailID); err != nil {
		return fmt.Errorf("%w: PostgreSQL profile was updated but Firestore access sync failed: %v", ErrPartialMutation, err)
	}
	return nil
}

func (s *Users) Delete(ctx context.Context, email string) error {
	if strings.TrimSpace(email) == "" {
		return invalid("emailId is required")
	}
	email = store.NormalizeEmail(email)
	user, found := s.cachedProfile(ctx, "email", email)
	if !found {
		var err error
		user, err = s.repository.GetUser(ctx, email)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	if err := s.repository.DeleteUser(ctx, email); err != nil {
		return err
	}
	if user.EmailID == "" {
		user.EmailID = email
	}
	s.invalidateCachedProfile(ctx, user)
	if s.mirror != nil {
		if err := s.mirror.DeleteMirroredUser(ctx, email); err != nil {
			return fmt.Errorf("%w: PostgreSQL profile was deleted but Firestore access data may remain: %v", ErrPartialMutation, err)
		}
	}
	return nil
}

type BulkUploadResult struct {
	Imported int      `json:"imported"`
	Errors   []string `json:"errors,omitempty"`
}

func (s *Users) BulkUpload(ctx context.Context, source io.Reader, maxRows int) (BulkUploadResult, error) {
	reader := csv.NewReader(source)
	records, err := reader.Read()
	if err != nil {
		return BulkUploadResult{}, invalid(fmt.Sprintf("read CSV header: %v", err))
	}
	if len(records) == 0 {
		return BulkUploadResult{}, invalid("CSV header is empty")
	}
	headers := make([]string, len(records))
	seen := make(map[string]bool, len(records))
	allowed := map[string]bool{
		"emailid": true, "email": true, "uid": true, "firstname": true, "middlename": true,
		"lastname": true, "alternateemail": true, "primaryphone": true, "secondaryphone": true,
		"phonenumber": true, "address": true, "employeeid": true, "aadhaarnumber": true,
		"role": true, "accountstatus": true, "displayname": true, "photourl": true,
	}
	for index, header := range records {
		header = strings.TrimSpace(strings.TrimPrefix(header, string([]byte{0xef, 0xbb, 0xbf})))
		key := normalizeHeader(header)
		if key == "" || !allowed[key] {
			return BulkUploadResult{}, invalid(fmt.Sprintf("unsupported CSV column %q", header))
		}
		if seen[key] {
			return BulkUploadResult{}, invalid(fmt.Sprintf("duplicate CSV column %q", header))
		}
		seen[key] = true
		headers[index] = key
	}
	if !seen["emailid"] && !seen["email"] {
		return BulkUploadResult{}, invalid("CSV must include an emailId or email column")
	}

	users := make([]models.UserProfile, 0)
	result := BulkUploadResult{}
	rowCount := 0
	seenEmails := make(map[string]struct{})
	for row := 2; ; row++ {
		record, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return result, invalid(fmt.Sprintf("read CSV row %d: %v", row, readErr))
		}
		rowCount++
		if maxRows > 0 && rowCount > maxRows {
			return result, invalid(fmt.Sprintf("CSV exceeds the maximum of %d rows", maxRows))
		}
		if len(record) != len(headers) {
			result.Errors = append(result.Errors, fmt.Sprintf("row %d: expected %d columns, got %d", row, len(headers), len(record)))
			continue
		}
		values := make(map[string]string, len(record))
		for index, value := range record {
			values[headers[index]] = strings.TrimSpace(value)
		}
		if values["emailid"] == "" {
			values["emailid"] = values["email"]
		}
		user := models.UserProfile{
			EmailID: values["emailid"], UID: values["uid"], FirstName: values["firstname"],
			MiddleName: values["middlename"], LastName: values["lastname"], AlternateEmail: values["alternateemail"],
			PrimaryPhone: values["primaryphone"], SecondaryPhone: values["secondaryphone"], PhoneNumber: values["phonenumber"],
			Address: values["address"], EmployeeID: values["employeeid"], AadhaarNumber: values["aadhaarnumber"],
			Role: values["role"], AccountStatus: values["accountstatus"], DisplayName: values["displayname"], PhotoURL: values["photourl"],
		}
		if err := validateUser(&user); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("row %d: %s", row, err.Error()))
			continue
		}
		if user.Role != "" {
			user.Roles, err = normalizeAccessRoles(strings.Split(user.Role, ","))
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("row %d: %s", row, err.Error()))
				continue
			}
			user.Role = strings.Join(user.Roles, ",")
		}
		if _, exists := seenEmails[user.EmailID]; exists {
			result.Errors = append(result.Errors, fmt.Sprintf("row %d: duplicate emailId %q", row, user.EmailID))
			continue
		}
		seenEmails[user.EmailID] = struct{}{}
		if user.Role == "" {
			user.Role = "employee"
			user.Roles = []string{"employee"}
		}
		if user.AccountStatus == "" {
			user.AccountStatus = "approved"
		}
		user.Email = user.EmailID
		users = append(users, user)
	}
	if len(result.Errors) > 0 {
		return result, invalid("CSV contains invalid rows; no profiles were saved")
	}
	if len(users) == 0 {
		return result, invalid("CSV contains no user rows")
	}
	if err := s.repository.BulkUpsertUsers(ctx, users); err != nil {
		return result, err
	}
	result.Imported = len(users)
	for _, user := range users {
		s.invalidateCachedProfile(ctx, user)
	}
	if s.mirror != nil {
		for _, user := range users {
			if err := s.syncMirror(ctx, user.EmailID); err != nil {
				return result, fmt.Errorf("%w: PostgreSQL bulk import succeeded but Firestore access sync failed: %v", ErrPartialMutation, err)
			}
			if len(user.Roles) > 0 {
				if err := s.mirror.SetUserRoles(ctx, user.EmailID, user.Roles); err != nil {
					return result, fmt.Errorf("%w: PostgreSQL bulk import succeeded but Firestore role update failed: %v", ErrPartialMutation, err)
				}
			}
		}
	}
	return result, nil
}

func validateUser(user *models.UserProfile) error {
	user.EmailID = store.NormalizeEmail(user.EmailID)
	if user.EmailID == "" {
		return invalid("emailId is required")
	}
	parsed, err := mail.ParseAddress(user.EmailID)
	if err != nil || parsed.Address != user.EmailID {
		return invalid("emailId must be a valid email address")
	}
	user.FirstName = strings.TrimSpace(user.FirstName)
	user.LastName = strings.TrimSpace(user.LastName)
	user.DisplayName = strings.TrimSpace(user.DisplayName)
	if user.FirstName == "" && user.DisplayName == "" {
		return invalid("firstName or displayName is required")
	}
	if len(user.FirstName) > 80 {
		return invalid("firstName must be at most 80 characters")
	}
	if len(user.LastName) > 80 {
		return invalid("lastName must be at most 80 characters")
	}
	if len(user.MiddleName) > 80 || len(user.Address) > 1000 || len(user.EmployeeID) > 80 {
		return invalid("profile field exceeds its maximum length")
	}
	if user.AccountStatus != "" && user.AccountStatus != "approved" && user.AccountStatus != "pending" && user.AccountStatus != "rejected" {
		return invalid("accountStatus must be approved, pending, or rejected")
	}
	if user.EmploymentStatus != "" && user.EmploymentStatus != "active" && user.EmploymentStatus != "deactivated" {
		return invalid("employmentStatus must be active or deactivated")
	}
	if user.AlternateEmail != "" {
		alternate := strings.ToLower(strings.TrimSpace(user.AlternateEmail))
		if address, err := mail.ParseAddress(alternate); err != nil || address.Address != alternate {
			return invalid("alternateEmail must be a valid email address")
		}
		user.AlternateEmail = alternate
	}
	if user.Role != "" && len(user.Role) > 128 {
		return invalid("role must be at most 128 characters")
	}
	return nil
}

func normalizeHeader(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(value)
}
