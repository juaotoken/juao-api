package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setWalletTestNow(t *testing.T, now time.Time) {
	t.Helper()
	old := walletNow
	walletNow = func() time.Time { return now }
	t.Cleanup(func() { walletNow = old })
}

func bindTestMember(t *testing.T, ownerQuota int, memberQuota int, limits WalletMemberLimits) (owner User, member User) {
	t.Helper()
	owner = createReserveTestUser(t, ownerQuota)
	member = createReserveTestUser(t, memberQuota)
	require.NoError(t, BindWalletMember(member.Id, owner.Id, limits))
	return owner, member
}

func getWalletMemberFromDB(t *testing.T, userId int) WalletMember {
	t.Helper()
	var m WalletMember
	require.NoError(t, DB.First(&m, "user_id = ?", userId).Error)
	return m
}

func unlimitedWalletLimits() WalletMemberLimits {
	return WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodNone, PeriodLimit: -1}
}

func TestBindWalletMemberMovesBalanceAndRedirectsWallet(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 1000, 300, unlimitedWalletLimits())

	assert.Equal(t, 1300, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))
	assert.Equal(t, owner.Id, WalletUserId(member.Id))
	assert.Equal(t, owner.Id, WalletUserId(owner.Id))

	quota, err := GetUserQuota(member.Id, true)
	require.NoError(t, err)
	assert.Equal(t, 1300, quota)

	require.NoError(t, IncreaseUserQuota(member.Id, 50, true))
	require.NoError(t, DecreaseUserQuota(member.Id, 20, true))
	assert.Equal(t, 1330, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))

	reserved, err := TryReserveUserQuota(member.Id, 30)
	require.NoError(t, err)
	assert.True(t, reserved)
	assert.Equal(t, 1300, getUserQuotaFromDB(t, owner.Id))
}

func TestBindWalletMemberRejectsInvalidRelations(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	other := createReserveTestUser(t, 0)

	assert.ErrorIs(t, BindWalletMember(other.Id, other.Id, unlimitedWalletLimits()), ErrWalletBindInvalid)
	assert.ErrorIs(t, BindWalletMember(other.Id, member.Id, unlimitedWalletLimits()), ErrWalletBindInvalid, "owner must not be a member")
	assert.ErrorIs(t, BindWalletMember(owner.Id, other.Id, unlimitedWalletLimits()), ErrWalletBindInvalid, "an account with members cannot become a member")
	assert.ErrorIs(t, BindWalletMember(member.Id, other.Id, unlimitedWalletLimits()), ErrWalletBindInvalid, "already a member")
	assert.ErrorIs(t, BindWalletMember(other.Id, owner.Id, WalletMemberLimits{TotalLimit: -1, PeriodType: "week", PeriodLimit: -1}), ErrWalletBindInvalid)
}

func TestUnbindWalletMemberRestoresOwnWallet(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 1000, 200, unlimitedWalletLimits())
	require.NoError(t, UnbindWalletMember(member.Id))

	assert.Equal(t, member.Id, WalletUserId(member.Id))
	assert.Equal(t, 1200, getUserQuotaFromDB(t, owner.Id), "balance is not returned on unbind")
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))
	var count int64
	require.NoError(t, DB.Model(&WalletMember{}).Where("user_id = ?", member.Id).Count(&count).Error)
	assert.Zero(t, count)
	assert.ErrorIs(t, UnbindWalletMember(member.Id), ErrWalletMemberNotFound)
}

func TestReserveWalletQuotaEnforcesTotalLimit(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation))

	owner, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: 100, PeriodType: WalletPeriodNone, PeriodLimit: -1})

	reserved, err := ReserveWalletQuota(member.Id, 80)
	require.NoError(t, err)
	assert.True(t, reserved)

	reserved, err = ReserveWalletQuota(member.Id, 30)
	assert.False(t, reserved)
	var limitErr *WalletLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, WalletLimitTotal, limitErr.Kind)

	assert.Equal(t, 920, getUserQuotaFromDB(t, owner.Id))
	assert.EqualValues(t, 80, getWalletMemberFromDB(t, member.Id).TotalUsed)
}

