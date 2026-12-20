package controller

import (
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/gin-gonic/gin"
)

// Admin API of System Settings → Security & Limits → Access limits.

const securityLimitsSessionReason = "admin_security_limits"

type securityLimitMeta struct {
	By string `json:"by"`
	At int64  `json:"at"`
}

type securityLimitGroupView struct {
	ID         string                    `json:"id"`
	Kind       string                    `json:"kind"` // rate, session, health_check
	Subject    string                    `json:"subject,omitempty"`
	Rule       *security_limits.RateRule `json:"rule,omitempty"`
	Baseline   *security_limits.RateRule `json:"baseline,omitempty"`
	Values     map[string]any            `json:"values,omitempty"`
	Defaults   map[string]any            `json:"defaults,omitempty"`
	Source     string                    `json:"source"` // override, env, default
	ModifiedBy string                    `json:"modified_by,omitempty"`
	ModifiedAt int64                     `json:"modified_at,omitempty"`
	Blocked    *int                      `json:"blocked,omitempty"`
}

type securityLimitFixedView struct {
	ID       string `json:"id"`
	Subject  string `json:"subject"`
	Count    int    `json:"count"`
	Duration int64  `json:"duration"`
}

func securityLimitSubject(group string) string {
	switch group {
	case security_limits.Critical, security_limits.GlobalAPI, security_limits.GlobalWeb:
		return "ip"
	case security_limits.GroupSession, security_limits.GroupHealth:
		return ""
	default:
		return "user"
	}
}

func securityLimitSource(group string, current *security_limits.Snapshot) string {
	for _, key := range security_limits.Fields(group) {
		if _, ok := current.Overrides[key]; ok {
			return "override"
		}
	}
	if security_limits.EnvSource(group) {
		return "env"
	}
	return "default"
}

// GetSecurityLimits returns every limit with its effective value and source.
func GetSecurityLimits(c *gin.Context) {
	ctx := c.Request.Context()
	rows, err := model.SecurityLimitRows()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	current := security_limits.Current()
	baseline := security_limits.Baseline()
	configured, reachable := service.SecurityLimitsRedisState(ctx)

	groups := make([]securityLimitGroupView, 0, len(security_limits.Groups))
	for _, group := range security_limits.Groups {
		view := securityLimitGroupView{ID: group, Subject: securityLimitSubject(group), Source: securityLimitSource(group, current)}
		var meta securityLimitMeta
		if raw, ok := rows[security_limits.MetaKey(group)]; ok && view.Source == "override" && common.UnmarshalJsonStr(raw, &meta) == nil {
			view.ModifiedBy, view.ModifiedAt = meta.By, meta.At
		}
		switch group {
		case security_limits.GroupSession:
			view.Kind = "session"
			view.Values = map[string]any{"active": current.SessionActive, "issuance": current.SessionIssuance, "issuance_window": current.SessionIssuanceWindow}
			view.Defaults = map[string]any{"active": baseline.SessionActive, "issuance": baseline.SessionIssuance, "issuance_window": baseline.SessionIssuanceWindow, "max_issuance_window": security_limits.MaxIssuanceWindow()}
		case security_limits.GroupHealth:
			view.Kind = "health_check"
			view.Values = map[string]any{"exempt": current.HealthCheckExempt, "path": security_limits.HealthCheckPath}
			view.Defaults = map[string]any{"exempt": baseline.HealthCheckExempt}
		default:
			view.Kind = "rate"
			rule, base := current.Rate(group), baseline.Rate(group)
			view.Rule, view.Baseline = &rule, &base
			if view.Subject == "ip" && (!configured || reachable) {
				if blocked, err := service.ListBlockedIPs(ctx, group); err == nil {
					count := len(blocked)
					view.Blocked = &count
				}
			}
		}
		groups = append(groups, view)
	}

	common.ApiSuccess(c, gin.H{
		"redis_configured": configured,
		"redis_reachable":  reachable,
		"read_only":        configured && !reachable,
		"limits":           groups,
		"fixed_limits": []securityLimitFixedView{
			{ID: middleware.EmailVerificationRateLimitMark, Subject: "ip", Count: middleware.EmailVerificationMaxRequests, Duration: middleware.EmailVerificationDuration},
			{ID: "UP", Subject: "ip", Count: common.UploadRateLimitNum, Duration: common.UploadRateLimitDuration},
			{ID: "DW", Subject: "ip", Count: common.DownloadRateLimitNum, Duration: common.DownloadRateLimitDuration},
		},
		"limits_range": gin.H{"min_count": security_limits.MinCount, "max_count": security_limits.MaxCount, "min_duration": security_limits.MinDuration, "max_duration": security_limits.MaxDuration},
	})
}

