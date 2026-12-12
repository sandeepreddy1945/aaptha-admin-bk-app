package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/models"
)

// userRecordListVersionKey holds a counter bumped on every user_profile write. Cached list pages include the
// counter in their key, so a bump makes every cached page miss without scanning Redis keys.
const userRecordListVersionKey = "aaptha:user-record:v1:list-version"

// SetUserRecord caches one user_profile record under its Casdoor id and employee id keys.
func (c *RedisCache) SetUserRecord(ctx context.Context, record models.UserProfileRecord, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("user cache TTL must be positive")
	}
	value, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode cached user record: %w", err)
	}
	keys := userRecordCacheKeys(record)
	if len(keys) == 0 {
		return nil
	}
	conn, reader, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	ttlMillis := ttl.Milliseconds()
	if ttlMillis < 1 {
		ttlMillis = 1
	}
	for _, key := range keys {
		if _, err := sendRedisCommand(reader, conn, "SET", key, string(value), "PX", strconv.FormatInt(ttlMillis, 10)); err != nil {
			return err
		}
	}
	return nil
}

// GetUserRecordByCasdoorID returns the cached user_profile record for a Casdoor user id.
func (c *RedisCache) GetUserRecordByCasdoorID(ctx context.Context, casdoorID string) (models.UserProfileRecord, bool, error) {
	return c.getUserRecord(ctx, userRecordCacheKey("casdoor", strings.TrimSpace(casdoorID)))
}

// GetUserRecordByEmployeeID returns the cached user_profile record for an employee id.
func (c *RedisCache) GetUserRecordByEmployeeID(ctx context.Context, employeeID string) (models.UserProfileRecord, bool, error) {
	return c.getUserRecord(ctx, userRecordCacheKey("employee", strings.TrimSpace(employeeID)))
}

func (c *RedisCache) getUserRecord(ctx context.Context, key string) (models.UserProfileRecord, bool, error) {
	var record models.UserProfileRecord
	found, err := c.getJSON(ctx, key, &record)
	if err != nil || !found {
		return models.UserProfileRecord{}, false, err
	}
	return record, true, nil
}

// UserRecordListVersion returns the current list version. Zero means no user_profile write has been recorded.
func (c *RedisCache) UserRecordListVersion(ctx context.Context) (int64, error) {
	response, err := c.command(ctx, "GET", userRecordListVersionKey)
	if errors.Is(err, errRedisNil) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	value, ok := response.(string)
	if !ok {
		return 0, fmt.Errorf("unexpected Redis GET response %T", response)
	}
	return strconv.ParseInt(value, 10, 64)
}

// BumpUserRecordListVersion invalidates every cached user_profile list page.
func (c *RedisCache) BumpUserRecordListVersion(ctx context.Context) error {
	_, err := c.command(ctx, "INCR", userRecordListVersionKey)
	return err
}

// GetUserRecordPage returns a cached page of user_profile records for the given list version.
func (c *RedisCache) GetUserRecordPage(ctx context.Context, version int64, page, pageSize int) (models.UserProfilePage, bool, error) {
	var result models.UserProfilePage
	found, err := c.getJSON(ctx, userRecordPageCacheKey(version, page, pageSize), &result)
	if err != nil || !found {
		return models.UserProfilePage{}, false, err
	}
	return result, true, nil
}

// SetUserRecordPage caches one page of user_profile records for the given list version.
func (c *RedisCache) SetUserRecordPage(ctx context.Context, version int64, page, pageSize int, result models.UserProfilePage, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("user cache TTL must be positive")
	}
	value, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode cached user record page: %w", err)
	}
	ttlMillis := ttl.Milliseconds()
	if ttlMillis < 1 {
		ttlMillis = 1
	}
	_, err = c.command(ctx, "SET", userRecordPageCacheKey(version, page, pageSize), string(value), "PX", strconv.FormatInt(ttlMillis, 10))
	return err
}

// GetEmployeeDirectory returns the cached employee directory for the given list version.
func (c *RedisCache) GetEmployeeDirectory(ctx context.Context, version int64) ([]models.EmployeeDirectoryEntry, bool, error) {
	var entries []models.EmployeeDirectoryEntry
	found, err := c.getJSON(ctx, employeeDirectoryCacheKey(version), &entries)
	if err != nil || !found {
		return nil, false, err
	}
	return entries, true, nil
}

// SetEmployeeDirectory caches the employee directory for the given list version.
func (c *RedisCache) SetEmployeeDirectory(ctx context.Context, version int64, entries []models.EmployeeDirectoryEntry, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("user cache TTL must be positive")
	}
	value, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encode cached employee directory: %w", err)
	}
	ttlMillis := ttl.Milliseconds()
	if ttlMillis < 1 {
		ttlMillis = 1
	}
	_, err = c.command(ctx, "SET", employeeDirectoryCacheKey(version), string(value), "PX", strconv.FormatInt(ttlMillis, 10))
	return err
}

// getJSON reads key and decodes its JSON value into out. It returns false when the key is missing.
func (c *RedisCache) getJSON(ctx context.Context, key string, out any) (bool, error) {
	response, err := c.command(ctx, "GET", key)
	if errors.Is(err, errRedisNil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	value, ok := response.(string)
	if !ok {
		return false, fmt.Errorf("unexpected Redis GET response %T", response)
	}
	if err := json.Unmarshal([]byte(value), out); err != nil {
		return false, fmt.Errorf("decode cached value: %w", err)
	}
	return true, nil
}

func userRecordCacheKeys(record models.UserProfileRecord) []string {
	keys := make([]string, 0, 2)
	if casdoorID := strings.TrimSpace(record.CasdoorID); casdoorID != "" {
		keys = append(keys, userRecordCacheKey("casdoor", casdoorID))
	}
	if empID := strings.TrimSpace(record.EmpID); empID != "" {
		keys = append(keys, userRecordCacheKey("employee", empID))
	}
	return keys
}

func userRecordCacheKey(kind, value string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(value))
	return "aaptha:user-record:v1:" + kind + ":" + encoded
}

func userRecordPageCacheKey(version int64, page, pageSize int) string {
	return fmt.Sprintf("aaptha:user-record:v1:list:%d:%d:%d", version, page, pageSize)
}

func employeeDirectoryCacheKey(version int64) string {
	return fmt.Sprintf("aaptha:user-record:v1:directory:%d", version)
}
