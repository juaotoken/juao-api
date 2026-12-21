package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWalletTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.WalletMember{}, &model.WalletCredit{}, &model.QuotaData{}))
	return db
}

func createWalletTestUser(t *testing.T, db *gorm.DB, username string, quota int) model.User {
	t.Helper()
	user := model.User{
		Username: username, Password: "unused-password-hash", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, Quota: quota,
		AffCode: "aff-" + username,
	}
	require.NoError(t, db.Create(&user).Error)
	return user
}

func performWalletRequest(t *testing.T, handler gin.HandlerFunc, method, target string, body string, actorId, actorRole int, params gin.Params) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", actorId)
	c.Set("role", actorRole)
	c.Set("username", "operator")
	c.Params = params
	handler(c)
	require.Equal(t, http.StatusOK, recorder.Code)
	var resp map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &resp))
	return resp
}

func walletUserQuota(t *testing.T, db *gorm.DB, id int) int {
	t.Helper()
	var quota int
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", id).Select("quota").Scan(&quota).Error)
	return quota
}

func idParam(id int) gin.Params {
	return gin.Params{{Key: "id", Value: fmt.Sprint(id)}}
}

func TestSharedWalletAdminBindAndOwnerManagement(t *testing.T) {
	db := setupWalletTestDB(t)
	owner := createWalletTestUser(t, db, "w-owner", 1000)
	member := createWalletTestUser(t, db, "w-member", 200)
	stranger := createWalletTestUser(t, db, "w-stranger", 0)
	const admin = 9999

	resp := performWalletRequest(t, AdminBindUserWallet, http.MethodPost, "/api/user/x/wallet",
		fmt.Sprintf(`{"owner_username":"%s","total_limit":-1,"period_type":"day","period_limit":100}`, owner.Username),
		admin, common.RoleRootUser, idParam(member.Id))
	require.Equal(t, true, resp["success"], resp["message"])
	assert.Equal(t, 1200, walletUserQuota(t, db, owner.Id))
	assert.Equal(t, 0, walletUserQuota(t, db, member.Id))

	// 成员的个人信息不显示共享钱包余额，只给自己的剩余额度（每日上限 100）
	memberRow, err := model.GetSelfUserById(member.Id)
	require.NoError(t, err)
	self := buildSelfUserData(memberRow)
	assert.Equal(t, 100, self["quota"])
	shared, ok := self["shared_wallet"].(*model.WalletMemberView)
	require.True(t, ok)
	assert.Equal(t, owner.Username, shared.OwnerUsername)
	assert.EqualValues(t, 100, shared.PeriodLimit)
	ownerRow, err := model.GetSelfUserById(owner.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 1, buildSelfUserData(ownerRow)["wallet_member_count"])

	// 后台不能直接调整成员余额
	resp = performWalletRequest(t, ManageUser, http.MethodPost, "/api/user/manage",
		fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"add","value":10}`, member.Id), admin, common.RoleRootUser, nil)
	assert.Equal(t, false, resp["success"])
	assert.Equal(t, 0, walletUserQuota(t, db, member.Id))

	// 主账号查看并调整成员额度
	resp = performWalletRequest(t, GetWalletMembers, http.MethodGet, "/api/user/wallet-members", "", owner.Id, common.RoleCommonUser, nil)
	require.Equal(t, true, resp["success"])
	items := resp["data"].([]any)
	require.Len(t, items, 1)
	assert.Equal(t, member.Username, items[0].(map[string]any)["username"])

	memberParam := gin.Params{{Key: "member_id", Value: fmt.Sprint(member.Id)}}
	resp = performWalletRequest(t, UpdateWalletMemberLimitsSelf, http.MethodPut, "/api/user/wallet-members/x",
		`{"total_limit":5000,"period_type":"month","period_limit":300}`, owner.Id, common.RoleCommonUser, memberParam)
	require.Equal(t, true, resp["success"], resp["message"])

	// 别人的成员改不了，也看不到
	resp = performWalletRequest(t, UpdateWalletMemberLimitsSelf, http.MethodPut, "/api/user/wallet-members/x",
		`{"total_limit":1,"period_type":"","period_limit":-1}`, stranger.Id, common.RoleCommonUser, memberParam)
	assert.Equal(t, false, resp["success"])
	resp = performWalletRequest(t, GetWalletMembers, http.MethodGet, "/api/user/wallet-members", "", stranger.Id, common.RoleCommonUser, nil)
	assert.Empty(t, resp["data"])

	var row model.WalletMember
	require.NoError(t, db.First(&row, "user_id = ?", member.Id).Error)
	assert.EqualValues(t, 5000, row.TotalLimit)
	assert.Equal(t, model.WalletPeriodMonth, row.PeriodType)

	// 解绑
	resp = performWalletRequest(t, AdminUnbindUserWallet, http.MethodDelete, "/api/user/x/wallet", "", admin, common.RoleRootUser, idParam(member.Id))
	require.Equal(t, true, resp["success"], resp["message"])
	assert.Equal(t, member.Id, model.WalletUserId(member.Id))
}

func TestSharedWalletAdminBindRejectsChains(t *testing.T) {
	db := setupWalletTestDB(t)
	owner := createWalletTestUser(t, db, "c-owner", 0)
	member := createWalletTestUser(t, db, "c-member", 0)
	other := createWalletTestUser(t, db, "c-other", 0)
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodLimit: -1}))

	resp := performWalletRequest(t, AdminBindUserWallet, http.MethodPost, "/api/user/x/wallet",
		fmt.Sprintf(`{"owner_id":%d,"total_limit":-1,"period_type":"","period_limit":-1}`, member.Id), 9999, common.RoleRootUser, idParam(other.Id))
	assert.Equal(t, false, resp["success"])
	resp = performWalletRequest(t, AdminBindUserWallet, http.MethodPost, "/api/user/x/wallet",
		fmt.Sprintf(`{"owner_id":%d,"total_limit":-1,"period_type":"","period_limit":-1}`, other.Id), 9999, common.RoleRootUser, idParam(owner.Id))
	assert.Equal(t, false, resp["success"])
}

// 成员上限的原子 SQL（CASE 表达式、周期滚动）需要在三种数据库上验证：
// TEST_MANAGE_USER_DIALECT=mysql|postgres 加对应 DSN 运行本用例。
func TestSharedWalletLimitAccountingOnDatabase(t *testing.T) {
	db := setupWalletTestDB(t)
	owner := createWalletTestUser(t, db, "l-owner", 1000)
	member := createWalletTestUser(t, db, "l-member", 0)
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: 150, PeriodType: model.WalletPeriodDay, PeriodLimit: 100}))

	reserved, err := model.ReserveWalletQuota(member.Id, 60)
	require.NoError(t, err)
	require.True(t, reserved)
	reserved, err = model.ReserveWalletQuota(member.Id, 50)
	assert.False(t, reserved)
	var limitErr *model.WalletLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, model.WalletLimitDay, limitErr.Kind)

	// 模拟跨日：把本期起点挪到昨天，下一次预扣应清零本期用量
	yesterday := time.Now().Add(-48 * time.Hour).Unix()
	require.NoError(t, db.Model(&model.WalletMember{}).Where("user_id = ?", member.Id).Update("period_start", yesterday).Error)
	reserved, err = model.ReserveWalletQuota(member.Id, 80)
	require.NoError(t, err)
	require.True(t, reserved)

	var row model.WalletMember
	require.NoError(t, db.First(&row, "user_id = ?", member.Id).Error)
	assert.EqualValues(t, 80, row.PeriodUsed)
	assert.EqualValues(t, 140, row.TotalUsed)
	assert.Greater(t, row.PeriodStart, yesterday)

	// 累计上限 150：再预扣 20 被累计上限挡住
	reserved, err = model.ReserveWalletQuota(member.Id, 20)
	assert.False(t, reserved)
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, model.WalletLimitTotal, limitErr.Kind)

	// 结算补扣无条件，退款不低于 0
	require.NoError(t, model.ChargeWalletQuota(member.Id, 0, 30))
	require.NoError(t, model.ChargeWalletQuota(member.Id, 0, -500))
	require.NoError(t, db.First(&row, "user_id = ?", member.Id).Error)
	assert.EqualValues(t, 0, row.PeriodUsed)
	assert.EqualValues(t, 0, row.TotalUsed)
	assert.Equal(t, 1000-140-30+500, walletUserQuota(t, db, owner.Id))
}

func TestSharedWalletUsageSummaryEndpoint(t *testing.T) {
	db := setupWalletTestDB(t)
	owner := createWalletTestUser(t, db, "s-owner", 0)
	member := createWalletTestUser(t, db, "s-member", 0)
	stranger := createWalletTestUser(t, db, "s-stranger", 0)
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodLimit: -1}))

	hour := time.Now().Truncate(time.Hour).Unix()
	require.NoError(t, db.Create(&[]model.QuotaData{
		// 绑定之后的整小时（绑定当小时改按日志统计）
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: hour + 3600, Count: 3, Quota: 300, TokenUsed: 30, TokenID: 7, ChannelID: 9},
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: hour - 30*86400, Count: 1, Quota: 100},
	}).Error)

	target := fmt.Sprintf("/api/user/wallet-members/usage?start=%d&end=%d&granularity=day", hour-86400, hour+7200)
	resp := performWalletRequest(t, GetWalletMemberUsage, http.MethodGet, target, "", owner.Id, common.RoleCommonUser, nil)
	require.Equal(t, true, resp["success"], resp["message"])
	items := resp["data"].([]any)
	require.Len(t, items, 1, "only data after binding and within range")
	item := items[0].(map[string]any)
	assert.EqualValues(t, 300, item["quota"])
	assert.EqualValues(t, 3, item["requests"])
	assert.NotContains(t, item, "token_id")
	assert.NotContains(t, item, "channel_id")

	resp = performWalletRequest(t, GetWalletMemberUsage, http.MethodGet, target+fmt.Sprintf("&member_id=%d", member.Id), "", stranger.Id, common.RoleCommonUser, nil)
	assert.Empty(t, resp["data"])

	resp = performWalletRequest(t, GetWalletMemberUsage, http.MethodGet,
		fmt.Sprintf("/api/user/wallet-members/usage?start=%d&end=%d", hour-400*86400, hour), "", owner.Id, common.RoleCommonUser, nil)
	assert.Equal(t, false, resp["success"], "range longer than 366 days is rejected")
}

func TestSharedWalletMembersCannotPay(t *testing.T) {
	db := setupWalletTestDB(t)
	owner := createWalletTestUser(t, db, "p-owner", 0)
	member := createWalletTestUser(t, db, "p-member", 0)
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodLimit: -1}))

	gin.SetMode(gin.TestMode)
	run := func(userId int) (int, map[string]any) {
		recorder := httptest.NewRecorder()
		_, engine := gin.CreateTestContext(recorder)
		engine.POST("/pay", func(c *gin.Context) { c.Set("id", userId) }, middleware.RejectSharedWalletMember(),
			func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"success": true, "reached": true}) })
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/pay", nil))
		var resp map[string]any
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &resp))
		return recorder.Code, resp
	}

	code, resp := run(member.Id)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, false, resp["success"])
	assert.Nil(t, resp["reached"], "payment handler must not run for a member")
	assert.Contains(t, resp["message"], owner.Username)

	_, resp = run(owner.Id)
	assert.Equal(t, true, resp["reached"], "the primary account pays normally")
}

func TestSharedWalletCompanyNameAndSearch(t *testing.T) {
	db := setupWalletTestDB(t)
	owner := createWalletTestUser(t, db, "co-owner", 0)
	member := createWalletTestUser(t, db, "co-member", 0)
	createWalletTestUser(t, db, "co-other", 0)
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodLimit: -1}))

	resp := performWalletRequest(t, AdminSetUserCompany, http.MethodPut, "/api/user/x/company", `{"company_name":"钜敖_100%"}`, 9999, common.RoleRootUser, idParam(owner.Id))
	require.Equal(t, true, resp["success"], resp["message"])
	resp = performWalletRequest(t, AdminSetUserCompany, http.MethodPut, "/api/user/x/company", `{"company_name":"x"}`, 9999, common.RoleRootUser, idParam(member.Id))
	assert.Equal(t, false, resp["success"], "members inherit the owner's company")

	resp = performWalletRequest(t, AdminGetUserWallet, http.MethodGet, "/api/user/x/wallet", "", 9999, common.RoleRootUser, idParam(owner.Id))
	assert.Equal(t, "钜敖_100%", resp["data"].(map[string]any)["company_name"])

	// 公司名称模糊搜索：主账号与成员都能找到；% 和 _ 按字面匹配
	users, total, err := model.SearchUsers("", "", "", "_100%", nil, nil, 0, 20, model.NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	assert.ElementsMatch(t, []int{owner.Id, member.Id}, []int{users[0].Id, users[1].Id})
	_, total, err = model.SearchUsers("", "", "", "100x", nil, nil, 0, 20, model.NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Zero(t, total)

	memberRow, err := model.GetSelfUserById(member.Id)
	require.NoError(t, err)
	shared := buildSelfUserData(memberRow)["shared_wallet"].(*model.WalletMemberView)
	assert.Equal(t, "钜敖_100%", shared.OwnerCompany)
}

// 评审修复项里依赖数据库方言的部分：周期快照 SQL、LOWER LIKE、Midjourney 新列、
// 绑定当小时按日志汇总、删除保护。用 TEST_MANAGE_USER_DIALECT=mysql|postgres 在真实库上跑。
func TestSharedWalletReviewFixesOnDatabase(t *testing.T) {
	db := setupWalletTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Midjourney{}, &model.Channel{}))
	owner := createWalletTestUser(t, db, "rf-owner", 10_000)
	member := createWalletTestUser(t, db, "rf-member", 0)
	require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodType: model.WalletPeriodDay, PeriodLimit: 1_000}))

	t.Run("period snapshot", func(t *testing.T) {
		charge := model.NewWalletCharge(member.Id)
		reserved, err := charge.Reserve(60)
		require.NoError(t, err)
		require.True(t, reserved)
		// 模拟已进入下一个周期：行上的周期起点晚于快照所属周期
		later := time.Now().Add(72 * time.Hour).Unix()
		require.NoError(t, db.Model(&model.WalletMember{}).Where("user_id = ?", member.Id).
			Updates(map[string]any{"period_start": later, "period_used": 5}).Error)
		require.NoError(t, charge.Charge(-50))
		require.NoError(t, charge.Charge(20))
		var row model.WalletMember
		require.NoError(t, db.First(&row, "user_id = ?", member.Id).Error)
		assert.EqualValues(t, 5, row.PeriodUsed, "late settlement of the old period leaves the new period alone")
		assert.EqualValues(t, 30, row.TotalUsed)

		// 行上周期过期时，按当前时间的补扣会把周期滚到今天
		yesterday := time.Now().Add(-48 * time.Hour).Unix()
		require.NoError(t, db.Model(&model.WalletMember{}).Where("user_id = ?", member.Id).Update("period_start", yesterday).Error)
		require.NoError(t, model.ChargeWalletQuota(member.Id, 0, 15))
		require.NoError(t, db.First(&row, "user_id = ?", member.Id).Error)
		assert.EqualValues(t, 15, row.PeriodUsed)
		assert.Greater(t, row.PeriodStart, yesterday)
		assert.Equal(t, 10_000-60+50-20-15, walletUserQuota(t, db, owner.Id))
	})

	t.Run("midjourney payer snapshot", func(t *testing.T) {
		require.NoError(t, db.Create(&model.Channel{Id: 9101, Name: "mj", Key: "k", Status: common.ChannelStatusEnabled}).Error)
		charge, err := model.CheckWalletSpend(member.Id, 300)
		require.NoError(t, err)
		task := &model.Midjourney{UserId: member.Id, Action: "IMAGINE", MjId: "rf-mj", ChannelId: 9101, Progress: "0%",
			Quota: 300, BillingChannelId: 9101, WalletUserId: charge.PayerId, WalletChargedAt: charge.ChargedAt}
		require.NoError(t, task.Insert())
		require.NoError(t, charge.Charge(300))
		var stored model.Midjourney
		require.NoError(t, db.First(&stored, task.Id).Error)
		assert.Equal(t, owner.Id, stored.WalletUserId)
		assert.Equal(t, charge.ChargedAt, stored.WalletChargedAt)

		before := walletUserQuota(t, db, owner.Id)
		require.NoError(t, model.UnbindWalletMember(member.Id))
		assert.True(t, service.RefundMidjourneyQuota(context.Background(), &stored, "failed"))
		assert.Equal(t, before+300, walletUserQuota(t, db, owner.Id))
		assert.Zero(t, walletUserQuota(t, db, member.Id))
		require.NoError(t, model.BindWalletMember(member.Id, owner.Id, model.WalletMemberLimits{TotalLimit: -1, PeriodType: model.WalletPeriodNone, PeriodLimit: -1}))
	})

	t.Run("binding hour uses logs", func(t *testing.T) {
		var row model.WalletMember
		require.NoError(t, db.First(&row, "user_id = ?", member.Id).Error)
		if row.CreatedAt%3600 == 0 {
			t.Skip("bound exactly on the hour; nothing to split")
		}
		hour := row.CreatedAt - row.CreatedAt%3600
		require.NoError(t, db.Create(&model.QuotaData{UserID: member.Id, Username: member.Username, ModelName: "rf-model", CreatedAt: hour, Count: 9, Quota: 900, TokenUsed: 90}).Error)
		require.NoError(t, model.LOG_DB.Create(&[]model.Log{
			{UserId: member.Id, Username: member.Username, Type: model.LogTypeConsume, ModelName: "rf-model", Quota: 70, PromptTokens: 7, CreatedAt: row.CreatedAt - 1},
			{UserId: member.Id, Username: member.Username, Type: model.LogTypeConsume, ModelName: "rf-model", Quota: 40, PromptTokens: 3, CompletionTokens: 1, CreatedAt: row.CreatedAt},
		}).Error)
		items, err := model.GetWalletMemberUsageSummary(owner.Id, member.Id, hour-86400, hour+3600, model.WalletPeriodDay)
		require.NoError(t, err)
		require.Len(t, items, 1)
		assert.EqualValues(t, 40, items[0].Quota)
		assert.EqualValues(t, 1, items[0].Requests)
		assert.EqualValues(t, 4, items[0].Tokens)
		assert.Equal(t, member.Username, items[0].Username)
	})

	t.Run("case-insensitive search", func(t *testing.T) {
		// 与生产启动一致：按当前方言设置 group 等保留字列的引用方式
		require.NoError(t, model.InitLogDB())
		require.NoError(t, model.SetWalletCompanyName(owner.Id, "ACME_Corp"))
		require.NoError(t, db.Model(&model.User{}).Where("id = ?", owner.Id).Update("remark", "East Region").Error)
		_, total, err := model.SearchUsers("", "", "", "acme_corp", nil, nil, 0, 20, model.NewUserSortOptions("id", "asc"))
		require.NoError(t, err)
		assert.EqualValues(t, 2, total)
		_, total, err = model.SearchUsers("", "", "EAST region", "", nil, nil, 0, 20, model.NewUserSortOptions("id", "asc"))
		require.NoError(t, err)
		assert.EqualValues(t, 1, total)
		_, total, err = model.SearchUsers("", "DEFAULT", "", "", nil, nil, 0, 20, model.NewUserSortOptions("id", "asc"))
		require.NoError(t, err)
		assert.EqualValues(t, 2, total)
	})

	t.Run("delete guard", func(t *testing.T) {
		assert.ErrorIs(t, model.DeleteUserById(owner.Id), model.ErrWalletUserLinked)
		assert.ErrorIs(t, model.HardDeleteUserById(member.Id), model.ErrWalletUserLinked)
	})
}
