package middleware

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Context keys set by UsageAPIAuth.
const (
	UsageAPIModelLimitsKey = "usage_api_model_limits" // []string, set only when the token limits models
)

func abortUsageAPI(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"success": false, "message": message})
}

// UsageAPIAuth authenticates the customer usage API (/v1/usage/*) with an
// sk- token. A token grants read access to its whole account. Disabled and
// expired tokens are refused; an exhausted token is still accepted, because a
// customer who ran out of quota is exactly the one who needs their bills. The
// caller must satisfy the token's IP allow-list. Relay-only checks such as token group availability are
// skipped: a customer whose group was retired must still be able to read
// their bills. Failures use the API's {success,message} envelope.
func UsageAPIAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		raw, ok := authorizationToken(c.GetHeader("Authorization"))
		if !ok {
			abortUsageAPI(c, http.StatusUnauthorized, "Invalid token")
			return
		}
		key, _, _ := strings.Cut(strings.TrimPrefix(raw, "sk-"), "-")
		if key == "" {
			abortUsageAPI(c, http.StatusUnauthorized, "Invalid token")
			return
		}
		token, err := model.GetTokenByKey(key, false)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				abortUsageAPI(c, http.StatusUnauthorized, "Invalid token")
				return
			}
			common.SysLog("UsageAPIAuth GetTokenByKey database error: " + err.Error())
			abortUsageAPI(c, http.StatusInternalServerError, "database error")
			return
		}
		expired := token.Status == common.TokenStatusExpired ||
			(token.ExpiredTime != -1 && token.ExpiredTime < common.GetTimestamp())
		usable := token.Status == common.TokenStatusEnabled || token.Status == common.TokenStatusExhausted
		if !usable || expired {
			abortUsageAPI(c, http.StatusUnauthorized, "Invalid token")
			return
		}
		if allowIps := token.GetIpLimits(); len(allowIps) > 0 {
			ip := net.ParseIP(c.ClientIP())
			if ip == nil || !common.IsIpInCIDRList(ip, allowIps) {
				abortUsageAPI(c, http.StatusForbidden, "您的 IP 不在令牌允许访问的列表中")
				return
			}
		}
		userCache, err := model.GetUserCache(token.UserId)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				abortUsageAPI(c, http.StatusUnauthorized, "Invalid token")
				return
			}
			common.SysLog(fmt.Sprintf("UsageAPIAuth GetUserCache error for user %d: %v", token.UserId, err))
			abortUsageAPI(c, http.StatusInternalServerError, "database error")
			return
		}
		if userCache.Status != common.UserStatusEnabled {
			abortUsageAPI(c, http.StatusForbidden, "用户已被封禁")
			return
		}
		c.Set("id", token.UserId)
		c.Set("token_id", token.Id)
		if token.IsModelLimitsEnabled() {
			c.Set(UsageAPIModelLimitsKey, token.GetModelLimits())
		}
		c.Next()
	}
}

// usageAPIRateLimited runs a per-user limiter and gives its bare 429 the
// API's JSON envelope with a message naming which limit was hit.
func usageAPIRateLimited(limiter gin.HandlerFunc, message func() string) gin.HandlerFunc {
	return func(c *gin.Context) {
		limiter(c)
		if c.IsAborted() && !c.Writer.Written() && c.Writer.Status() == http.StatusTooManyRequests {
			abortUsageAPI(c, http.StatusTooManyRequests, message())
		}
	}
}

// UsageQueryRateLimit limits report and log-list calls per account.
// Configurable via USAGE_QUERY_RATE_LIMIT / USAGE_QUERY_RATE_LIMIT_DURATION.
func UsageQueryRateLimit() gin.HandlerFunc {
	return usageAPIRateLimited(
		userRateLimit(security_limits.UsageQuery, configuredRule(security_limits.UsageQuery)),
		func() string {
			r := security_limits.Current().Rate(security_limits.UsageQuery)
			return fmt.Sprintf("查询过于频繁（每 %d 秒最多 %d 次），请稍后再试", r.Duration, r.Count)
		})
}

// UsageExportRateLimit shares the dashboard export submit budget, so a user
// cannot double it by mixing the page and the API.
func UsageExportRateLimit() gin.HandlerFunc {
	return usageAPIRateLimited(ExportRateLimit(), func() string {
		r := security_limits.Current().Rate(security_limits.Export)
		return fmt.Sprintf("导出提交过于频繁（每 %d 秒最多 %d 次），请稍后再试", r.Duration, r.Count)
	})
}
