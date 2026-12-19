package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"gorm.io/gorm"
)

// 共享钱包（付费主账号）：成员的 users.wallet_user_id 指向主账号，钱包读写
// （余额、预扣、扣费、退款、充值到账）都落在主账号上；成员的累计 / 周期上限
// 记在 wallet_members。只有一层，主账号自身不能再是成员。

const (
	WalletPeriodNone  = ""
	WalletPeriodDay   = "day"
	WalletPeriodMonth = "month"

	WalletLimitTotal = "total"
	WalletLimitDay   = WalletPeriodDay
	WalletLimitMonth = WalletPeriodMonth

	// 消费汇总一次最多查询的时间跨度
	WalletUsageMaxRangeSeconds = 366 * 24 * 3600
)

var (
	ErrWalletBindInvalid    = errors.New("invalid shared wallet binding")
	ErrWalletMemberNotFound = errors.New("shared wallet member not found")
	// ErrWalletMemberBalancePurchase 成员不能用共享钱包余额购买个人订阅（订阅不共享）。
	ErrWalletMemberBalancePurchase = errors.New("共享钱包成员不能使用余额购买套餐，请使用在线支付")
	// ErrWalletCompanyInvalid 公司名称只能设在非成员账号上，且不超过 64 个字符。
	ErrWalletCompanyInvalid = errors.New("公司名称只能设置在非成员账号上，且不超过 64 个字符")
)

const walletCompanyMaxRunes = 64

// walletLocation 是周期切分所用的时区（北京时间，无夏令时）。
var walletLocation = time.FixedZone("CST", 8*3600)

// walletNow 便于测试固定时间。
var walletNow = time.Now

