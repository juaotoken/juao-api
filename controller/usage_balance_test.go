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
	model.LOG_DB = db
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}, &model.WalletMember{}, &model.WalletCredit{}))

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

// 共享钱包成员看不到主账号钱包余额：只返回自己的剩余额度（设了上限时）与已用金额。
func TestUsageBalanceForSharedWalletMemberHidesWalletBalance(t *testing.T) {
	router := setupUsageBalance(t)
	db := model.DB

	var owner model.User
	require.NoError(t, db.Where("username = ?", "balance-owner").First(&owner).Error)
	member := &model.User{Username: "balance-member", Password: "placeholder", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "balance-member"}
	require.NoError(t, db.Create(member).Error)
	require.NoError(t, db.Create(&model.Token{UserId: member.Id, Key: "memberkey", Name: "m", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	type memberBalance struct {
		Quota        int64   `json:"quota"`
		AmountCNY    *string `json:"amount_cny"`
		Unlimited    bool    `json:"unlimited"`
		SharedWallet bool    `json:"shared_wallet"`
		UsedQuota    int64   `json:"used_quota"`
		UsedCNY      string  `json:"used_cny"`
	}
	balanceOf := func() (memberBalance, string) {
		response := balanceRequest(router, "sk-memberkey")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var body struct {
			Data memberBalance `json:"data"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
		return body.Data, response.Body.String()
	}

	// 每日剩余 300：返回个人剩余额度与已用
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodType: model.WalletPeriodDay, PeriodLimit: 500}))
	require.NoError(t, model.ChargeWalletQuota(member.Id, 0, 200))
	got, _ := balanceOf()
	require.True(t, got.SharedWallet)
	require.False(t, got.Unlimited)
	require.Equal(t, int64(300), got.Quota)
	require.NotNil(t, got.AmountCNY)
	require.Equal(t, usageAmountCNY(300), *got.AmountCNY)
	require.Equal(t, int64(200), got.UsedQuota)
	require.Equal(t, usageAmountCNY(200), got.UsedCNY)

	// 累计剩余更小时取累计剩余
	require.NoError(t, model.UpdateWalletMemberLimits(member.Id, 0, model.WalletMemberLimits{TotalLimit: 250, PeriodType: model.WalletPeriodDay, PeriodLimit: 500}))
	got, _ = balanceOf()
	require.Equal(t, int64(50), got.Quota)

	// 个人上限大于共享余额时也只返回个人剩余额度，不再取共享余额
	require.NoError(t, model.UpdateWalletMemberLimits(member.Id, 0, model.WalletMemberLimits{TotalLimit: 999999999, PeriodType: model.WalletPeriodNone, PeriodLimit: -1}))
	got, raw := balanceOf()
	require.Equal(t, int64(999999999-200), got.Quota)
	require.NotContains(t, raw, "1234367", "the shared wallet balance must not leak")

	// 不限额：不返回金额
	require.NoError(t, model.UpdateWalletMemberLimits(member.Id, 0, model.WalletMemberLimits{TotalLimit: -1, PeriodType: model.WalletPeriodNone, PeriodLimit: -1}))
	got, raw = balanceOf()
	require.True(t, got.Unlimited)
	require.Equal(t, int64(-1), got.Quota)
	require.Nil(t, got.AmountCNY)
	require.NotContains(t, raw, "1234367")

	// 主账号自己的令牌仍返回整个钱包
	ownerResponse := balanceRequest(router, "sk-balancekey")
	require.Contains(t, ownerResponse.Body.String(), `"quota":1234367`)
	require.NotContains(t, ownerResponse.Body.String(), "shared_wallet")
}
