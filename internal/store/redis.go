package store

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/models"
)

const redisOperationTimeout = 2 * time.Second

type RedisCache struct {
	address       string
	username      string
	password      string
	database      string
	tls           bool
	tlsServerName string
}

func NewRedisCache(rawURL string) (*RedisCache, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, nil
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse Redis URL: %w", err)
	}
	if parsed.Scheme != "redis" && parsed.Scheme != "rediss" {
		return nil, fmt.Errorf("Redis URL scheme must be redis or rediss")
	}
	host := parsed.Hostname()
	if host == "" {
		return nil, errors.New("Redis URL must include a host")
	}
	port := parsed.Port()
	if port == "" {
		port = "6379"
	}
	database := strings.TrimPrefix(parsed.Path, "/")
	if database != "" {
		databaseNumber, err := strconv.Atoi(database)
		if err != nil || databaseNumber < 0 {
			return nil, fmt.Errorf("Redis URL database must be a non-negative integer")
		}
	}
	cache := &RedisCache{
		address:       net.JoinHostPort(host, port),
		database:      database,
		tls:           parsed.Scheme == "rediss",
		tlsServerName: host,
	}
	if parsed.User != nil {
		cache.username = parsed.User.Username()
		cache.password, _ = parsed.User.Password()
	}
	return cache, nil
}

func (c *RedisCache) GetByEmail(ctx context.Context, email string) (models.UserProfile, bool, error) {
	return c.get(ctx, userCacheKey("email", strings.ToLower(strings.TrimSpace(email))))
}

func (c *RedisCache) GetByUID(ctx context.Context, uid string) (models.UserProfile, bool, error) {
	return c.get(ctx, userCacheKey("uid", strings.TrimSpace(uid)))
}

func (c *RedisCache) GetByEmployeeID(ctx context.Context, employeeID string) (models.UserProfile, bool, error) {
	return c.get(ctx, userCacheKey("employee", strings.TrimSpace(employeeID)))
}

func (c *RedisCache) get(ctx context.Context, key string) (models.UserProfile, bool, error) {
	response, err := c.command(ctx, "GET", key)
	if errors.Is(err, errRedisNil) {
		return models.UserProfile{}, false, nil
	}
	if err != nil {
		return models.UserProfile{}, false, err
	}
	value, ok := response.(string)
	if !ok {
		return models.UserProfile{}, false, fmt.Errorf("unexpected Redis GET response %T", response)
	}
	var user models.UserProfile
	if err := json.Unmarshal([]byte(value), &user); err != nil {
		return models.UserProfile{}, false, fmt.Errorf("decode cached user profile: %w", err)
	}
	return user, true, nil
}

func (c *RedisCache) SetUser(ctx context.Context, user models.UserProfile, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("user cache TTL must be positive")
	}
	value, err := json.Marshal(user)
	if err != nil {
		return fmt.Errorf("encode cached user profile: %w", err)
	}
	keys := userCacheKeys(user)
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

func (c *RedisCache) InvalidateUser(ctx context.Context, user models.UserProfile) error {
	keys := userCacheKeys(user)
	if email := strings.TrimSpace(user.EmailID); email != "" {
		cached, found, err := c.GetByEmail(ctx, email)
		if err == nil && found {
			keys = append(keys, userCacheKeys(cached)...)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	uniqueKeys := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		uniqueKeys = append(uniqueKeys, key)
	}
	args := append([]string{"DEL"}, uniqueKeys...)
	_, err := c.command(ctx, args...)
	return err
}

func (c *RedisCache) GetCasdoorProfile(ctx context.Context, uid string) (models.UserProfile, bool, error) {
	return c.get(ctx, casdoorProfileCacheKey(uid))
}

func (c *RedisCache) SetCasdoorProfile(ctx context.Context, uid string, user models.UserProfile, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("user cache TTL must be positive")
	}
	value, err := json.Marshal(user)
	if err != nil {
		return fmt.Errorf("encode cached Casdoor profile: %w", err)
	}
	ttlMillis := ttl.Milliseconds()
	if ttlMillis < 1 {
		ttlMillis = 1
	}
	_, err = c.command(ctx, "SET", casdoorProfileCacheKey(uid), string(value), "PX", strconv.FormatInt(ttlMillis, 10))
	return err
}