// WalletMember 记录一个成员的共享钱包上限与用量。
type WalletMember struct {
	UserId      int    `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	OwnerId     int    `json:"owner_id" gorm:"index;not null"`
	TotalLimit  int64  `json:"total_limit" gorm:"type:bigint;not null;default:-1"`
	TotalUsed   int64  `json:"total_used" gorm:"type:bigint;not null;default:0"`
	PeriodType  string `json:"period_type" gorm:"type:varchar(8);not null;default:''"`
	PeriodLimit int64  `json:"period_limit" gorm:"type:bigint;not null;default:-1"`
	PeriodUsed  int64  `json:"period_used" gorm:"type:bigint;not null;default:0"`
	PeriodStart int64  `json:"period_start" gorm:"type:bigint;not null;default:0"`
	CreatedAt   int64  `json:"created_at" gorm:"type:bigint"`
	UpdatedAt   int64  `json:"updated_at" gorm:"type:bigint"`
}

// WalletCredit 记录成员充值进主账号钱包的流水，供主账号查看。
type WalletCredit struct {
	Id        int    `json:"id"`
	OwnerId   int    `json:"owner_id" gorm:"index:idx_wallet_credit_owner_time,priority:1"`
	UserId    int    `json:"user_id" gorm:"index"`
	Quota     int    `json:"quota"`
	Source    string `json:"source" gorm:"type:varchar(32);default:''"`
	CreatedAt int64  `json:"created_at" gorm:"type:bigint;index:idx_wallet_credit_owner_time,priority:2"`
}

// WalletMemberLimits 是可由管理员或主账号设置的上限。-1 表示不限。
type WalletMemberLimits struct {
	TotalLimit  int64  `json:"total_limit"`
	PeriodType  string `json:"period_type"`
	PeriodLimit int64  `json:"period_limit"`
}

func (l WalletMemberLimits) valid() bool {
	if l.TotalLimit < -1 || l.PeriodLimit < -1 {
		return false
	}
	if l.TotalLimit > int64(common.MaxWalletQuota) || l.PeriodLimit > int64(common.MaxWalletQuota) {
		return false
	}
	return l.PeriodType == WalletPeriodNone || l.PeriodType == WalletPeriodDay || l.PeriodType == WalletPeriodMonth
}

// WalletLimitError 表示成员已达到某个共享额度上限。
type WalletLimitError struct {
	Kind string // total / day / month
}

func (e *WalletLimitError) Error() string {
	switch e.Kind {
	case WalletLimitDay:
		return "已达今日共享额度上限"
	case WalletLimitMonth:
		return "已达本月共享额度上限"
	default:
		return "已达共享额度累计上限"
	}
}

// walletPeriodStart 返回 now 所在周期的起点（Unix 秒）。不设周期时返回 0。
func walletPeriodStart(periodType string, now time.Time) int64 {
	t := now.In(walletLocation)
	switch periodType {
	case WalletPeriodDay:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, walletLocation).Unix()
	case WalletPeriodMonth:
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, walletLocation).Unix()
	default:
		return 0
	}
}

// WalletUserId 返回 userId 的钱包所属账号：成员返回主账号，其余返回自己。
func WalletUserId(userId int) int {
	if userId <= 0 {
		return userId
	}
	user, err := GetUserCache(userId)
	if err != nil || user == nil || user.WalletUserId <= 0 {
		return userId
	}
	return user.WalletUserId
}

func walletUserIdTx(tx *gorm.DB, userId int) (int, error) {
	var walletUserId int
	err := tx.Model(&User{}).Where("id = ?", userId).Select("wallet_user_id").Scan(&walletUserId).Error
	if err != nil {
		return 0, err
	}
	if walletUserId > 0 {
		return walletUserId, nil
	}
	return userId, nil
}

// adjustWalletMemberUsage 调整成员用量。enforce 为 true 时只在不超上限时成功；
// delta < 0 时按回退处理，不低于 0，且只回退当前周期内的周期用量。
// 返回是否更新了一行。
func adjustWalletMemberUsage(memberId int, ownerId int, delta int64, enforce bool) (bool, error) {
	if delta == 0 {
		return true, nil
	}
	now := walletNow()
	nowUnix := now.Unix()
	dayStart := walletPeriodStart(WalletPeriodDay, now)
	monthStart := walletPeriodStart(WalletPeriodMonth, now)
	// 当前周期起点依周期类型而定，用 CASE 在 SQL 内选取，保证一条语句原子完成。
	// 列赋值顺序有意让 period_used 先于 period_start：MySQL 按从左到右使用新值。
	const curStart = "(CASE period_type WHEN 'day' THEN ? WHEN 'month' THEN ? ELSE 0 END)"
	if delta < 0 {
		refund := -delta
		result := DB.Exec(
			"UPDATE wallet_members SET "+
				"period_used = CASE WHEN period_type <> '' AND period_start >= "+curStart+" THEN (CASE WHEN period_used > ? THEN period_used - ? ELSE 0 END) ELSE period_used END, "+
				"total_used = CASE WHEN total_used > ? THEN total_used - ? ELSE 0 END, "+
				"updated_at = ? "+
				"WHERE user_id = ? AND owner_id = ?",
			dayStart, monthStart, refund, refund, refund, refund, nowUnix, memberId, ownerId,
		)
		return result.RowsAffected == 1, result.Error
	}
	sql := "UPDATE wallet_members SET " +
		"period_used = CASE WHEN period_start < " + curStart + " THEN ? ELSE period_used + ? END, " +
		"total_used = total_used + ?, " +
		"period_start = " + curStart + ", " +
		"updated_at = ? " +
		"WHERE user_id = ? AND owner_id = ?"
	args := []any{dayStart, monthStart, delta, delta, delta, dayStart, monthStart, nowUnix, memberId, ownerId}
	if enforce {
		sql += " AND (total_limit < 0 OR total_used + ? <= total_limit)" +
			" AND (period_type = '' OR period_limit < 0 OR (CASE WHEN period_start < " + curStart + " THEN 0 ELSE period_used END) + ? <= period_limit)"
		args = append(args, delta, dayStart, monthStart, delta)
	}
	result := DB.Exec(sql, args...)
	return result.RowsAffected == 1, result.Error
}

// walletLimitKind 在预扣失败后判断是哪个上限挡住了请求。
func walletLimitKind(memberId int, amount int64) string {
	var m WalletMember
	if err := DB.First(&m, "user_id = ?", memberId).Error; err != nil {
		return WalletLimitTotal
	}
	if m.TotalLimit >= 0 && m.TotalUsed+amount > m.TotalLimit {
		return WalletLimitTotal
	}
	if m.PeriodType == WalletPeriodMonth {
		return WalletLimitMonth
	}
	return WalletLimitDay
}

// ReserveWalletQuota 预扣钱包额度。成员先占用自己的上限，再从主账号钱包预扣；
// 主账号余额不足时回滚成员用量。超出成员上限时返回 *WalletLimitError。
func ReserveWalletQuota(userId int, quota int) (bool, error) {
	if quota < 0 {
		return false, errors.New("quota 不能为负数！")
	}
	if quota == 0 {
		return true, nil
	}
	ownerId := WalletUserId(userId)
	if ownerId == userId {
		return TryReserveUserQuota(userId, quota)
	}
	ok, err := adjustWalletMemberUsage(userId, ownerId, int64(quota), true)
	if err != nil {
		return false, err
	}
	if !ok {
		var count int64
		if err := DB.Model(&WalletMember{}).Where("user_id = ? AND owner_id = ?", userId, ownerId).Count(&count).Error; err != nil {
			return false, err
		}
		if count > 0 {
			return false, &WalletLimitError{Kind: walletLimitKind(userId, int64(quota))}
		}
		// 没有上限记录：视为不限
	}
	reserved, err := TryReserveUserQuota(ownerId, quota)
	if err != nil || !reserved {
		if ok {
			if _, rollbackErr := adjustWalletMemberUsage(userId, ownerId, -int64(quota), false); rollbackErr != nil {
				common.SysError(fmt.Sprintf("failed to roll back shared wallet usage: member=%d owner=%d quota=%d err=%v", userId, ownerId, quota, rollbackErr))
			}
		}
		return false, err
	}
	return true, nil
}

// ChargeWalletQuota 无条件调整钱包：delta > 0 扣费、< 0 退还，成员用量同步调整。
// payerId 是提交时记下的付费方快照（异步任务用）；为 0 时按当前关系解析。
func ChargeWalletQuota(userId int, payerId int, delta int) error {
	if delta == 0 {
		return nil
	}
	if payerId <= 0 {
		payerId = WalletUserId(userId)
	}
	if payerId != userId {
		if _, err := adjustWalletMemberUsage(userId, payerId, int64(delta), false); err != nil {
			common.SysError(fmt.Sprintf("failed to adjust shared wallet usage: member=%d owner=%d delta=%d err=%v", userId, payerId, delta, err))
		}
	}
	if delta > 0 {
		return DecreaseUserQuota(payerId, delta, false)
	}
	return IncreaseUserQuota(payerId, -delta, false)
}

// IsWalletMember 返回 userId 当前是否为共享钱包成员。
func IsWalletMember(userId int) bool {
	return WalletUserId(userId) != userId
}

// BindWalletMember 把 memberId 绑定到 ownerId 的共享钱包（仅管理员调用）。
// 成员原有余额全部转入主账号。
func BindWalletMember(memberId int, ownerId int, limits WalletMemberLimits) error {
	if memberId <= 0 || ownerId <= 0 || memberId == ownerId || !limits.valid() {
		return ErrWalletBindInvalid
	}
	now := walletNow()
	var moved int
	var ownerName, memberName string
	err := DB.Transaction(func(tx *gorm.DB) error {
		var users []User
		if err := lockForUpdate(tx).Select("id", "username", "quota", "wallet_user_id", "company_name").
			Where("id IN ?", []int{memberId, ownerId}).Find(&users).Error; err != nil {
			return err
		}
		if len(users) != 2 {
			return ErrWalletBindInvalid
		}
		var member, owner User
		for _, u := range users {
			if u.Id == memberId {
				member = u
			} else {
				owner = u
			}
		}
		if member.WalletUserId != 0 || owner.WalletUserId != 0 {
			return ErrWalletBindInvalid
		}
		if strings.TrimSpace(member.CompanyName) != "" {
			// 设了公司名称的账号代表一家公司，不能再作为别人的成员
			return ErrWalletBindInvalid
		}
		var count int64
		if err := tx.Model(&WalletMember{}).Where("owner_id = ? OR user_id = ?", memberId, memberId).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrWalletBindInvalid
		}
		moved = member.Quota
		if moved != 0 {
			if err := tx.Model(&User{}).Where("id = ?", ownerId).
				Update("quota", gorm.Expr("quota + ?", moved)).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&User{}).Where("id = ?", memberId).
			Updates(map[string]any{"quota": 0, "wallet_user_id": ownerId}).Error; err != nil {
			return err
		}
		ownerName, memberName = owner.Username, member.Username
		return tx.Create(&WalletMember{
			UserId:      memberId,
			OwnerId:     ownerId,
			TotalLimit:  limits.TotalLimit,
			PeriodType:  limits.PeriodType,
			PeriodLimit: limits.PeriodLimit,
			PeriodStart: walletPeriodStart(limits.PeriodType, now),
			CreatedAt:   now.Unix(),
			UpdatedAt:   now.Unix(),
		}).Error
	})
	if err != nil {
		return err
	}
	if err := invalidateUserCache(memberId); err != nil {
		common.SysLog("failed to invalidate shared wallet member cache: " + err.Error())
	}
	if moved != 0 {
		if err := cacheIncrUserQuota(ownerId, int64(moved)); err != nil {
			common.SysLog("failed to sync shared wallet owner cache: " + err.Error())
		}
	}
	RecordLog(memberId, LogTypeSystem, fmt.Sprintf(
		"你的账号已加入主账号 %s 的共享钱包：调用费用从主账号钱包扣除，你的充值也将存入主账号钱包；"+
			"主账号可为你设置每日/每月/累计使用上限，可查看你的消费汇总（每天各模型的调用次数、token 数和金额）与充值记录，"+
			"看不到你的令牌、请求内容、IP 和日志明细。你原有的余额 %s 已转入主账号钱包。如需解除请联系管理员。",
		ownerName, logger.LogQuota(moved)))
	RecordLog(ownerId, LogTypeSystem, fmt.Sprintf("%s 已加入你的共享钱包，其原有余额 %s 已转入你的钱包", memberName, logger.LogQuota(moved)))
	return nil
}

// UnbindWalletMember 解除成员与主账号的共享钱包关系（仅管理员调用）。余额不退回。
func UnbindWalletMember(memberId int) error {
	var ownerId int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var m WalletMember
		if err := lockForUpdate(tx).First(&m, "user_id = ?", memberId).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrWalletMemberNotFound
			}
			return err
		}
		ownerId = m.OwnerId
		if err := tx.Delete(&WalletMember{}, "user_id = ?", memberId).Error; err != nil {
			return err
		}
		return tx.Model(&User{}).Where("id = ?", memberId).Update("wallet_user_id", 0).Error
	})
	if err != nil {
		return err
	}
	if err := invalidateUserCache(memberId); err != nil {
		common.SysLog("failed to invalidate shared wallet member cache: " + err.Error())
	}
	ownerName, _ := GetUsernameById(ownerId, false)
	memberName, _ := GetUsernameById(memberId, false)
	RecordLog(memberId, LogTypeSystem, fmt.Sprintf("你的账号已退出主账号 %s 的共享钱包，此后使用自己的钱包", ownerName))
	RecordLog(ownerId, LogTypeSystem, fmt.Sprintf("%s 已退出你的共享钱包", memberName))
	return nil
}

func describeWalletLimits(m WalletMemberLimits) string {
	total := "不限"
	if m.TotalLimit >= 0 {
		total = logger.LogQuota(int(m.TotalLimit))
	}
	period := "不设"
	switch m.PeriodType {
	case WalletPeriodDay:
		period = "每日 "
	case WalletPeriodMonth:
		period = "每月 "
	}
	if m.PeriodType != WalletPeriodNone {
		if m.PeriodLimit >= 0 {
			period += logger.LogQuota(int(m.PeriodLimit))
		} else {
			period += "不限"
		}
	}
	return fmt.Sprintf("累计上限 %s，周期上限 %s", total, period)
}

// UpdateWalletMemberLimits 修改成员上限。ownerId > 0 时只允许修改该主账号名下的成员；
// ownerId == 0 表示管理员操作。改周期类型时本期用量清零。
func UpdateWalletMemberLimits(memberId int, ownerId int, limits WalletMemberLimits) error {
	if !limits.valid() {
		return ErrWalletBindInvalid
	}
	now := walletNow()
	var before WalletMember
	err := DB.Transaction(func(tx *gorm.DB) error {
		query := lockForUpdate(tx).Where("user_id = ?", memberId)
		if ownerId > 0 {
			query = query.Where("owner_id = ?", ownerId)
		}
		if err := query.First(&before).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrWalletMemberNotFound
			}
			return err
		}
		updates := map[string]any{
			"total_limit":  limits.TotalLimit,
			"period_limit": limits.PeriodLimit,
			"period_type":  limits.PeriodType,
			"updated_at":   now.Unix(),
		}
		if before.PeriodType != limits.PeriodType {
			updates["period_used"] = 0
			updates["period_start"] = walletPeriodStart(limits.PeriodType, now)
		}
		return tx.Model(&WalletMember{}).Where("user_id = ?", memberId).Updates(updates).Error
	})
	if err != nil {
		return err
	}
	actor := "管理员"
	if ownerId > 0 {
		actor = "主账号"
	}
	oldLimits := WalletMemberLimits{TotalLimit: before.TotalLimit, PeriodType: before.PeriodType, PeriodLimit: before.PeriodLimit}
	content := fmt.Sprintf("%s调整了你的共享钱包额度：%s → %s", actor, describeWalletLimits(oldLimits), describeWalletLimits(limits))
	RecordLog(memberId, LogTypeSystem, content)
	if ownerId > 0 {
		memberName, _ := GetUsernameById(memberId, false)
		RecordLog(ownerId, LogTypeSystem, fmt.Sprintf("你调整了成员 %s 的共享钱包额度：%s → %s", memberName, describeWalletLimits(oldLimits), describeWalletLimits(limits)))
	}
	return nil
}

// WalletMemberView 是主账号 / 管理员看到的成员额度。
type WalletMemberView struct {
	WalletMember
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	OwnerUsername   string `json:"owner_username"`
	OwnerCompany    string `json:"owner_company"`
	PeriodRemaining int64  `json:"period_remaining"` // -1 不限
	TotalRemaining  int64  `json:"total_remaining"`  // -1 不限
}

func newWalletMemberView(m WalletMember, now time.Time) WalletMemberView {
	if m.PeriodType != WalletPeriodNone && m.PeriodStart < walletPeriodStart(m.PeriodType, now) {
		m.PeriodUsed = 0
	}
	view := WalletMemberView{WalletMember: m, PeriodRemaining: -1, TotalRemaining: -1}
	if m.TotalLimit >= 0 {
		view.TotalRemaining = max(m.TotalLimit-m.TotalUsed, 0)
	}
	if m.PeriodType != WalletPeriodNone && m.PeriodLimit >= 0 {
		view.PeriodRemaining = max(m.PeriodLimit-m.PeriodUsed, 0)
	}
	return view
}

// ListWalletMembers 列出主账号名下的成员（ownerId > 0），或管理员查看全部（ownerId == 0）。
func ListWalletMembers(ownerId int) ([]WalletMemberView, error) {
	var members []WalletMember
	query := DB.Order("created_at ASC")
	if ownerId > 0 {
		query = query.Where("owner_id = ?", ownerId)
	}
	if err := query.Find(&members).Error; err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(members)*2)
	for _, m := range members {
		ids = append(ids, m.UserId, m.OwnerId)
	}
	names := map[int]User{}
	if len(ids) > 0 {
		var users []User
		if err := DB.Select("id", "username", "display_name", "company_name").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, u := range users {
			names[u.Id] = u
		}
	}
	now := walletNow()
	views := make([]WalletMemberView, 0, len(members))
	for _, m := range members {
		view := newWalletMemberView(m, now)
		view.Username = names[m.UserId].Username
		view.DisplayName = names[m.UserId].DisplayName
		view.OwnerUsername = names[m.OwnerId].Username
		view.OwnerCompany = names[m.OwnerId].CompanyName
		views = append(views, view)
	}
	return views, nil
}

// GetWalletMember 返回成员自己的共享钱包信息；非成员返回 nil。
func GetWalletMember(memberId int) (*WalletMemberView, error) {
	var m WalletMember
	err := DB.First(&m, "user_id = ?", memberId).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	view := newWalletMemberView(m, walletNow())
	var owner User
	if err := DB.Select("username", "company_name").First(&owner, m.OwnerId).Error; err == nil {
		view.OwnerUsername = owner.Username
		view.OwnerCompany = owner.CompanyName
	}
	return &view, nil
}

// SetWalletCompanyName 设置（或清空）付费主账号代表的公司名称（仅管理员调用）。
// 成员不能单独设置，继承主账号的公司。
func SetWalletCompanyName(userId int, name string) error {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > walletCompanyMaxRunes {
		return ErrWalletCompanyInvalid
	}
	result := DB.Model(&User{}).Where("id = ? AND wallet_user_id = 0", userId).Update("company_name", name)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var count int64
		if err := DB.Model(&User{}).Where("id = ?", userId).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return gorm.ErrRecordNotFound
		}
		return ErrWalletCompanyInvalid
	}
	return nil
}

// WalletAvailableQuota 返回 userId 实际还能花的额度：普通账号与主账号是自己的钱包余额；
// 共享钱包成员是共享余额与自身剩余额度（累计、本期）中的最小值。
func WalletAvailableQuota(userId int) (int, error) {
	quota, err := GetUserQuota(userId, false)
	if err != nil || WalletUserId(userId) == userId {
		return quota, err
	}
	member, err := GetWalletMember(userId)
	if err != nil || member == nil {
		return quota, err
	}
	available := int64(quota)
	if member.TotalRemaining >= 0 {
		available = min(available, member.TotalRemaining)
	}
	if member.PeriodRemaining >= 0 {
		available = min(available, member.PeriodRemaining)
	}
	return int(available), nil
}

// CountWalletMembers 返回主账号名下的成员数。
func CountWalletMembers(ownerId int) (int64, error) {
	var count int64
	err := DB.Model(&WalletMember{}).Where("owner_id = ?", ownerId).Count(&count).Error
	return count, err
}

// walletMembersOf 返回主账号名下的成员（可按 memberId 过滤）。
func walletMembersOf(ownerId int, memberId int) ([]WalletMember, error) {
	var members []WalletMember
	query := DB.Where("owner_id = ?", ownerId)
	if memberId > 0 {
		query = query.Where("user_id = ?", memberId)
	}
	err := query.Find(&members).Error
	return members, err
}

// WalletUsageSummaryItem 是主账号可见的成员消费汇总，不含令牌、渠道等明细。
type WalletUsageSummaryItem struct {
	UserId    int    `json:"user_id"`
	Username  string `json:"username"`
	ModelName string `json:"model_name"`
	Bucket    string `json:"bucket"`   // 2026-12-18 或 2026-12
	IsOwner   bool   `json:"is_owner"` // 主账号本人的消费
	Requests  int64  `json:"requests"`
	Tokens    int64  `json:"tokens"`
	Quota     int64  `json:"quota"`
}

// GetWalletMemberUsageSummary 按成员、日或月、模型汇总 quota_data，只统计绑定之后的数据。
func GetWalletMemberUsageSummary(ownerId int, memberId int, start int64, end int64, granularity string) ([]WalletUsageSummaryItem, error) {
	members := []WalletMember{}
	if memberId <= 0 || memberId == ownerId {
		// 主账号本人：不受绑定时间限制，CreatedAt 置 0
		members = append(members, WalletMember{UserId: ownerId, OwnerId: ownerId})
	}
	if memberId != ownerId {
		others, err := walletMembersOf(ownerId, memberId)
		if err != nil {
			return nil, err
		}
		members = append(members, others...)
	}
	layout := "2006-01-02"
	if granularity == WalletPeriodMonth {
		layout = "2006-01"
	}
	type key struct {
		userId int
		model  string
		bucket string
	}
	sums := map[key]*WalletUsageSummaryItem{}
	for _, m := range members {
		// quota_data 按小时起点记账，绑定当小时的数据从该小时起点算起。
		from := max(start, m.CreatedAt-m.CreatedAt%3600)
		if from >= end {
			continue
		}
		var rows []struct {
			ModelName string
			CreatedAt int64
			Count     int64
			TokenUsed int64
			Quota     int64
		}
		if err := DB.Table("quota_data").
			Select("model_name, created_at, SUM(count) AS count, SUM(token_used) AS token_used, SUM(quota) AS quota").
			Where("user_id = ? AND created_at >= ? AND created_at < ?", m.UserId, from, end).
			Group("model_name, created_at").Scan(&rows).Error; err != nil {
			return nil, err
		}
		username, _ := GetUsernameById(m.UserId, false)
		for _, r := range rows {
			k := key{m.UserId, r.ModelName, time.Unix(r.CreatedAt, 0).In(walletLocation).Format(layout)}
			item := sums[k]
			if item == nil {
				item = &WalletUsageSummaryItem{UserId: m.UserId, Username: username, ModelName: r.ModelName, Bucket: k.bucket, IsOwner: m.UserId == ownerId}
				sums[k] = item
			}
			item.Requests += r.Count
			item.Tokens += r.TokenUsed
			item.Quota += r.Quota
		}
	}
	items := make([]WalletUsageSummaryItem, 0, len(sums))
	for _, item := range sums {
		items = append(items, *item)
	}
	slices.SortFunc(items, func(a, b WalletUsageSummaryItem) int {
		if a.Bucket != b.Bucket {
			if a.Bucket < b.Bucket {
				return -1
			}
			return 1
		}
		if a.UserId != b.UserId {
			return a.UserId - b.UserId
		}
		if a.ModelName < b.ModelName {
			return -1
		}
		if a.ModelName > b.ModelName {
			return 1
		}
		return 0
	})
	return items, nil
}

// WalletCreditItem 是主账号可见的成员充值记录。
type WalletCreditItem struct {
	WalletCredit
	Username string `json:"username"`
}

// ListWalletMemberCredits 分页列出主账号名下成员充值进共享钱包的记录。
func ListWalletMemberCredits(ownerId int, memberId int, offset int, limit int) ([]WalletCreditItem, int64, error) {
	query := DB.Model(&WalletCredit{}).Where("owner_id = ?", ownerId)
	if memberId > 0 {
		query = query.Where("user_id = ?", memberId)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var credits []WalletCredit
	if err := query.Order("id DESC").Offset(offset).Limit(limit).Find(&credits).Error; err != nil {
		return nil, 0, err
	}
	items := make([]WalletCreditItem, 0, len(credits))
	for _, c := range credits {
		username, _ := GetUsernameById(c.UserId, false)
		items = append(items, WalletCreditItem{WalletCredit: c, Username: username})
	}
	return items, total, nil
}