type securityLimitUpdateRequest struct {
	Group          string `json:"group"`
	Enabled        *bool  `json:"enabled"`
	Count          *int   `json:"count"`
	Duration       *int64 `json:"duration"`
	Active         *int   `json:"active"`
	Issuance       *int   `json:"issuance"`
	IssuanceWindow *int64 `json:"issuance_window"`
	Exempt         *bool  `json:"exempt"`
	ConfirmRisk    bool   `json:"confirm_risk"`
}

// UpdateSecurityLimits changes one limit group. Values equal to the
// environment/default baseline are stored as "no override".
func UpdateSecurityLimits(c *gin.Context) {
	var request securityLimitUpdateRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || !isSecurityLimitGroup(request.Group) {
		common.ApiErrorMsg(c, "invalid request")
		return
	}
	if err := ensureSecurityLimitsWritable(c); err != nil {
		return
	}
	group := request.Group
	baseline := security_limits.Baseline()
	before := securityLimitGroupValues(group, security_limits.Current())

	proposed := map[string]string{}
	baseValues := map[string]string{}
	put := func(field, value, base string) {
		key := security_limits.Key(group, field)
		proposed[key], baseValues[key] = value, base
	}
	switch group {
	case security_limits.GroupSession:
		if request.Active != nil {
			put("active", strconv.Itoa(*request.Active), strconv.Itoa(baseline.SessionActive))
		}
		if request.Issuance != nil {
			put("issuance", strconv.Itoa(*request.Issuance), strconv.Itoa(baseline.SessionIssuance))
		}
		if request.IssuanceWindow != nil {
			put("issuance_window", strconv.FormatInt(*request.IssuanceWindow, 10), strconv.FormatInt(baseline.SessionIssuanceWindow, 10))
		}
	case security_limits.GroupHealth:
		if request.Exempt != nil {
			put("exempt", strconv.FormatBool(*request.Exempt), strconv.FormatBool(baseline.HealthCheckExempt))
		}
	default:
		base := baseline.Rate(group)
		if request.Enabled != nil {
			put("enabled", strconv.FormatBool(*request.Enabled), strconv.FormatBool(base.Enabled))
		}
		if request.Count != nil {
			put("count", strconv.Itoa(*request.Count), strconv.Itoa(base.Count))
		}
		if request.Duration != nil {
			put("duration", strconv.FormatInt(*request.Duration, 10), strconv.FormatInt(base.Duration, 10))
		}
	}
	if len(proposed) == 0 {
		common.ApiErrorMsg(c, "nothing to update")
		return
	}
	for key, value := range proposed {
		if err := security_limits.Validate(key, value); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
	}

	// The critical limit is the only brute-force guard on login.
	if group == security_limits.Critical && !request.ConfirmRisk {
		base := baseline.Rate(group)
		weakened := (request.Enabled != nil && !*request.Enabled) || (request.Count != nil && *request.Count > base.Count*10)
		if weakened {
			c.JSON(http.StatusOK, gin.H{"success": false, "code": "risk_confirmation_required", "message": "weakening the critical rate limit requires confirmation"})
			return
		}
	}

	set := map[string]string{}
	var del []string
	for key, value := range proposed {
		if value == baseValues[key] {
			del = append(del, key)
		} else {
			set[key] = value
		}
	}
	// Keep the meta row only while some field of the group stays overridden.
	stillOverridden := len(set) > 0
	for _, key := range security_limits.Fields(group) {
		if _, changing := proposed[key]; changing {
			continue
		}
		if _, ok := security_limits.Current().Overrides[key]; ok {
			stillOverridden = true
		}
	}
	if stillOverridden {
		metaJSON, _ := common.Marshal(securityLimitMeta{By: c.GetString("username"), At: time.Now().Unix()})
		set[security_limits.MetaKey(group)] = string(metaJSON)
	} else {
		del = append(del, security_limits.MetaKey(group))
	}
	if err := model.SaveSecurityLimitOverrides(set, del); err != nil {
		common.ApiError(c, err)
		return
	}
	broadcastSecurityLimitsChange(c)
	after := securityLimitGroupValues(group, security_limits.Current())
	recordManageAudit(c, "security_limits.update", map[string]any{"group": group, "before": before, "after": after})
	common.ApiSuccess(c, after)
}

