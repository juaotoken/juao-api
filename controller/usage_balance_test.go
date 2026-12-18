package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func setupUsageBalance(t *testing.T) http.Handler {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMemory, previousSQLite := common.RedisEnabled, common.MemoryCacheEnabled, common.SQLitePath
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	common.SQLitePath = filepath.Join(t.TempDir(), "balance.db")
	require.NoError(t, model.InitDB())
	db := model.DB
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.RedisEnabled, common.MemoryCacheEnabled, common.SQLitePath = previousRedis, previousMemory, previousSQLite
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}))

	owner := &model.User{Username: "balance-owner", Password: "placeholder", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", Quota: 1234567, UsedQuota: 500000, AffCode: "balance-owner"}
	require.NoError(t, db.Create(owner).Error)
	// 令牌本身是无限额度（创意中心 App 建的就是这种），余额必须取账户的而不是令牌的。
	require.NoError(t, db.Create(&model.Token{UserId: owner.Id, Key: "balancekey", Name: "app", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	require.NoError(t, db.Create(&model.Token{UserId: owner.Id, Key: "disabledkey", Name: "off", Status: common.TokenStatusDisabled, ExpiredTime: -1}).Error)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/v1/usage/balance", middleware.UsageAPIAuth(), GetUsageBalance)
	return router
}

func balanceRequest(router http.Handler, key string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/v1/usage/balance", nil)
	request.Header.Set("Authorization", "Bearer "+key)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestUsageBalanceReturnsAccountQuota(t *testing.T) {
	router := setupUsageBalance(t)

	response := balanceRequest(router, "sk-balancekey")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Object    string `json:"object"`
			Quota     int64  `json:"quota"`
			AmountCNY string `json:"amount_cny"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.Equal(t, "balance", body.Data.Object)
	require.Equal(t, int64(1234567), body.Data.Quota)
	require.Equal(t, usageAmountCNY(1234567), body.Data.AmountCNY)
}

func TestUsageBalanceRejectsUnusableToken(t *testing.T) {
	router := setupUsageBalance(t)

	require.Equal(t, http.StatusUnauthorized, balanceRequest(router, "sk-disabledkey").Code)
	require.Equal(t, http.StatusUnauthorized, balanceRequest(router, "sk-unknown").Code)
}