func TestReserveWalletQuotaEnforcesAndResetsDailyLimit(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	day1 := time.Date(2026, 12, 18, 23, 50, 0, 0, walletLocation)
	setWalletTestNow(t, day1)

	_, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 50})

	reserved, err := ReserveWalletQuota(member.Id, 50)
	require.NoError(t, err)
	require.True(t, reserved)

	reserved, err = ReserveWalletQuota(member.Id, 1)
	assert.False(t, reserved)
	var limitErr *WalletLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, WalletLimitDay, limitErr.Kind)

	setWalletTestNow(t, day1.Add(20*time.Minute))
	reserved, err = ReserveWalletQuota(member.Id, 40)
	require.NoError(t, err)
	assert.True(t, reserved)

	m := getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 40, m.PeriodUsed)
	assert.EqualValues(t, 90, m.TotalUsed)
	assert.Equal(t, time.Date(2026, 12, 19, 0, 0, 0, 0, walletLocation).Unix(), m.PeriodStart)
}

func TestReserveWalletQuotaMonthlyLimitResetsOnNewMonth(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 11, 30, 12, 0, 0, 0, walletLocation))

	_, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodMonth, PeriodLimit: 100})

	reserved, err := ReserveWalletQuota(member.Id, 100)
	require.NoError(t, err)
	require.True(t, reserved)

	setWalletTestNow(t, time.Date(2026, 12, 15, 12, 0, 0, 0, walletLocation))
	reserved, err = ReserveWalletQuota(member.Id, 100)
	require.NoError(t, err)
	assert.True(t, reserved)
	assert.EqualValues(t, 100, getWalletMemberFromDB(t, member.Id).PeriodUsed)
}

func TestReserveWalletQuotaRollsBackMemberUsageWhenOwnerInsufficient(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation))

	owner, member := bindTestMember(t, 10, 0, WalletMemberLimits{TotalLimit: 1000, PeriodType: WalletPeriodDay, PeriodLimit: 1000})

	reserved, err := ReserveWalletQuota(member.Id, 50)
	require.NoError(t, err)
	assert.False(t, reserved)

	m := getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 0, m.TotalUsed)
	assert.EqualValues(t, 0, m.PeriodUsed)
	assert.Equal(t, 10, getUserQuotaFromDB(t, owner.Id))
}

func TestChargeWalletQuotaTracksMemberUsage(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation)
	setWalletTestNow(t, now)

	owner, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: 100, PeriodType: WalletPeriodDay, PeriodLimit: 100})

	// Settlement charges are unconditional, like wallet debt.
	require.NoError(t, ChargeWalletQuota(member.Id, 0, 150))
	m := getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 150, m.TotalUsed)
	assert.EqualValues(t, 150, m.PeriodUsed)
	assert.Equal(t, 850, getUserQuotaFromDB(t, owner.Id))

	// Refunds never drive usage below zero.
	require.NoError(t, ChargeWalletQuota(member.Id, 0, -200))
	m = getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 0, m.TotalUsed)
	assert.EqualValues(t, 0, m.PeriodUsed)
	assert.Equal(t, 1050, getUserQuotaFromDB(t, owner.Id))

	// A refund that arrives after the period rolled over only reduces the total.
	require.NoError(t, ChargeWalletQuota(member.Id, 0, 60))
	setWalletTestNow(t, now.Add(24*time.Hour))
	require.NoError(t, ChargeWalletQuota(member.Id, 0, -60))
	m = getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 0, m.TotalUsed)
	assert.EqualValues(t, 60, m.PeriodUsed, "old-period usage is cleared by the next reserve, not by a late refund")
}

func TestChargeWalletQuotaUsesPayerSnapshot(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation))

	owner, member := bindTestMember(t, 1000, 0, unlimitedWalletLimits())
	require.NoError(t, UnbindWalletMember(member.Id))

	// A task submitted while bound refunds the owner who paid for it.
	require.NoError(t, ChargeWalletQuota(member.Id, owner.Id, -100))
	assert.Equal(t, 1100, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))
}

func TestNonMemberWalletUnaffected(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	user := createReserveTestUser(t, 100)
	assert.Equal(t, user.Id, WalletUserId(user.Id))
	reserved, err := ReserveWalletQuota(user.Id, 60)
	require.NoError(t, err)
	assert.True(t, reserved)
	require.NoError(t, ChargeWalletQuota(user.Id, 0, 10))
	assert.Equal(t, 30, getUserQuotaFromDB(t, user.Id))
}

