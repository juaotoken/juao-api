package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/go-redis/redis/v8"
)

// Limiter key layout, kept identical to middleware/rate-limit.go.
const securityLimitRedisNamespace = "rateLimit:v2"

// ErrSecurityLimitsReadOnly is returned for changes while the configured Redis is unreachable.
var ErrSecurityLimitsReadOnly = errors.New("redis is unavailable; security limits are read-only")

// IPLimitMarks are the limits counted per client IP.
var IPLimitMarks = []string{security_limits.Critical, security_limits.GlobalAPI, security_limits.GlobalWeb}

// UserLimitMarks are the limits counted per user. UC:* share the critical rule.
var UserLimitMarks = []string{
	"UC:account-security", "UC:security-verification", "UC:access-token", "UC:aff-transfer",
	security_limits.Search, security_limits.Export, security_limits.UsageQuery,
}

// RuleMark maps a limiter mark to the configurable limit that sets its rule.
func RuleMark(mark string) string {
	if strings.HasPrefix(mark, "UC:") {
		return security_limits.Critical
	}
	return mark
}

// LimitState is one subject's usage of one limit.
type LimitState struct {
	Mark    string   `json:"mark"`
	Subject string   `json:"subject"` // IP address or user ID
	Count   int64    `json:"count"`
	Max     int      `json:"max"`
	ResetIn int64    `json:"reset_in"` // seconds until the window frees a slot
	Blocked bool     `json:"blocked"`
	Users   []string `json:"users,omitempty"`
}

// SecurityLimitsRedisState reports whether Redis is configured and reachable.
// Changes are refused only when it is configured but unreachable.
func SecurityLimitsRedisState(ctx context.Context) (configured bool, reachable bool) {
	if !common.RedisEnabled || common.RDB == nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return true, common.RDB.Ping(ctx).Err() == nil
}

func ensureSecurityLimitsWritable(ctx context.Context) error {
	if configured, reachable := SecurityLimitsRedisState(ctx); configured && !reachable {
		return ErrSecurityLimitsReadOnly
	}
	return nil
}

func ipLimiterKeys(mark, ip string) (redisKey, memoryKey string) {
	return fmt.Sprintf("%s:ip:%s:%s", securityLimitRedisNamespace, mark, ip), mark + ip
}

func userLimiterKeys(mark string, userID int) (redisKey, memoryKey string) {
	return fmt.Sprintf("%s:user:%s:%d", securityLimitRedisNamespace, mark, userID), fmt.Sprintf("%s:user:%d", mark, userID)
}

// memoryLimiter is the process-local limiter the middleware uses without
// Redis. It is injected by the middleware package to avoid an import cycle.
var memoryLimiter *common.InMemoryRateLimiter

// SetSecurityLimitsMemoryLimiter wires the middleware's in-memory limiter.
func SetSecurityLimitsMemoryLimiter(limiter *common.InMemoryRateLimiter) {
	memoryLimiter = limiter
}

func readLimitState(ctx context.Context, mark, subject, redisKey, memoryKey string) (LimitState, error) {
	rule := security_limits.Current().Rate(RuleMark(mark))
	state := LimitState{Mark: mark, Subject: subject, Max: rule.Count}
	if common.RedisEnabled {
		count, err := common.RDB.Get(ctx, redisKey).Int64()
		if errors.Is(err, redis.Nil) {
			return state, nil
		}
		if err != nil {
			return state, err
		}
		ttl, err := common.RDB.TTL(ctx, redisKey).Result()
		if err != nil {
			return state, err
		}
		state.Count = count
		state.ResetIn = max(int64(ttl/time.Second), 0)
	} else if memoryLimiter != nil {
		peek, ok := memoryLimiter.Peek(memoryKey, rule.Duration)
		if !ok {
			return state, nil
		}
		state.Count = int64(peek.Count)
		state.ResetIn = max(peek.Oldest+rule.Duration-time.Now().Unix(), 0)
	}
	state.Blocked = rule.Enabled && state.Count >= int64(rule.Count)
	return state, nil
}

