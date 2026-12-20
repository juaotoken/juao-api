package controller

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type securityLimitsFixture struct {
	router *gin.Engine
	admin  *model.User
	member *model.User
}

func setupSecurityLimits(t *testing.T) *securityLimitsFixture {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMaster := common.RedisEnabled, common.IsMasterNode
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/limits.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.Option{}, &model.AuditLog{}, &model.CasbinRule{}, &model.AuthzRole{}))
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled, common.IsMasterNode = false, true
	require.NoError(t, authz.Init(db))
	// Tests do not load the environment, so turn the IP limits on explicitly.
	require.NoError(t, model.SaveSecurityLimitOverrides(map[string]string{"security_limits.ct.enabled": "true", "security_limits.ga.enabled": "true", "security_limits.gw.enabled": "true"}, nil))
	t.Cleanup(func() {
		security_limits.Apply(nil)
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.RedisEnabled, common.IsMasterNode = previousRedis, previousMaster
	})

	admin := &model.User{Username: "ops-admin", Password: "x", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "sl-admin"}
	member := &model.User{Username: "customer", Password: "x", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "sl-member"}
	require.NoError(t, db.Create(admin).Error)
	require.NoError(t, db.Create(member).Error)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	// Stand-in for AdminAuth: the caller is chosen per request.
	auth := func(c *gin.Context) {
		user := admin
		if c.GetHeader("X-Test-User") == "member" {
			user = member
		}
		c.Set("id", user.Id)
		c.Set("role", user.Role)
		c.Set("username", user.Username)
	}
	group := router.Group("/api/security_limits", auth)
	group.GET("", middleware.RequirePermission(authz.SecurityLimitsRead), GetSecurityLimits)
	group.GET("/lookup", middleware.RequirePermission(authz.SecurityLimitsRead), LookupSecurityLimitSubject)
	group.GET("/blocked", middleware.RequirePermission(authz.SecurityLimitsRead), GetBlockedSecurityLimitSubjects)
	group.GET("/audits", middleware.RequirePermission(authz.SecurityLimitsRead), GetSecurityLimitAudits)
	group.GET("/users/:id/sessions", middleware.RequirePermission(authz.SecurityLimitsRead), GetSecurityLimitUserSessions)
	group.PUT("", middleware.RequirePermission(authz.SecurityLimitsConfigure), UpdateSecurityLimits)
	group.POST("/reset", middleware.RequirePermission(authz.SecurityLimitsConfigure), ResetSecurityLimits)
	group.POST("/unblock", middleware.RequirePermission(authz.SecurityLimitsUnblock), UnblockSecurityLimitSubject)
	group.POST("/users/:id/sessions/revoke", middleware.RequirePermission(authz.SecurityLimitsUnblock), RevokeSecurityLimitUserSessions)
	router.POST("/api/user/login", middleware.CriticalRateLimit(), func(c *gin.Context) { c.Status(http.StatusOK) })
	return &securityLimitsFixture{router: router, admin: admin, member: member}
}

func (f *securityLimitsFixture) call(t *testing.T, method, path, body string, member bool) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.RemoteAddr = "10.9.8.7:1000"
	if member {
		request.Header.Set("X-Test-User", "member")
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, request)
	var payload map[string]any
	if recorder.Body.Len() > 0 {
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload), recorder.Body.String())
	}
	return recorder.Code, payload
}

func (f *securityLimitsFixture) login(remoteAddr string) int {
	request := httptest.NewRequest(http.MethodPost, "/api/user/login", bytes.NewBufferString(`{"username":"customer","password":"pw"}`))
	request.RemoteAddr = remoteAddr
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, request)
	return recorder.Code
}

func TestSecurityLimitsAdminCanConfigureAndRestore(t *testing.T) {
	f := setupSecurityLimits(t)

	status, payload := f.call(t, http.MethodPut, "/api/security_limits", `{"group":"CT","count":2,"duration":60}`, false)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, true, payload["success"], payload["message"])

	assert.Equal(t, http.StatusOK, f.login("203.0.113.9:1"))
	assert.Equal(t, http.StatusOK, f.login("203.0.113.9:1"))
	assert.Equal(t, http.StatusTooManyRequests, f.login("203.0.113.9:1"), "the new limit applies to the running middleware")

	_, overview := f.call(t, http.MethodGet, "/api/security_limits", "", false)
	ct := overview["data"].(map[string]any)["limits"].([]any)[0].(map[string]any)
	assert.Equal(t, "CT", ct["id"])
	assert.Equal(t, "override", ct["source"])
	assert.Equal(t, "ops-admin", ct["modified_by"])
	assert.EqualValues(t, 1, ct["blocked"])

	// Weakening the login guard needs explicit confirmation.
	_, payload = f.call(t, http.MethodPut, "/api/security_limits", `{"group":"CT","enabled":false}`, false)
	assert.Equal(t, "risk_confirmation_required", payload["code"])
	_, payload = f.call(t, http.MethodPut, "/api/security_limits", `{"group":"CT","count":100001}`, false)
	assert.Equal(t, false, payload["success"])

	_, payload = f.call(t, http.MethodPost, "/api/security_limits/reset", `{"group":"CT"}`, false)
	require.Equal(t, true, payload["success"])
	assert.Equal(t, security_limits.Baseline().Rate("CT").Count, security_limits.Current().Rate("CT").Count)
	rows, err := model.SecurityLimitRows()
	require.NoError(t, err)
	assert.NotContains(t, rows, "security_limits.ct.count")
	assert.NotContains(t, rows, "security_limits.meta.ct")

	_, audits := f.call(t, http.MethodGet, "/api/security_limits/audits", "", false)
	actions := []string{}
	for _, row := range audits["data"].([]any) {
		actions = append(actions, row.(map[string]any)["action"].(string))
	}
	assert.Equal(t, []string{"security_limits.reset", "security_limits.update"}, actions)
}