func TestUpdateWalletMemberLimitsScopedToOwner(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation))

	owner, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 100})
	other := createReserveTestUser(t, 0)
	require.NoError(t, ChargeWalletQuota(member.Id, 0, 40))

	newLimits := WalletMemberLimits{TotalLimit: 500, PeriodType: WalletPeriodDay, PeriodLimit: 30}
	assert.ErrorIs(t, UpdateWalletMemberLimits(member.Id, other.Id, newLimits), ErrWalletMemberNotFound)
	require.NoError(t, UpdateWalletMemberLimits(member.Id, owner.Id, newLimits))
	m := getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 500, m.TotalLimit)
	assert.EqualValues(t, 30, m.PeriodLimit)
	assert.EqualValues(t, 40, m.PeriodUsed, "same period type keeps usage")

	require.NoError(t, UpdateWalletMemberLimits(member.Id, owner.Id, WalletMemberLimits{TotalLimit: 500, PeriodType: WalletPeriodMonth, PeriodLimit: 300}))
	m = getWalletMemberFromDB(t, member.Id)
	assert.Equal(t, WalletPeriodMonth, m.PeriodType)
	assert.EqualValues(t, 40, m.PeriodUsed, "switching to monthly carries over this month's usage")
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, walletLocation).Unix(), m.PeriodStart)

	// 0 = admin-only override (owner id 0) is allowed.
	require.NoError(t, UpdateWalletMemberLimits(member.Id, 0, unlimitedWalletLimits()))
}

// 切换周期类型时，新周期的已用额度取自同时累计的今日 / 本月用量，而不是清零。
func TestUpdateWalletMemberLimitsCarriesUsageAcrossPeriodTypes(t *testing.T) {
	yesterday := time.Date(2026, 12, 17, 10, 0, 0, 0, walletLocation)
	today := time.Date(2026, 12, 18, 15, 0, 0, 0, walletLocation)
	dayStart := time.Date(2026, 12, 18, 0, 0, 0, 0, walletLocation).Unix()
	monthStart := time.Date(2026, 12, 1, 0, 0, 0, 0, walletLocation).Unix()
	daily := WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 100}
	monthly := WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodMonth, PeriodLimit: 150}
	none := WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodNone, PeriodLimit: -1}

	cases := []struct {
		name      string
		initial   WalletMemberLimits
		via       []WalletMemberLimits // 中途经过的周期设置，期间当天再花 10
		final     WalletMemberLimits
		wantUsed  int64
		wantStart int64
		wantRoom  int // 切换后还能再预扣的最大额度
	}{
		{name: "day to month", initial: daily, final: monthly, wantUsed: 130, wantStart: monthStart, wantRoom: 20},
		{name: "day to none to month", initial: daily, via: []WalletMemberLimits{none}, final: monthly, wantUsed: 140, wantStart: monthStart, wantRoom: 10},
		{name: "month to day", initial: WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodMonth, PeriodLimit: 1000}, final: WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 120}, wantUsed: 100, wantStart: dayStart, wantRoom: 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			truncateTables(t)
			resetBatchUpdateTestState(t)
			setWalletTestNow(t, yesterday)
			owner, member := bindTestMember(t, 10000, 0, tc.initial)
			reserved, err := ReserveWalletQuota(member.Id, 30)
			require.NoError(t, err)
			require.True(t, reserved)

			setWalletTestNow(t, today)
			reserved, err = ReserveWalletQuota(member.Id, 100)
			require.NoError(t, err)
			require.True(t, reserved)

			for _, limits := range tc.via {
				require.NoError(t, UpdateWalletMemberLimits(member.Id, owner.Id, limits))
				require.NoError(t, ChargeWalletQuota(member.Id, 0, 10))
			}
			require.NoError(t, UpdateWalletMemberLimits(member.Id, owner.Id, tc.final))

			m := getWalletMemberFromDB(t, member.Id)
			assert.EqualValues(t, tc.wantUsed, m.PeriodUsed)
			assert.Equal(t, tc.wantStart, m.PeriodStart)

			reserved, err = ReserveWalletQuota(member.Id, tc.wantRoom+1)
			assert.False(t, reserved)
			var limitErr *WalletLimitError
			require.ErrorAs(t, err, &limitErr)
			assert.Equal(t, tc.final.PeriodType, limitErr.Kind)
			reserved, err = ReserveWalletQuota(member.Id, tc.wantRoom)
			require.NoError(t, err)
			assert.True(t, reserved)
		})
	}
}