// ResetSecurityLimits deletes a group's overrides (or every group's when group is "all").
func ResetSecurityLimits(c *gin.Context) {
	var request struct {
		Group string `json:"group"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || (request.Group != "all" && !isSecurityLimitGroup(request.Group)) {
		common.ApiErrorMsg(c, "invalid request")
		return
	}
	if err := ensureSecurityLimitsWritable(c); err != nil {
		return
	}
	groups := []string{request.Group}
	if request.Group == "all" {
		groups = security_limits.Groups
	}
	before := map[string]any{}
	var del []string
	for _, group := range groups {
		before[group] = securityLimitGroupValues(group, security_limits.Current())
		del = append(del, security_limits.Fields(group)...)
		del = append(del, security_limits.MetaKey(group))
	}
	if err := model.SaveSecurityLimitOverrides(nil, del); err != nil {
		common.ApiError(c, err)
		return
	}
	broadcastSecurityLimitsChange(c)
	after := map[string]any{}
	for _, group := range groups {
		after[group] = securityLimitGroupValues(group, security_limits.Current())
	}
	recordManageAudit(c, "security_limits.reset", map[string]any{"group": request.Group, "before": before, "after": after})
	common.ApiSuccess(c, after)
}

// GetBlockedSecurityLimitSubjects lists the IPs that used up a per-IP limit.
func GetBlockedSecurityLimitSubjects(c *gin.Context) {
	blocked, err := service.ListBlockedIPs(c.Request.Context(), c.Query("limit"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if blocked == nil {
		blocked = []service.LimitState{}
	}
	common.ApiSuccess(c, blocked)
}

// LookupSecurityLimitSubject shows an IP's or a user's state under every limit.
func LookupSecurityLimitSubject(c *gin.Context) {
	ctx := c.Request.Context()
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		common.ApiErrorMsg(c, "query is required")
		return
	}
	if ip := net.ParseIP(query); ip != nil {
		states, err := service.LookupIPLimits(ctx, ip.String())
		if err != nil {
			common.ApiError(c, err)
			return
		}
		users, err := model.RecentLoginUsernamesByIP([]string{ip.String()}, time.Now().Unix()-86400)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		common.ApiSuccess(c, gin.H{"type": "ip", "ip": ip.String(), "states": states, "users": users[ip.String()]})
		return
	}

	var user model.User
	err := model.DB.Select("id", "username", "display_name", "status").Where("username = ?", query).First(&user).Error
	if err != nil {
		common.ApiErrorMsg(c, "no IP or user matches the query")
		return
	}
	states, err := service.LookupUserLimits(ctx, user.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	now := time.Now().Unix()
	limits := security_limits.Current()
	active, err := model.CountActiveUserSessions(user.Id, now)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	issued, err := model.CountUserSessionsCreatedSince(user.Id, now-limits.SessionIssuanceWindow)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"type":   "user",
		"user":   gin.H{"id": user.Id, "username": user.Username, "display_name": user.DisplayName, "status": user.Status},
		"states": states,
		"sessions": gin.H{
			"active": active, "active_limit": limits.SessionActive,
			"issued": issued, "issuance_limit": limits.SessionIssuance, "issuance_window": limits.SessionIssuanceWindow,
		},
	})
}

// UnblockSecurityLimitSubject clears an IP's or a user's counters.
func UnblockSecurityLimitSubject(c *gin.Context) {
	var request struct {
		IP     string   `json:"ip"`
		UserID int      `json:"user_id"`
		Marks  []string `json:"marks"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorMsg(c, "invalid request")
		return
	}
	ctx := c.Request.Context()
	var cleared []service.LimitState
	var err error
	params := map[string]any{"marks": request.Marks}
	switch {
	case request.IP != "" && net.ParseIP(request.IP) != nil:
		ip := net.ParseIP(request.IP).String()
		params["ip"] = ip
		cleared, err = service.UnblockIP(ctx, ip, request.Marks)
	case request.IP == "" && request.UserID > 0:
		username, lookupErr := model.GetUsernameById(request.UserID, true)
		if lookupErr != nil {
			common.ApiErrorMsg(c, "user not found")
			return
		}
		params["target_user_id"], params["username"] = request.UserID, username
		cleared, err = service.UnblockUser(ctx, request.UserID, request.Marks)
	default:
		common.ApiErrorMsg(c, "an IP address or user_id is required")
		return
	}
	if errors.Is(err, service.ErrSecurityLimitsReadOnly) {
		writeSecurityLimitsReadOnly(c)
		return
	}
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	counts := map[string]int64{}
	for _, state := range cleared {
		counts[state.Mark] = state.Count
	}
	params["counts_before"] = counts
	recordManageAudit(c, "security_limits.unblock", params)
	common.ApiSuccess(c, cleared)
}

