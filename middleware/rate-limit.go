package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/gin-gonic/gin"
)

const redisRateLimitNamespace = "rateLimit:v2"

// Redis rate limiting intentionally uses a fixed window. The single Lua script
// makes increment, expiry, and the limit decision atomic, while retaining the
// simple fixed-window behavior: traffic at a window boundary can burst up to
// twice the configured limit. Do not replace this with a sliding-window ZSET
// unless that externally visible behavior is intentionally changed.
const redisFixedWindowScript = `
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
local ttl = redis.call('TTL', KEYS[1])
if ttl < 0 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
  ttl = redis.call('TTL', KEYS[1])
end
if count > tonumber(ARGV[1]) then
  return {0, count, ttl}
end
return {1, count, ttl}
`

var inMemoryRateLimiter common.InMemoryRateLimiter

var defNext = func(c *gin.Context) {
	c.Next()
}

func redisIPRateLimitKey(mark string, clientIP string) string {
	return fmt.Sprintf("%s:ip:%s:%s", redisRateLimitNamespace, mark, clientIP)
}

func redisUserRateLimitKey(mark string, userID int) string {
	return fmt.Sprintf("%s:user:%s:%d", redisRateLimitNamespace, mark, userID)
}

func redisReplyInteger(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case string:
		return strconv.ParseInt(typed, 10, 64)
	case []byte:
		return strconv.ParseInt(string(typed), 10, 64)
	default:
		return 0, fmt.Errorf("unexpected Redis integer reply type %T", value)
	}
}

func redisFixedWindowTake(ctx context.Context, key string, maxRequestNum int, duration int64) (bool, int64, int64, error) {
	if common.RDB == nil {
		return false, 0, 0, errors.New("Redis client is not initialized")
	}
	if key == "" {
		return false, 0, 0, errors.New("rate limit key is empty")
	}
	if maxRequestNum <= 0 {
		return false, 0, 0, errors.New("rate limit maximum must be positive")
	}
	if duration <= 0 {
		return false, 0, 0, errors.New("rate limit duration must be positive")
	}

	values, err := common.RDB.Eval(
		ctx,
		redisFixedWindowScript,
		[]string{key},
		maxRequestNum,
		duration,
	).Slice()
	if err != nil {
		return false, 0, 0, err
	}
	if len(values) != 3 {
		return false, 0, 0, fmt.Errorf("unexpected Redis rate limit reply length %d", len(values))
	}

	allowedValue, err := redisReplyInteger(values[0])
	if err != nil {
		return false, 0, 0, err
	}
	count, err := redisReplyInteger(values[1])
	if err != nil {
		return false, 0, 0, err
	}
	ttlSeconds, err := redisReplyInteger(values[2])
	if err != nil {
		return false, 0, 0, err
	}

	return allowedValue == 1, count, ttlSeconds, nil
}

func redisRateLimiter(c *gin.Context, maxRequestNum int, duration int64, mark string) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(
		c.Request.Context(),
		redisIPRateLimitKey(mark, c.ClientIP()),
		maxRequestNum,
		duration,
	)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("rate limit check failed (mark=%s): %v", mark, err))
		c.Status(http.StatusInternalServerError)
		c.Abort()
		return
	}
	if !allowed {
		writeRateLimited(c, ttlSeconds)
	}
}

func memoryRateLimiter(c *gin.Context, maxRequestNum int, duration int64, mark string) {
	key := memoryIPRateLimitKey(mark, c.ClientIP())
	if !inMemoryRateLimiter.Request(key, maxRequestNum, duration) {
		writeRateLimited(c, duration)
		return
	}
}

// writeRateLimited rejects the request with 429 and a Retry-After hint so
// clients can back off instead of treating the rejection as a fatal error.
// The in-memory limiter cannot report the remaining window, so callers
// without a TTL pass the full window duration as a conservative upper bound.
func writeRateLimited(c *gin.Context, retryAfterSeconds int64) {
	if retryAfterSeconds > 0 {
		c.Header("Retry-After", strconv.FormatInt(retryAfterSeconds, 10))
	}
	c.Status(http.StatusTooManyRequests)
	c.Abort()
}

// rateRule yields the limit to enforce for one request. Configurable limits
// read the Security & Limits snapshot each time, so admin changes apply
// without rebuilding the middleware chain.
type rateRule func() security_limits.RateRule

func configuredRule(mark string) rateRule {
	return func() security_limits.RateRule {
		return security_limits.Current().Rate(mark)
	}
}

func fixedRule(maxRequestNum int, duration int64) rateRule {
	return func() security_limits.RateRule {
		return security_limits.RateRule{Enabled: true, Count: maxRequestNum, Duration: duration}
	}
}