// 今日 / 本月两组用量按扣费快照各自归属：跨天的迟到退款只回退本月，跨月的只回退累计。
func TestWalletMemberDayAndMonthUsageFollowChargeSnapshot(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	nov30 := time.Date(2026, 11, 30, 23, 59, 0, 0, walletLocation)
	setWalletTestNow(t, nov30)
	_, member := bindTestMember(t, 10000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 1000})

	lastMonth := NewWalletCharge(member.Id)
	reserved, err := lastMonth.Reserve(500)
	require.NoError(t, err)
	require.True(t, reserved)

	dec1 := time.Date(2026, 12, 1, 23, 59, 0, 0, walletLocation)
	setWalletTestNow(t, dec1)
	yesterday := NewWalletCharge(member.Id)
	reserved, err = yesterday.Reserve(100)
	require.NoError(t, err)
	require.True(t, reserved)

	setWalletTestNow(t, dec1.Add(2*time.Minute))
	reserved, err = NewWalletCharge(member.Id).Reserve(10)
	require.NoError(t, err)
	require.True(t, reserved)

	require.NoError(t, yesterday.Charge(-80))
	require.NoError(t, yesterday.Charge(30))
	require.NoError(t, lastMonth.Charge(-200))

	m := getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 10, m.DayUsed)
	assert.Equal(t, time.Date(2026, 12, 2, 0, 0, 0, 0, walletLocation).Unix(), m.DayStart)
	assert.EqualValues(t, 100-80+30+10, m.MonthUsed)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, walletLocation).Unix(), m.MonthStart)
	assert.EqualValues(t, 500+100+10-80+30-200, m.TotalUsed)
}

// 升级前已有的成员行：按旧的 period_used 补出对应的今日 / 本月用量，重复执行不覆盖。
func TestMigrateWalletMemberUsageCountersBackfillsOnce(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, walletLocation)
	setWalletTestNow(t, now)
	dayStart := time.Date(2026, 12, 18, 0, 0, 0, 0, walletLocation).Unix()
	monthStart := time.Date(2026, 12, 1, 0, 0, 0, 0, walletLocation).Unix()

	_, dayMember := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 100})
	_, monthMember := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodMonth, PeriodLimit: 100})
	// 模拟旧版本写入的行：只有 period_used，两组新计数都是 0
	require.NoError(t, DB.Model(&WalletMember{}).Where("user_id = ?", dayMember.Id).
		Updates(map[string]any{"period_used": 70, "period_start": dayStart}).Error)
	require.NoError(t, DB.Model(&WalletMember{}).Where("user_id = ?", monthMember.Id).
		Updates(map[string]any{"period_used": 90, "period_start": monthStart}).Error)

	require.NoError(t, migrateWalletMemberUsageCounters(DB))
	m := getWalletMemberFromDB(t, dayMember.Id)
	assert.EqualValues(t, 70, m.DayUsed)
	assert.Equal(t, dayStart, m.DayStart)
	assert.EqualValues(t, 70, m.MonthUsed, "today's usage is the best known lower bound for this month")
	assert.Equal(t, monthStart, m.MonthStart)
	m = getWalletMemberFromDB(t, monthMember.Id)
	assert.EqualValues(t, 0, m.DayUsed)
	assert.EqualValues(t, 90, m.MonthUsed)
	assert.Equal(t, monthStart, m.MonthStart)

	require.NoError(t, ChargeWalletQuota(dayMember.Id, 0, 5))
	require.NoError(t, migrateWalletMemberUsageCounters(DB))
	m = getWalletMemberFromDB(t, dayMember.Id)
	assert.EqualValues(t, 75, m.DayUsed)
	assert.EqualValues(t, 75, m.MonthUsed)
}