func TestSecurityLimitsUnblockIP(t *testing.T) {
	f := setupSecurityLimits(t)
	security_limits.Apply(map[string]string{"security_limits.ct.enabled": "true", "security_limits.ct.count": "1", "security_limits.ct.duration": "600"})

	assert.Equal(t, http.StatusOK, f.login("198.51.100.4:1"))
	assert.Equal(t, http.StatusTooManyRequests, f.login("198.51.100.4:1"))

	_, lookup := f.call(t, http.MethodGet, "/api/security_limits/lookup?q=198.51.100.4", "", false)
	states := lookup["data"].(map[string]any)["states"].([]any)
	assert.Equal(t, true, states[0].(map[string]any)["blocked"])

	_, blocked := f.call(t, http.MethodGet, "/api/security_limits/blocked?limit=CT", "", false)
	subjects := []string{}
	for _, row := range blocked["data"].([]any) {
		subjects = append(subjects, row.(map[string]any)["subject"].(string))
	}
	assert.Contains(t, subjects, "198.51.100.4")

	_, payload := f.call(t, http.MethodPost, "/api/security_limits/unblock", `{"ip":"198.51.100.4","marks":["CT"]}`, false)
	require.Equal(t, true, payload["success"], payload["message"])
	assert.Equal(t, http.StatusOK, f.login("198.51.100.4:1"), "an unblocked IP can log in at once")

	_, payload = f.call(t, http.MethodPost, "/api/security_limits/unblock", `{"ip":"198.51.100.4","marks":["XX"]}`, false)
	assert.Equal(t, false, payload["success"])
}

func TestSecurityLimitsKeepLatestSessions(t *testing.T) {
	f := setupSecurityLimits(t)
	now := time.Now().Unix()
	for i := range 6 {
		require.NoError(t, model.DB.Create(&model.UserSession{
			SID: "sid-" + string(rune('a'+i)), UserID: f.member.Id, UserAuthVersion: 1, Status: model.UserSessionStatusActive,
			RefreshHash: "h", LoginMethod: "password", LastActiveAt: now - int64(i*60), ExpiresAt: now + 3600,
		}).Error)
	}

	_, lookup := f.call(t, http.MethodGet, "/api/security_limits/lookup?q=customer", "", false)
	sessions := lookup["data"].(map[string]any)["sessions"].(map[string]any)
	assert.EqualValues(t, 6, sessions["active"])

	path := "/api/security_limits/users/" + common.Interface2String(f.member.Id) + "/sessions"
	_, payload := f.call(t, http.MethodPost, path+"/revoke", `{"keep_latest":2}`, false)
	require.Equal(t, true, payload["success"], payload["message"])
	assert.EqualValues(t, 4, payload["data"].(map[string]any)["revoked"])

	_, listed := f.call(t, http.MethodGet, path, "", false)
	kept := listed["data"].([]any)
	require.Len(t, kept, 2)
	assert.Equal(t, "sid-a", kept[0].(map[string]any)["sid"], "the most recently used sessions are kept")
	assert.Equal(t, "sid-b", kept[1].(map[string]any)["sid"])
}

func TestSecurityLimitsPermissions(t *testing.T) {
	f := setupSecurityLimits(t)
	status, _ := f.call(t, http.MethodGet, "/api/security_limits", "", false)
	assert.Equal(t, http.StatusOK, status, "admins can read by default")

	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/security_limits", ""},
		{http.MethodPut, "/api/security_limits", `{"group":"GA","count":5}`},
		{http.MethodPost, "/api/security_limits/unblock", `{"ip":"1.2.3.4"}`},
	} {
		status, _ := f.call(t, request.method, request.path, request.body, true)
		assert.Equal(t, http.StatusForbidden, status, request.method+" "+request.path)
	}
	assert.Equal(t, common.GlobalApiRateLimitNum, security_limits.Baseline().Rate("GA").Count)
}

// Another node's change reaches this node through Redis without waiting for
// the periodic option sync.
func TestSecurityLimitsChangeBroadcastReloadsOtherNodes(t *testing.T) {
	setupSecurityLimits(t)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previousRDB := common.RDB
	common.RedisEnabled, common.RDB = true, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB = false, previousRDB
		_ = client.Close()
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	service.StartSecurityLimitsSubscriber(ctx)

	// Simulate the other node: it writes the row, then announces the change.
	require.NoError(t, model.DB.Save(&model.Option{Key: "security_limits.gw.count", Value: "7"}).Error)
	assert.NotEqual(t, 7, security_limits.Current().Rate("GW").Count)
	require.Eventually(t, func() bool {
		_ = client.Publish(ctx, "limits:changed:db:0", "other-node").Err()
		return security_limits.Current().Rate("GW").Count == 7
	}, 3*time.Second, 50*time.Millisecond)
}