func (c *RedisCache) DeleteCasdoorProfile(ctx context.Context, uid string) error {
	_, err := c.command(ctx, "DEL", casdoorProfileCacheKey(uid))
	return err
}

func (c *RedisCache) Close() error { return nil }

func casdoorProfileCacheKey(uid string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(uid)))
	return "aaptha:casdoor-profile:v1:" + encoded
}

func userCacheKeys(user models.UserProfile) []string {
	keys := make([]string, 0, 3)
	if email := strings.ToLower(strings.TrimSpace(user.EmailID)); email != "" {
		keys = append(keys, userCacheKey("email", email))
	}
	if uid := strings.TrimSpace(user.UID); uid != "" {
		keys = append(keys, userCacheKey("uid", uid))
	}
	if employeeID := strings.TrimSpace(user.EmployeeID); employeeID != "" {
		keys = append(keys, userCacheKey("employee", employeeID))
	}
	return keys
}

func userCacheKey(kind, value string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(value))
	return "aaptha:user-profile:v2:" + kind + ":" + encoded
}

var errRedisNil = errors.New("Redis nil response")

func (c *RedisCache) command(ctx context.Context, args ...string) (any, error) {
	conn, reader, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	return sendRedisCommand(reader, conn, args...)
}

func (c *RedisCache) connect(ctx context.Context) (net.Conn, *bufio.Reader, error) {
	dialer := &net.Dialer{Timeout: redisOperationTimeout}
	var conn net.Conn
	var err error
	if c.tls {
		dialerTLS := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: c.tlsServerName, MinVersion: tls.VersionTLS12}}
		conn, err = dialerTLS.DialContext(ctx, "tcp", c.address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", c.address)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("connect to Redis: %w", err)
	}
	deadline := time.Now().Add(redisOperationTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	reader := bufio.NewReader(conn)
	if c.password != "" {
		var authArgs []string
		if c.username != "" {
			authArgs = []string{"AUTH", c.username, c.password}
		} else {
			authArgs = []string{"AUTH", c.password}
		}
		if _, err := sendRedisCommand(reader, conn, authArgs...); err != nil {
			stopClose()
			_ = conn.Close()
			return nil, nil, fmt.Errorf("authenticate with Redis: %w", err)
		}
	}
	if c.database != "" && c.database != "0" {
		if _, err := sendRedisCommand(reader, conn, "SELECT", c.database); err != nil {
			stopClose()
			_ = conn.Close()
			return nil, nil, fmt.Errorf("select Redis database: %w", err)
		}
	}
	stopClose()
	return conn, reader, nil
}

func sendRedisCommand(reader *bufio.Reader, conn net.Conn, args ...string) (any, error) {
	writer := bufio.NewWriter(conn)
	if _, err := fmt.Fprintf(writer, "*%d\r\n", len(args)); err != nil {
		return nil, err
	}
	for _, arg := range args {
		if _, err := fmt.Fprintf(writer, "$%d\r\n%s\r\n", len(arg), arg); err != nil {
			return nil, err
		}
	}
	if err := writer.Flush(); err != nil {
		return nil, err
	}
	return readRedisResponse(reader)
}

func readRedisResponse(reader *bufio.Reader) (any, error) {
	responseType, err := reader.ReadByte()
	if err != nil {
		return nil, err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	switch responseType {
	case '+':
		return line, nil
	case '-':
		return nil, errors.New(line)
	case ':':
		return strconv.ParseInt(line, 10, 64)
	case '$':
		length, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if length == -1 {
			return nil, errRedisNil
		}
		if length < 0 {
			return nil, fmt.Errorf("invalid Redis bulk-string length %d", length)
		}
		value := make([]byte, length+2)
		if _, err := io.ReadFull(reader, value); err != nil {
			return nil, err
		}
		if value[length] != '\r' || value[length+1] != '\n' {
			return nil, errors.New("invalid Redis bulk-string terminator")
		}
		return string(value[:length]), nil
	default:
		return nil, fmt.Errorf("unsupported Redis response type %q", responseType)
	}
}