func TestCreditTopUpQuotaGoesToOwnerWallet(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 100, 0, unlimitedWalletLimits())
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return creditTopUpQuota(tx, member.Id, 500, map[string]any{"stripe_customer": "cus_member"}, "stripe")
	}))
	assert.Equal(t, 600, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))

	var m User
	require.NoError(t, DB.Select("stripe_customer").First(&m, member.Id).Error)
	assert.Equal(t, "cus_member", m.StripeCustomer, "profile updates stay on the paying member")
	require.NoError(t, ValidateTopUpQuotaCapacity(member.Id, 1))
}

func TestWalletMemberUsageSummaryScopedToOwnerAndBindTime(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	bindTime := time.Date(2026, 12, 10, 12, 0, 0, 0, walletLocation)
	setWalletTestNow(t, bindTime)
	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	_, foreign := bindTestMember(t, 0, 0, unlimitedWalletLimits())

	rows := []QuotaData{
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: bindTime.Add(-time.Hour).Unix(), Count: 9, Quota: 900, TokenUsed: 9, TokenID: 1},
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: bindTime.Add(time.Hour).Unix(), Count: 2, Quota: 200, TokenUsed: 20, TokenID: 1},
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: bindTime.Add(2 * time.Hour).Unix(), Count: 1, Quota: 100, TokenUsed: 10, TokenID: 2},
		{UserID: member.Id, Username: member.Username, ModelName: "m2", CreatedAt: bindTime.Add(26 * time.Hour).Unix(), Count: 1, Quota: 50, TokenUsed: 5},
		{UserID: foreign.Id, Username: foreign.Username, ModelName: "m1", CreatedAt: bindTime.Add(time.Hour).Unix(), Count: 7, Quota: 700},
	}
	require.NoError(t, DB.Create(&rows).Error)

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, walletLocation).Unix()
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, walletLocation).Unix()
	items, err := GetWalletMemberUsageSummary(owner.Id, 0, start, end, WalletPeriodDay)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, WalletUsageSummaryItem{UserId: member.Id, Username: member.Username, ModelName: "m1", Bucket: "2026-12-10", Requests: 3, Tokens: 30, Quota: 300}, items[0])
	assert.Equal(t, WalletUsageSummaryItem{UserId: member.Id, Username: member.Username, ModelName: "m2", Bucket: "2026-12-11", Requests: 1, Tokens: 5, Quota: 50}, items[1])

	items, err = GetWalletMemberUsageSummary(owner.Id, 0, start, end, WalletPeriodMonth)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, "2026-12", items[0].Bucket)

	items, err = GetWalletMemberUsageSummary(owner.Id, foreign.Id, start, end, WalletPeriodDay)
	require.NoError(t, err)
	assert.Empty(t, items, "member filter cannot reach another owner's member")
}

func TestListWalletMemberCredits(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	setWalletTestNow(t, time.Date(2026, 12, 10, 12, 0, 0, 0, walletLocation))
	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	_, foreign := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	plain := createReserveTestUser(t, 0)

	for _, c := range []struct {
		userId int
		quota  int
		source string
	}{{member.Id, 500, "epay"}, {foreign.Id, 700, "epay"}, {plain.Id, 900, "epay"}, {member.Id, 300, "redemption"}} {
		require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
			return creditTopUpQuota(tx, c.userId, c.quota, nil, c.source)
		}))
	}

	items, total, err := ListWalletMemberCredits(owner.Id, 0, 0, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	require.Len(t, items, 2)
	assert.Equal(t, member.Id, items[0].UserId)
	assert.Equal(t, member.Username, items[0].Username)
	assert.ElementsMatch(t, []int{500, 300}, []int{items[0].Quota, items[1].Quota})

	items, total, err = ListWalletMemberCredits(owner.Id, foreign.Id, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, items)
	assert.Equal(t, 800, getUserQuotaFromDB(t, owner.Id))
}

