// Package security_limits holds the runtime values of the built-in access
// limits (rate limits and login-session caps) shown on the admin
// "Security & Limits" page.
//
// Priority: admin overrides stored in the options table (keys prefixed with
// OptionPrefix) > environment variables > code defaults. The environment and
// code defaults are already resolved into the common package at startup, so
// they form the baseline here. Removing an override row restores the baseline.
package security_limits

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

const OptionPrefix = "security_limits."

const (
	MinCount    = 1
	MaxCount    = 100000
	MinDuration = 1
	MaxDuration = 86400
)

// Rate limit marks match the marks used in the limiter keys.
const (
	Critical     = "CT"
	GlobalAPI    = "GA"
	GlobalWeb    = "GW"
	Search       = "SR"
	Export       = "EX"
	UsageQuery   = "UQ"
	GroupSession = "session"
	GroupHealth  = "health_check"
)

// RateLimits lists the configurable rate limits in display order.
var RateLimits = []string{Critical, GlobalAPI, GlobalWeb, Search, Export, UsageQuery}

// Groups lists every configurable group in display order.
var Groups = []string{Critical, GlobalAPI, GlobalWeb, Search, Export, UsageQuery, GroupSession, GroupHealth}

// HealthCheckPath is the endpoint load balancers probe; it can be exempted from GA.
const HealthCheckPath = "/api/status"

type RateRule struct {
	Enabled  bool  `json:"enabled"`
	Count    int   `json:"count"`
	Duration int64 `json:"duration"`
}

type Snapshot struct {
	Rates                 map[string]RateRule
	SessionActive         int
	SessionIssuance       int
	SessionIssuanceWindow int64
	HealthCheckExempt     bool
	// Overrides holds the validated override rows that produced this snapshot.
	Overrides map[string]string
}

// Rate returns the rule for a mark; unknown marks are disabled.
func (s *Snapshot) Rate(mark string) RateRule {
	return s.Rates[mark]
}

var current atomic.Pointer[Snapshot]

// Current returns the active snapshot. Before the first Apply it is the baseline.
func Current() *Snapshot {
	if s := current.Load(); s != nil {
		return s
	}
	return Baseline()
}

// Apply rebuilds the active snapshot from the override rows (keys with OptionPrefix).
// Invalid rows are skipped and reported in the returned errors.
func Apply(rows map[string]string) []error {
	s, errs := Build(rows)
	current.Store(s)
	return errs
}

// Baseline returns the values resolved from environment variables and code defaults.
func Baseline() *Snapshot {
	return &Snapshot{
		Rates: map[string]RateRule{
			Critical:   {Enabled: common.CriticalRateLimitEnable, Count: common.CriticalRateLimitNum, Duration: common.CriticalRateLimitDuration},
			GlobalAPI:  {Enabled: common.GlobalApiRateLimitEnable, Count: common.GlobalApiRateLimitNum, Duration: common.GlobalApiRateLimitDuration},
			GlobalWeb:  {Enabled: common.GlobalWebRateLimitEnable, Count: common.GlobalWebRateLimitNum, Duration: common.GlobalWebRateLimitDuration},
			Search:     {Enabled: common.SearchRateLimitEnable, Count: common.SearchRateLimitNum, Duration: common.SearchRateLimitDuration},
			Export:     {Enabled: true, Count: common.ExportRateLimitNum, Duration: common.ExportRateLimitDuration},
			UsageQuery: {Enabled: true, Count: common.UsageQueryRateLimitNum, Duration: common.UsageQueryRateLimitDuration},
		},
		SessionActive:         common.UserSessionActiveLimit,
		SessionIssuance:       common.UserSessionIssuanceLimit,
		SessionIssuanceWindow: common.UserSessionIssuanceWindowSeconds,
		HealthCheckExempt:     true,
		Overrides:             map[string]string{},
	}
}

// Build merges override rows into the baseline without changing the active snapshot.
func Build(rows map[string]string) (*Snapshot, []error) {
	s := Baseline()
	var errs []error
	for key, value := range rows {
		if IsMetaKey(key) {
			continue
		}
		value = strings.TrimSpace(value)
		if err := Validate(key, value); err != nil {
			errs = append(errs, err)
			continue
		}
		s.Overrides[key] = value
		group, field, _ := strings.Cut(strings.TrimPrefix(key, OptionPrefix), ".")
		number, _ := strconv.ParseInt(value, 10, 64)
		switch group {
		case GroupSession:
			switch field {
			case "active":
				s.SessionActive = int(number)
			case "issuance":
				s.SessionIssuance = int(number)
			case "issuance_window":
				s.SessionIssuanceWindow = number
			}
		case GroupHealth:
			s.HealthCheckExempt = value == "true"
		default:
			mark := strings.ToUpper(group)
			rule := s.Rates[mark]
			switch field {
			case "enabled":
				rule.Enabled = value == "true"
			case "count":
				rule.Count = int(number)
			case "duration":
				rule.Duration = number
			}
			s.Rates[mark] = rule
		}
	}
	return s, errs
}