func clearLimiterKey(ctx context.Context, redisKey, memoryKey string) error {
	if common.RedisEnabled {
		return common.RDB.Del(ctx, redisKey).Err()
	}
	if memoryLimiter != nil {
		memoryLimiter.Clear(memoryKey)
	}
	return nil
}

// LookupIPLimits returns the IP's state under every per-IP limit.
func LookupIPLimits(ctx context.Context, ip string) ([]LimitState, error) {
	states := make([]LimitState, 0, len(IPLimitMarks))
	for _, mark := range IPLimitMarks {
		redisKey, memoryKey := ipLimiterKeys(mark, ip)
		state, err := readLimitState(ctx, mark, ip, redisKey, memoryKey)
		if err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	return states, nil
}

// LookupUserLimits returns the user's state under every per-user limit.
func LookupUserLimits(ctx context.Context, userID int) ([]LimitState, error) {
	states := make([]LimitState, 0, len(UserLimitMarks))
	for _, mark := range UserLimitMarks {
		redisKey, memoryKey := userLimiterKeys(mark, userID)
		state, err := readLimitState(ctx, mark, strconv.Itoa(userID), redisKey, memoryKey)
		if err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	return states, nil
}

// UnblockIP clears the IP's counters under marks (all per-IP limits when empty)
// and returns their states before clearing.
func UnblockIP(ctx context.Context, ip string, marks []string) ([]LimitState, error) {
	if err := ensureSecurityLimitsWritable(ctx); err != nil {
		return nil, err
	}
	marks, err := selectMarks(marks, IPLimitMarks)
	if err != nil {
		return nil, err
	}
	var cleared []LimitState
	for _, mark := range marks {
		redisKey, memoryKey := ipLimiterKeys(mark, ip)
		state, err := readLimitState(ctx, mark, ip, redisKey, memoryKey)
		if err != nil {
			return nil, err
		}
		if err := clearLimiterKey(ctx, redisKey, memoryKey); err != nil {
			return nil, err
		}
		cleared = append(cleared, state)
	}
	return cleared, nil
}

// UnblockUser clears the user's counters under marks (all per-user limits when empty).
func UnblockUser(ctx context.Context, userID int, marks []string) ([]LimitState, error) {
	if err := ensureSecurityLimitsWritable(ctx); err != nil {
		return nil, err
	}
	marks, err := selectMarks(marks, UserLimitMarks)
	if err != nil {
		return nil, err
	}
	var cleared []LimitState
	for _, mark := range marks {
		redisKey, memoryKey := userLimiterKeys(mark, userID)
		state, err := readLimitState(ctx, mark, strconv.Itoa(userID), redisKey, memoryKey)
		if err != nil {
			return nil, err
		}
		if err := clearLimiterKey(ctx, redisKey, memoryKey); err != nil {
			return nil, err
		}
		cleared = append(cleared, state)
	}
	return cleared, nil
}

func selectMarks(requested, allowed []string) ([]string, error) {
	if len(requested) == 0 {
		return allowed, nil
	}
	for _, mark := range requested {
		if !slices.Contains(allowed, mark) {
			return nil, fmt.Errorf("unknown limit %q", mark)
		}
	}
	return requested, nil
}

// blockedListScanLimit bounds the keys inspected when listing blocked IPs.
const blockedListScanLimit = 5000

// ListBlockedIPs returns the IPs that have used up a per-IP limit in the
// current window, most restricted first, with usernames that signed in from
// them in the last 24 hours. At most 200 are returned.
func ListBlockedIPs(ctx context.Context, mark string) ([]LimitState, error) {
	if !slices.Contains(IPLimitMarks, mark) {
		return nil, fmt.Errorf("unknown limit %q", mark)
	}
	rule := security_limits.Current().Rate(mark)
	var blocked []LimitState
	if common.RedisEnabled {
		prefix := fmt.Sprintf("%s:ip:%s:", securityLimitRedisNamespace, mark)
		var cursor uint64
		scanned := 0
		for {
			keys, next, err := common.RDB.Scan(ctx, cursor, prefix+"*", 500).Result()
			if err != nil {
				return nil, err
			}
			pipe := common.RDB.Pipeline()
			counts := make([]*redis.StringCmd, len(keys))
			ttls := make([]*redis.DurationCmd, len(keys))
			for i, key := range keys {
				counts[i], ttls[i] = pipe.Get(ctx, key), pipe.TTL(ctx, key)
			}
			if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
				return nil, err
			}
			for i, key := range keys {
				count, err := counts[i].Int64()
				if err != nil || !rule.Enabled || count < int64(rule.Count) {
					continue
				}
				blocked = append(blocked, LimitState{
					Mark: mark, Subject: strings.TrimPrefix(key, prefix), Count: count, Max: rule.Count, Blocked: true,
					ResetIn: max(int64(ttls[i].Val()/time.Second), 0),
				})
			}
			scanned += len(keys)
			cursor = next
			if cursor == 0 || scanned >= blockedListScanLimit {
				break
			}
		}
	} else if memoryLimiter != nil {
		for _, peek := range memoryLimiter.Snapshot(mark, rule.Duration) {
			if !rule.Enabled || peek.Count < rule.Count {
				continue
			}
			ip := strings.TrimPrefix(peek.Key, mark)
			blocked = append(blocked, LimitState{
				Mark: mark, Subject: ip, Count: int64(peek.Count), Max: rule.Count, Blocked: true,
				ResetIn: max(peek.Oldest+rule.Duration-time.Now().Unix(), 0),
			})
		}
	}
	slices.SortFunc(blocked, func(a, b LimitState) int {
		if a.Count != b.Count {
			return int(b.Count - a.Count)
		}
		return strings.Compare(a.Subject, b.Subject)
	})
	if len(blocked) > 200 {
		blocked = blocked[:200]
	}
	ips := make([]string, 0, len(blocked))
	for _, state := range blocked {
		ips = append(ips, state.Subject)
	}
	users, err := model.RecentLoginUsernamesByIP(ips, time.Now().Unix()-86400)
	if err != nil {
		return nil, err
	}
	for i := range blocked {
		blocked[i].Users = users[blocked[i].Subject]
	}
	return blocked, nil
}

// --- Change broadcast -------------------------------------------------------

const securityLimitsTopic = "limits:changed"

var (
	securityLimitsSubscriberOnce sync.Once
	securityLimitsOriginOnce     sync.Once
	securityLimitsOrigin         string
)

func securityLimitsOriginID() string {
	securityLimitsOriginOnce.Do(func() {
		name := common.NodeName
		if name == "" {
			name = "node"
		}
		securityLimitsOrigin = fmt.Sprintf("%s-%d-%d", name, os.Getpid(), time.Now().UnixNano())
	})
	return securityLimitsOrigin
}

func securityLimitsChannel() string {
	// Pub/Sub crosses logical databases; scope the topic to ours.
	return fmt.Sprintf("%s:db:%d", securityLimitsTopic, common.RDB.Options().DB)
}

// PublishSecurityLimitsChanged tells the other nodes to reload the limits now
// instead of waiting for the periodic option sync.
func PublishSecurityLimitsChanged(ctx context.Context) error {
	if !common.RedisEnabled || common.RDB == nil {
		return nil
	}
	return common.RDB.Publish(ctx, securityLimitsChannel(), securityLimitsOriginID()).Err()
}

// StartSecurityLimitsSubscriber reloads the limits whenever another node
// publishes a change. Without Redis the periodic option sync is the only path.
func StartSecurityLimitsSubscriber(ctx context.Context) {
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	securityLimitsSubscriberOnce.Do(func() {
		pubsub := common.RDB.Subscribe(ctx, securityLimitsChannel())
		origin := securityLimitsOriginID()
		go func() {
			defer pubsub.Close()
			for message := range pubsub.Channel() {
				if message.Payload == origin {
					continue
				}
				if err := model.ReloadSecurityLimits(); err != nil {
					common.SysError("failed to reload security limits: " + err.Error())
				}
			}
		}()
	})
}