func TestMemberRewardsAndBalanceSpendUseSharedWallet(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	require.NoError(t, DB.AutoMigrate(&Checkin{}))
	t.Cleanup(func() { DB.Exec("DELETE FROM checkins") })

	owner, member := bindTestMember(t, 1000, 0, unlimitedWalletLimits())

	// 签到奖励（事务路径）进主账号钱包
	_, err := userCheckinWithTransaction(&Checkin{UserId: member.Id, CheckinDate: "2026-12-18", QuotaAwarded: 50, CreatedAt: 1}, member.Id, 50)
	require.NoError(t, err)
	assert.Equal(t, 1050, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))

	// 邀请返利转余额进主账号钱包
	transfer := int(common.QuotaPerUnit)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", member.Id).Update("aff_quota", transfer).Error)
	memberRow := &User{Id: member.Id}
	require.NoError(t, memberRow.TransferAffQuotaToQuota(transfer))
	assert.Equal(t, 1050+transfer, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))
	var after User
	require.NoError(t, DB.Select("aff_quota").First(&after, member.Id).Error)
	assert.Zero(t, after.AffQuota)

	// 成员不能用共享余额购买个人订阅
	plan := SubscriptionPlan{Title: "wallet-plan", PriceAmount: 1, Enabled: true, DurationUnit: "month", DurationValue: 1}
	require.NoError(t, DB.Create(&plan).Error)
	assert.ErrorIs(t, PurchaseSubscriptionWithBalance(member.Id, plan.Id), ErrWalletMemberBalancePurchase)
	assert.Equal(t, 1050+transfer, getUserQuotaFromDB(t, owner.Id))
}

func TestWalletUsageSummaryIncludesOwnerSelf(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	bindTime := time.Date(2026, 12, 10, 12, 0, 0, 0, walletLocation)
	setWalletTestNow(t, bindTime)
	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())

	require.NoError(t, DB.Create(&[]QuotaData{
		// 主账号本人的消费不受绑定时间限制
		{UserID: owner.Id, Username: owner.Username, ModelName: "m1", CreatedAt: bindTime.Add(-48 * time.Hour).Unix(), Count: 4, Quota: 400, TokenUsed: 40},
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: bindTime.Add(time.Hour).Unix(), Count: 1, Quota: 100, TokenUsed: 10},
	}).Error)

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, walletLocation).Unix()
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, walletLocation).Unix()
	items, err := GetWalletMemberUsageSummary(owner.Id, 0, start, end, WalletPeriodMonth)
	require.NoError(t, err)
	require.Len(t, items, 2)
	byUser := map[int]WalletUsageSummaryItem{}
	for _, item := range items {
		byUser[item.UserId] = item
	}
	assert.True(t, byUser[owner.Id].IsOwner)
	assert.EqualValues(t, 400, byUser[owner.Id].Quota)
	assert.False(t, byUser[member.Id].IsOwner)
	assert.EqualValues(t, 100, byUser[member.Id].Quota)

	// 只看主账号本人
	items, err = GetWalletMemberUsageSummary(owner.Id, owner.Id, start, end, WalletPeriodMonth)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, owner.Id, items[0].UserId)
}

func TestWalletCompanyNameRulesAndSearch(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	other := createReserveTestUser(t, 0)

	require.NoError(t, SetWalletCompanyName(owner.Id, "  Acme 钜敖科技  "))
	var row User
	require.NoError(t, DB.Select("company_name").First(&row, owner.Id).Error)
	assert.Equal(t, "Acme 钜敖科技", row.CompanyName)

	assert.ErrorIs(t, SetWalletCompanyName(member.Id, "x"), ErrWalletCompanyInvalid, "members inherit the owner's company")
	assert.ErrorIs(t, SetWalletCompanyName(owner.Id, string(make([]rune, 65))), ErrWalletCompanyInvalid)

	// 有公司名称的账号不能被绑定为成员
	require.NoError(t, SetWalletCompanyName(other.Id, "Other Co"))
	assert.ErrorIs(t, BindWalletMember(other.Id, owner.Id, unlimitedWalletLimits()), ErrWalletBindInvalid)

	// 按公司名称搜索：找到主账号和它的成员
	users, total, err := SearchUsers("", "", "", "钜敖", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	ids := []int{users[0].Id, users[1].Id}
	assert.ElementsMatch(t, []int{owner.Id, member.Id}, ids)

	view, err := GetWalletMember(member.Id)
	require.NoError(t, err)
	assert.Equal(t, "Acme 钜敖科技", view.OwnerCompany)

	// 清空公司名称
	require.NoError(t, SetWalletCompanyName(owner.Id, ""))
	_, total, err = SearchUsers("", "", "", "钜敖", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Zero(t, total)
}

// ---- review fixes ----

func TestWalletChargeKeepsPayerAndPeriodSnapshot(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	day1 := time.Date(2026, 12, 18, 23, 59, 0, 0, walletLocation)
	setWalletTestNow(t, day1)

	owner, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 500})

	charge := NewWalletCharge(member.Id)
	assert.Equal(t, owner.Id, charge.PayerId)
	reserved, err := charge.Reserve(100)
	require.NoError(t, err)
	require.True(t, reserved)

	// 跨天后另一笔请求把周期滚到第二天
	setWalletTestNow(t, day1.Add(2*time.Minute))
	reserved, err = NewWalletCharge(member.Id).Reserve(10)
	require.NoError(t, err)
	require.True(t, reserved)

	// 昨天那笔多退 80、又补扣 30：只调整累计用量，不碰今天的周期用量
	require.NoError(t, charge.Charge(-80))
	require.NoError(t, charge.Charge(30))
	m := getWalletMemberFromDB(t, member.Id)
	assert.EqualValues(t, 10, m.PeriodUsed)
	assert.EqualValues(t, 100+10-80+30, m.TotalUsed)
	assert.Equal(t, 1000-100-10+80-30, getUserQuotaFromDB(t, owner.Id))
}