// Key builds an option key, e.g. Key("CT", "count") = "security_limits.ct.count".
func Key(group, field string) string {
	return OptionPrefix + strings.ToLower(group) + "." + field
}

// MetaKey stores who last changed a group and when.
func MetaKey(group string) string {
	return OptionPrefix + "meta." + strings.ToLower(group)
}

func IsMetaKey(key string) bool {
	return strings.HasPrefix(key, OptionPrefix+"meta.")
}

// Fields returns the option keys a group owns, excluding its meta key.
func Fields(group string) []string {
	switch group {
	case GroupSession:
		return []string{Key(group, "active"), Key(group, "issuance"), Key(group, "issuance_window")}
	case GroupHealth:
		return []string{Key(group, "exempt")}
	default:
		return []string{Key(group, "enabled"), Key(group, "count"), Key(group, "duration")}
	}
}

// MaxIssuanceWindow is bounded by how long revoked sessions are retained,
// because the issuance count is computed from retained session rows.
func MaxIssuanceWindow() int64 {
	return int64(common.UserSessionRevokedRetentionDays) * 86400
}

// Validate checks an override row. Only known keys with in-range values are accepted.
func Validate(key, value string) error {
	rest, ok := strings.CutPrefix(key, OptionPrefix)
	if !ok {
		return fmt.Errorf("unknown security limit key %q", key)
	}
	group, field, _ := strings.Cut(rest, ".")
	switch group {
	case GroupSession:
		switch field {
		case "active", "issuance":
			return validateInt(key, value, MinCount, MaxCount)
		case "issuance_window":
			return validateInt(key, value, MinDuration, MaxIssuanceWindow())
		}
	case GroupHealth:
		if field == "exempt" {
			return validateBool(key, value)
		}
	default:
		mark := strings.ToUpper(group)
		if group != strings.ToLower(mark) || !slices.Contains(RateLimits, mark) {
			break
		}
		switch field {
		case "enabled":
			if mark == Export || mark == UsageQuery {
				return fmt.Errorf("%s cannot be disabled", key)
			}
			return validateBool(key, value)
		case "count":
			return validateInt(key, value, MinCount, MaxCount)
		case "duration":
			return validateInt(key, value, MinDuration, MaxDuration)
		}
	}
	return fmt.Errorf("unknown security limit key %q", key)
}

func validateInt(key, value string, lo, hi int64) error {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < lo || n > hi {
		return fmt.Errorf("%s must be an integer between %d and %d", key, lo, hi)
	}
	return nil
}

func validateBool(key, value string) error {
	if value != "true" && value != "false" {
		return fmt.Errorf("%s must be true or false", key)
	}
	return nil
}

// EnvSource reports whether the baseline of a group came from an environment variable.
func EnvSource(group string) bool {
	names := map[string][]string{
		Critical:     {"CRITICAL_RATE_LIMIT_ENABLE", "CRITICAL_RATE_LIMIT", "CRITICAL_RATE_LIMIT_DURATION"},
		GlobalAPI:    {"GLOBAL_API_RATE_LIMIT_ENABLE", "GLOBAL_API_RATE_LIMIT", "GLOBAL_API_RATE_LIMIT_DURATION"},
		GlobalWeb:    {"GLOBAL_WEB_RATE_LIMIT_ENABLE", "GLOBAL_WEB_RATE_LIMIT", "GLOBAL_WEB_RATE_LIMIT_DURATION"},
		Search:       {"SEARCH_RATE_LIMIT_ENABLE", "SEARCH_RATE_LIMIT", "SEARCH_RATE_LIMIT_DURATION"},
		Export:       {"EXPORT_RATE_LIMIT", "EXPORT_RATE_LIMIT_DURATION"},
		UsageQuery:   {"USAGE_QUERY_RATE_LIMIT", "USAGE_QUERY_RATE_LIMIT_DURATION"},
		GroupSession: {"USER_SESSION_ACTIVE_LIMIT", "USER_SESSION_ISSUANCE_LIMIT", "USER_SESSION_ISSUANCE_WINDOW_SECONDS"},
	}
	for _, name := range names[group] {
		if _, ok := os.LookupEnv(name); ok {
			return true
		}
	}
	return false
}