// ipRateLimit limits by client IP under mark.
func ipRateLimit(mark string, rule rateRule) func(c *gin.Context) {
	if common.RedisEnabled {
		return func(c *gin.Context) {
			r := rule()
			if !r.Enabled {
				return
			}
			redisRateLimiter(c, r.Count, r.Duration, mark)
		}
	}
	// It's safe to call multi times.
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	return func(c *gin.Context) {
		r := rule()
		if !r.Enabled {
			return
		}
		memoryRateLimiter(c, r.Count, r.Duration, mark)
	}
}

func rateLimitFactory(maxRequestNum int, duration int64, mark string) func(c *gin.Context) {
	return ipRateLimit(mark, fixedRule(maxRequestNum, duration))
}

func GlobalWebRateLimit() func(c *gin.Context) {
	return ipRateLimit(security_limits.GlobalWeb, configuredRule(security_limits.GlobalWeb))
}

// GlobalAPIRateLimit limits every /api request by IP. Load balancer health
// probes of /api/status are exempt while the exemption is on, so they neither
// get 429 nor consume the shared budget of the balancer's address.
func GlobalAPIRateLimit() func(c *gin.Context) {
	limiter := ipRateLimit(security_limits.GlobalAPI, configuredRule(security_limits.GlobalAPI))
	return func(c *gin.Context) {
		if IsExemptHealthCheck(c.Request) {
			return
		}
		limiter(c)
	}
}

// IsExemptHealthCheck reports a GET/HEAD probe of the health check path while
// the exemption is enabled.
func IsExemptHealthCheck(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return r.URL.Path == security_limits.HealthCheckPath && security_limits.Current().HealthCheckExempt
}

// CriticalRateLimit guards login and other sensitive anonymous endpoints.
// Rejected password-login attempts are written to the login failure log.
func CriticalRateLimit() func(c *gin.Context) {
	limiter := ipRateLimit(security_limits.Critical, configuredRule(security_limits.Critical))
	return func(c *gin.Context) {
		limiter(c)
		if c.IsAborted() && c.Writer.Status() == http.StatusTooManyRequests && c.Request.URL.Path == loginPath {
			recordRateLimitedLogin(c)
		}
	}
}

func UserCriticalRateLimit(scope string) func(c *gin.Context) {
	return userRateLimit("UC:"+scope, configuredRule(security_limits.Critical))
}

func DownloadRateLimit() func(c *gin.Context) {
	return rateLimitFactory(common.DownloadRateLimitNum, common.DownloadRateLimitDuration, "DW")
}

func UploadRateLimit() func(c *gin.Context) {
	return rateLimitFactory(common.UploadRateLimitNum, common.UploadRateLimitDuration, "UP")
}

// userRateLimit creates a rate limiter keyed by authenticated user ID
// instead of client IP, making it resistant to proxy rotation attacks.
// Must be used AFTER authentication middleware (UserAuth).
func userRateLimit(mark string, rule rateRule) func(c *gin.Context) {
	if !common.RedisEnabled {
		// It's safe to call multi times.
		inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	}
	return func(c *gin.Context) {
		r := rule()
		if !r.Enabled {
			return
		}
		userID := c.GetInt("id")
		if userID == 0 {
			c.Status(http.StatusUnauthorized)
			c.Abort()
			return
		}
		if common.RedisEnabled {
			userRedisRateLimiter(c, r.Count, r.Duration, redisUserRateLimitKey(mark, userID))
			return
		}
		if !inMemoryRateLimiter.Request(memoryUserRateLimitKey(mark, userID), r.Count, r.Duration) {
			writeRateLimited(c, r.Duration)
		}
	}
}

func userRateLimitFactory(maxRequestNum int, duration int64, mark string) func(c *gin.Context) {
	return userRateLimit(mark, fixedRule(maxRequestNum, duration))
}

// userRedisRateLimiter is like redisRateLimiter but accepts a pre-built key
// (to support user-ID-based keys).
func userRedisRateLimiter(c *gin.Context, maxRequestNum int, duration int64, key string) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(c.Request.Context(), key, maxRequestNum, duration)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("rate limit check failed (key=%s): %v", key, err))
		c.Status(http.StatusInternalServerError)
		c.Abort()
		return
	}
	if !allowed {
		writeRateLimited(c, ttlSeconds)
	}
}

// SearchRateLimit returns a per-user rate limiter for search endpoints.
func SearchRateLimit() func(c *gin.Context) {
	return userRateLimit(security_limits.Search, configuredRule(security_limits.Search))
}

// ExportRateLimit returns a per-user rate limiter for log export submission.
func ExportRateLimit() func(c *gin.Context) {
	return userRateLimit(security_limits.Export, configuredRule(security_limits.Export))
}

func memoryIPRateLimitKey(mark string, clientIP string) string { return mark + clientIP }

func memoryUserRateLimitKey(mark string, userID int) string {
	return fmt.Sprintf("%s:user:%d", mark, userID)
}

// The Security & Limits page inspects and clears the same in-memory buckets.
func init() {
	service.SetSecurityLimitsMemoryLimiter(&inMemoryRateLimiter)
}
