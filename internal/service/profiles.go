package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"

	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

// CasdoorProfileCache caches profiles built from Casdoor accounts, keyed by the Casdoor user id.
type CasdoorProfileCache interface {
	GetCasdoorProfile(context.Context, string) (models.UserProfile, bool, error)
	SetCasdoorProfile(context.Context, string, models.UserProfile, time.Duration) error
	DeleteCasdoorProfile(context.Context, string) error
}

// ProfileChanges holds the editable profile fields. A nil field is left unchanged.
type ProfileChanges struct {
	FirstName    *string `json:"firstName"`
	LastName     *string `json:"lastName"`
	DisplayName  *string `json:"displayName"`
	PrimaryPhone *string `json:"primaryPhone"`
	Address      *string `json:"address"`
}

// Profiles serves the authenticated user's profile from Casdoor.
type Profiles struct {
	casdoor  *casdoorsdk.Client
	cache    CasdoorProfileCache
	cacheTTL time.Duration
}

func NewProfiles(casdoor *casdoorsdk.Client, cache CasdoorProfileCache, cacheTTL time.Duration) *Profiles {
	return &Profiles{casdoor: casdoor, cache: cache, cacheTTL: cacheTTL}
}

// Get returns the profile for the Casdoor user uid. The access token must belong to that user.
// When force is true the cache is bypassed and the account is reloaded from Casdoor.
func (s *Profiles) Get(ctx context.Context, accessToken, uid string, force bool) (models.UserProfile, error) {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return models.UserProfile{}, store.ErrNotFound
	}
	if !force {
		if profile, found := s.cachedProfile(ctx, uid); found {
			return profile, nil
		}
	}
	return s.fetch(ctx, accessToken)
}

// Update writes the changed fields to the caller's Casdoor account using the caller's own access
// token, so Casdoor enforces that only the owner can change the account. The cache is refreshed
// from Casdoor afterwards.
func (s *Profiles) Update(ctx context.Context, accessToken string, changes ProfileChanges) (models.UserProfile, error) {
	client := s.casdoor.WithAccessToken(accessToken)
	account, err := client.GetAccount()
	if err != nil {
		return models.UserProfile{}, fmt.Errorf("load Casdoor account: %w", err)
	}
	if account == nil {
		return models.UserProfile{}, store.ErrNotFound
	}

	update := casdoorsdk.User{Owner: account.Owner, Name: account.Name}
	columns := make([]string, 0, 5)
	if err := setProfileText(&update.FirstName, changes.FirstName, "firstName", 100, &columns, "firstName"); err != nil {
		return models.UserProfile{}, err
	}
	if err := setProfileText(&update.LastName, changes.LastName, "lastName", 100, &columns, "lastName"); err != nil {
		return models.UserProfile{}, err
	}
	if err := setProfileText(&update.DisplayName, changes.DisplayName, "displayName", 100, &columns, "displayName"); err != nil {
		return models.UserProfile{}, err
	}
	if err := setProfileText(&update.Phone, changes.PrimaryPhone, "primaryPhone", 100, &columns, "phone"); err != nil {
		return models.UserProfile{}, err
	}
	if changes.Address != nil {
		address := strings.TrimSpace(*changes.Address)
		if len(address) > 1000 {
			return models.UserProfile{}, invalid("address must be at most 1000 characters")
		}
		if address != "" {
			update.Address = []string{address}
		}
		columns = append(columns, "address")
	}
	if len(columns) == 0 {
		return models.UserProfile{}, invalid("at least one editable profile field is required")
	}

	if _, err := client.UpdateUserForColumns(&update, columns); err != nil {
		return models.UserProfile{}, fmt.Errorf("update Casdoor account: %w", err)
	}
	s.invalidateCached(ctx, account.Id)
	return s.fetch(ctx, accessToken)
}

func (s *Profiles) fetch(ctx context.Context, accessToken string) (models.UserProfile, error) {
	account, err := s.casdoor.WithAccessToken(accessToken).GetAccount()
	if err != nil {
		return models.UserProfile{}, fmt.Errorf("load Casdoor account: %w", err)
	}
	if account == nil {
		return models.UserProfile{}, store.ErrNotFound
	}
	profile := ProfileFromCasdoorUser(*account)
	s.cacheProfile(ctx, profile)
	return profile, nil
}

func (s *Profiles) cachedProfile(ctx context.Context, uid string) (models.UserProfile, bool) {
	if s.cache == nil {
		return models.UserProfile{}, false
	}
	profile, found, err := s.cache.GetCasdoorProfile(ctx, uid)
	if err != nil {
		logging.Errorf("read Casdoor profile cache failed: %v", err)
		return models.UserProfile{}, false
	}
	return profile, found
}

func (s *Profiles) cacheProfile(ctx context.Context, profile models.UserProfile) {
	if s.cache == nil || s.cacheTTL <= 0 || profile.UID == "" {
		return
	}
	if err := s.cache.SetCasdoorProfile(ctx, profile.UID, profile, s.cacheTTL); err != nil {
		logging.Errorf("write Casdoor profile cache failed: %v", err)
	}
}

func (s *Profiles) invalidateCached(ctx context.Context, uid string) {
	if s.cache == nil {
		return
	}
	if err := s.cache.DeleteCasdoorProfile(ctx, uid); err != nil {
		logging.Errorf("invalidate Casdoor profile cache failed: %v", err)
	}
}

// ProfileFromCasdoorUser maps a Casdoor account to the UserProfile response format.
// Fields without a Casdoor counterpart (middleName, alternateEmail, secondaryPhone, employeeId,
// aadhaarNumber) are left empty.
func ProfileFromCasdoorUser(user casdoorsdk.User) models.UserProfile {
	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		if role != nil && strings.TrimSpace(role.Name) != "" {
			roles = append(roles, role.Name)
		}
	}

	accountStatus := "approved"
	employmentStatus := "active"
	if user.IsForbidden {
		accountStatus = "rejected"
	}
	if user.IsDeleted {
		accountStatus = "rejected"
		employmentStatus = "deactivated"
	}

	return models.UserProfile{
		EmailID:          user.Email,
		Email:            user.Email,
		UID:              user.Id,
		FirstName:        user.FirstName,
		LastName:         user.LastName,
		DisplayName:      user.DisplayName,
		PrimaryPhone:     user.Phone,
		Address:          joinAddress(user.Address),
		Roles:            roles,
		AccountStatus:    accountStatus,
		EmploymentStatus: employmentStatus,
		PhotoURL:         user.Avatar,
		CreatedAt:        parseCasdoorTime(user.CreatedTime),
		UpdatedAt:        parseCasdoorTime(user.UpdatedTime),
	}
}

func setProfileText(target *string, value *string, field string, maxLength int, columns *[]string, column string) error {
	if value == nil {
		return nil
	}
	text := strings.TrimSpace(*value)
	if len(text) > maxLength {
		return invalid(fmt.Sprintf("%s must be at most %d characters", field, maxLength))
	}
	*target = text
	*columns = append(*columns, column)
	return nil
}

func joinAddress(parts []string) string {
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	return strings.Join(values, ", ")
}

func parseCasdoorTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