func TestWalletChargeRefundAfterUnbindGoesToOriginalPayer(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 1000, 0, unlimitedWalletLimits())
	charge := NewWalletCharge(member.Id)
	reserved, err := charge.Reserve(300)
	require.NoError(t, err)
	require.True(t, reserved)
	require.NoError(t, UnbindWalletMember(member.Id))

	require.NoError(t, charge.Charge(-300))
	assert.Equal(t, 1000, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))
}

func TestReserveWalletQuotaZeroRejectsExhaustedMember(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation))

	_, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: -1, PeriodType: WalletPeriodDay, PeriodLimit: 100})
	reserved, err := ReserveWalletQuota(member.Id, 0)
	require.NoError(t, err)
	assert.True(t, reserved, "a member with room left passes a zero estimate")

	require.NoError(t, ChargeWalletQuota(member.Id, 0, 100))
	reserved, err = ReserveWalletQuota(member.Id, 0)
	assert.False(t, reserved)
	var limitErr *WalletLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, WalletLimitDay, limitErr.Kind)
}

func TestCheckWalletSpendEnforcesBalanceAndLimits(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	setWalletTestNow(t, time.Date(2026, 12, 18, 10, 0, 0, 0, walletLocation))

	owner, member := bindTestMember(t, 1000, 0, WalletMemberLimits{TotalLimit: 300, PeriodType: WalletPeriodNone, PeriodLimit: -1})

	charge, err := CheckWalletSpend(member.Id, 200)
	require.NoError(t, err)
	assert.Equal(t, owner.Id, charge.PayerId)

	_, err = CheckWalletSpend(member.Id, 301)
	var limitErr *WalletLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, WalletLimitTotal, limitErr.Kind)

	_, err = CheckWalletSpend(owner.Id, 1001)
	assert.ErrorIs(t, err, ErrWalletBalanceInsufficient)
	assert.Equal(t, 1000, getUserQuotaFromDB(t, owner.Id), "checking never charges")
}

func TestReserveWalletQuotaDeniesMemberWithoutLimitRow(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner := createReserveTestUser(t, 1000)
	member := createReserveTestUser(t, 0)
	// 不一致状态：users.wallet_user_id 指向主账号，但 wallet_members 没有记录
	require.NoError(t, DB.Model(&User{}).Where("id = ?", member.Id).Update("wallet_user_id", owner.Id).Error)

	reserved, err := ReserveWalletQuota(member.Id, 10)
	assert.False(t, reserved)
	assert.ErrorIs(t, err, ErrWalletMemberNotFound)
	assert.Equal(t, 1000, getUserQuotaFromDB(t, owner.Id))
}

func TestBindAndUnbindBumpMemberAuthVersion(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner := createReserveTestUser(t, 0)
	member := createReserveTestUser(t, 0)
	version := func() int64 {
		var u User
		require.NoError(t, DB.Select("auth_version").First(&u, member.Id).Error)
		return u.AuthVersion
	}
	before := version()
	require.NoError(t, BindWalletMember(member.Id, owner.Id, unlimitedWalletLimits()))
	afterBind := version()
	assert.Greater(t, afterBind, before)
	require.NoError(t, UnbindWalletMember(member.Id))
	assert.Greater(t, version(), afterBind)
}