// GetSecurityLimitUserSessions lists the sessions counting towards a user's cap.
func GetSecurityLimitUserSessions(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil || userID <= 0 {
		common.ApiErrorMsg(c, "invalid user id")
		return
	}
	sessions, err := model.ListLimitedUserSessions(userID, time.Now().Unix(), 500)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	views := make([]service.LoginSessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, service.LoginSessionView{
			SID: session.SID, LoginMethod: session.LoginMethod, IP: session.IP, UserAgent: session.UserAgent,
			CreatedAt: session.CreatedAt, LastActiveAt: session.LastActiveAt, ExpiresAt: session.ExpiresAt,
		})
	}
	common.ApiSuccess(c, views)
}

// RevokeSecurityLimitUserSessions revokes selected sessions, or all but the latest N.
func RevokeSecurityLimitUserSessions(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil || userID <= 0 {
		common.ApiErrorMsg(c, "invalid user id")
		return
	}
	var request struct {
		SIDs       []string `json:"sids"`
		KeepLatest *int     `json:"keep_latest"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || (len(request.SIDs) == 0) == (request.KeepLatest == nil) {
		common.ApiErrorMsg(c, "provide either sids or keep_latest")
		return
	}
	username, err := model.GetUsernameById(userID, true)
	if err != nil {
		common.ApiErrorMsg(c, "user not found")
		return
	}
	params := map[string]any{"target_user_id": userID, "username": username}
	var revoked int
	if request.KeepLatest != nil {
		if *request.KeepLatest < 0 {
			common.ApiErrorMsg(c, "keep_latest must not be negative")
			return
		}
		params["keep_latest"] = *request.KeepLatest
		revoked, err = model.RevokeUserSessionsExceptLatest(userID, *request.KeepLatest, securityLimitsSessionReason)
	} else {
		params["sessions"] = len(request.SIDs)
		revoked, err = model.RevokeUserSessionsBySID(userID, request.SIDs, securityLimitsSessionReason)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params["revoked"] = revoked
	recordManageAudit(c, "security_limits.revoke_sessions", params)
	common.ApiSuccess(c, gin.H{"revoked": revoked})
}

// GetSecurityLimitAudits returns the latest changes made on this page.
func GetSecurityLimitAudits(c *gin.Context) {
	logs, err := model.RecentAuditLogsByAction(securityLimitAuditActions, 50)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, logs)
}

var securityLimitAuditActions = []string{"security_limits.update", "security_limits.reset", "security_limits.unblock", "security_limits.revoke_sessions"}

func isSecurityLimitGroup(group string) bool {
	return slices.Contains(security_limits.Groups, group)
}

func securityLimitGroupValues(group string, s *security_limits.Snapshot) map[string]any {
	switch group {
	case security_limits.GroupSession:
		return map[string]any{"active": s.SessionActive, "issuance": s.SessionIssuance, "issuance_window": s.SessionIssuanceWindow}
	case security_limits.GroupHealth:
		return map[string]any{"exempt": s.HealthCheckExempt}
	default:
		rule := s.Rate(group)
		return map[string]any{"enabled": rule.Enabled, "count": rule.Count, "duration": rule.Duration}
	}
}

func ensureSecurityLimitsWritable(c *gin.Context) error {
	if configured, reachable := service.SecurityLimitsRedisState(c.Request.Context()); configured && !reachable {
		writeSecurityLimitsReadOnly(c)
		return service.ErrSecurityLimitsReadOnly
	}
	return nil
}

func writeSecurityLimitsReadOnly(c *gin.Context) {
	c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "code": "redis_unavailable", "message": service.ErrSecurityLimitsReadOnly.Error()})
}

func broadcastSecurityLimitsChange(c *gin.Context) {
	if err := service.PublishSecurityLimitsChanged(c.Request.Context()); err != nil {
		common.SysError("failed to publish security limits change: " + err.Error())
	}
}
