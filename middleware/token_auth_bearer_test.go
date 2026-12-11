package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 2026-12-11 实测 DeepSeek 官方（api.deepseek.com）：裸 Key、小写 bearer、
// Bearer 后双空格一律 401（"auth header format should be Bearer sk-..."）；
// 只有严格 `Bearer <token>`（首字母大写、单个空格）才放行。
// 江苏移动入库 V6.0 SEC-014/SEC-201 要求同一口径，因此 /v1 中继鉴权必须一致。

func setupRelayAuthTest(t *testing.T, tokenKey string) {
	t.Helper()
	// 不用 :memory:：连接池会开多个连接，各连接看到的是不同的库，
	// 建表连接与查询连接不一致时报 "no such table"，会被误判成数据库故障 500。
	previousDB := model.DB
	previousLogDB := model.LOG_DB
	previousType := common.MainDatabaseType()
	previousLogType := common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	previousMemoryCache := common.MemoryCacheEnabled
	previousSQLitePath := common.SQLitePath
	previousMasterNode := common.IsMasterNode

	common.SQLitePath = t.TempDir() + "/relay-auth.db"
	common.IsMasterNode = false
	common.RedisEnabled = false
	common.MemoryCacheEnabled = false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	database := model.DB
	t.Cleanup(func() {
		if sqlDB, err := database.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.DB = previousDB
		model.LOG_DB = previousLogDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.RedisEnabled = previousRedis
		common.MemoryCacheEnabled = previousMemoryCache
		common.SQLitePath = previousSQLitePath
		common.IsMasterNode = previousMasterNode
	})
	require.NoError(t, database.AutoMigrate(&model.Token{}, &model.User{}, &model.Channel{}))
	user := &model.User{
		Id:       1,
		Username: "relay-auth-user",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Role:     common.RoleCommonUser,
		Quota:    1_000_000,
	}
	require.NoError(t, database.Create(user).Error)
	token := &model.Token{
		UserId:         1,
		Key:            tokenKey,
		Name:           "relay-auth-token",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		Group:          "",
	}
	require.NoError(t, database.Create(token).Error)
}

// 调用 TokenAuth，返回最终状态码与是否放行。
func runTokenAuthWithHeader(t *testing.T, headerValue string, setHeader bool) (int, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	if setHeader {
		c.Request.Header.Set("Authorization", headerValue)
	}
	c.Set("id", 0)
	TokenAuth()(c)
	return recorder.Code, !c.IsAborted()
}

func TestStrictBearerToken(t *testing.T) {
	cases := []struct {
		header  string
		want    string
		wantErr bool
	}{
		{"Bearer sk-abc", "sk-abc", false},
		{"  Bearer sk-abc  ", "sk-abc", false}, // 头首尾空白容忍
		{"Bearer  sk-abc", "", true},           // 双空格
		{"bearer sk-abc", "", true},            // 小写
		{"BEARER sk-abc", "", true},            // 全大写
		{"sk-abc", "", true},                   // 裸 Key
		{"Bearer ", "", true},                  // 无 token
		{"Bearer", "", true},                   // 无空格
		{"Token sk-abc", "", true},             // 错误 scheme
		{"", "", false},                        // 空头不报错，由调用方决定
	}
	for _, tc := range cases {
		got, err := strictBearerToken(tc.header)
		if tc.wantErr {
			assert.ErrorIs(t, err, bearerTokenHeaderError, "header=%q", tc.header)
			continue
		}
		assert.NoError(t, err, "header=%q", tc.header)
		assert.Equal(t, tc.want, got, "header=%q", tc.header)
	}
}

func TestTokenAuthRejectsBareKeyLikeDeepSeek(t *testing.T) {
	setupRelayAuthTest(t, "abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl")
	cases := []struct {
		name       string
		header     string
		setHeader  bool
		wantStatus int
	}{
		{"严格 Bearer 放行", "Bearer sk-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl", true, http.StatusOK},
		{"裸 Key 拒绝", "sk-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl", true, http.StatusUnauthorized},
		{"小写 bearer 拒绝", "bearer sk-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl", true, http.StatusUnauthorized},
		{"大写 BEARER 拒绝", "BEARER sk-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl", true, http.StatusUnauthorized},
		{"Bearer 后双空格拒绝", "Bearer  sk-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl", true, http.StatusUnauthorized},
		{"Bearer 无 token 拒绝", "Bearer ", true, http.StatusUnauthorized},
		{"错误 scheme 拒绝", "Token sk-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijkl", true, http.StatusUnauthorized},
		{"无 Authorization 拒绝", "", false, http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, passed := runTokenAuthWithHeader(t, tc.header, tc.setHeader)
			if tc.wantStatus == http.StatusOK {
				assert.True(t, passed, "期望鉴权通过")
				return
			}
			assert.Equal(t, tc.wantStatus, status)
			assert.False(t, passed, "期望鉴权被拒绝")
		})
	}
}