func TestDeletingWalletLinkedUsersIsRejected(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	assert.ErrorIs(t, DeleteUserById(owner.Id), ErrWalletUserLinked)
	assert.ErrorIs(t, DeleteUserById(member.Id), ErrWalletUserLinked)
	assert.ErrorIs(t, HardDeleteUserById(owner.Id), ErrWalletUserLinked)
	assert.ErrorIs(t, HardDeleteUserById(member.Id), ErrWalletUserLinked)

	require.NoError(t, UnbindWalletMember(member.Id))
	require.NoError(t, HardDeleteUserById(member.Id))
	require.NoError(t, DeleteUserById(owner.Id))
}

func TestBatchUpdatedQuotaLandsOnSharedWallet(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner := createReserveTestUser(t, 1000)
	member := createReserveTestUser(t, 500)
	// 绑定前已记入批量队列、尚未落库的成员扣费
	addNewRecord(BatchUpdateTypeUserQuota, member.Id, -100)
	require.NoError(t, BindWalletMember(member.Id, owner.Id, unlimitedWalletLimits()))

	batchUpdate()
	assert.Equal(t, 1000+500-100, getUserQuotaFromDB(t, owner.Id))
	assert.Equal(t, 0, getUserQuotaFromDB(t, member.Id))
}

func TestWalletUsageSummaryHidesUsageBeforeBindingWithinTheHour(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	bindTime := time.Date(2026, 12, 10, 12, 20, 0, 0, walletLocation)
	setWalletTestNow(t, bindTime)
	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())

	hour := time.Date(2026, 12, 10, 12, 0, 0, 0, walletLocation)
	require.NoError(t, DB.Create(&[]QuotaData{
		// 绑定当小时的汇总行包含绑定前的消费，不能直接用
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: hour.Unix(), Count: 2, Quota: 140, TokenUsed: 14},
		{UserID: member.Id, Username: member.Username, ModelName: "m1", CreatedAt: hour.Add(time.Hour).Unix(), Count: 1, Quota: 60, TokenUsed: 6},
	}).Error)
	require.NoError(t, LOG_DB.Create(&[]Log{
		{UserId: member.Id, Username: member.Username, Type: LogTypeConsume, ModelName: "m1", Quota: 100, PromptTokens: 7, CompletionTokens: 3, CreatedAt: bindTime.Add(-10 * time.Minute).Unix()},
		{UserId: member.Id, Username: member.Username, Type: LogTypeConsume, ModelName: "m1", Quota: 40, PromptTokens: 3, CompletionTokens: 1, CreatedAt: bindTime.Add(10 * time.Minute).Unix()},
	}).Error)

	start := time.Date(2026, 12, 10, 0, 0, 0, 0, walletLocation).Unix()
	end := time.Date(2026, 12, 11, 0, 0, 0, 0, walletLocation).Unix()
	items, err := GetWalletMemberUsageSummary(owner.Id, member.Id, start, end, WalletPeriodDay)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.EqualValues(t, 40+60, items[0].Quota)
	assert.EqualValues(t, 1+1, items[0].Requests)
	assert.EqualValues(t, 4+6, items[0].Tokens)
	assert.Equal(t, member.Username, items[0].Username)
}

func TestSearchUsersFiltersAreCaseInsensitive(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)

	owner, member := bindTestMember(t, 0, 0, unlimitedWalletLimits())
	require.NoError(t, SetWalletCompanyName(owner.Id, "ACME Corp"))
	require.NoError(t, DB.Model(&User{}).Where("id = ?", owner.Id).Updates(map[string]any{"remark": "East Region", "group": "VIP_Gold"}).Error)

	_, total, err := SearchUsers("", "", "", "acme", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, total, "owner and member")
	_, total, err = SearchUsers("", "", "east region", "", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	_, total, err = SearchUsers("", "vip_gold", "", "", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	_, total, err = SearchUsers("", "vip%", "", "", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Zero(t, total, "% is still matched literally")
	_ = member
}
