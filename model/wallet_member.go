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
	// ErrWalletMemberAffTransfer 拒绝成员把邀请返利转入余额：成员没有自己的钱包，转入等同充值。
	ErrWalletMemberAffTransfer = errors.New("共享钱包成员不能把邀请返利转入余额")
	ErrWalletCompanyInvalid    = errors.New("公司名称只能设置在非成员账号上，且不超过 64 个字符")
	// ErrWalletBalanceInsufficient 付款钱包余额不足（先查后扣的旧计费路径使用）。
	ErrWalletBalanceInsufficient = errors.New("钱包余额不足")
	// ErrWalletUserLinked 共享钱包主账号或成员不能直接删除。
	ErrWalletUserLinked = errors.New("该账号是共享钱包主账号或成员，请先解除共享钱包关系再删除")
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
	// 今日 / 本月用量与所属周期起点：不论设置的周期类型是什么都同时累计，
	// 切换周期类型时直接取对应一组作为新周期的已用额度。
	DayUsed    int64 `json:"day_used" gorm:"type:bigint;not null;default:0"`
	DayStart   int64 `json:"day_start" gorm:"type:bigint;not null;default:0"`
	MonthUsed  int64 `json:"month_used" gorm:"type:bigint;not null;default:0"`
	MonthStart int64 `json:"month_start" gorm:"type:bigint;not null;default:0"`
	CreatedAt  int64 `json:"created_at" gorm:"type:bigint"`
	UpdatedAt  int64 `json:"updated_at" gorm:"type:bigint"`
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

// WalletCharge 是一笔钱包扣费的快照：调用者、付款钱包，以及预扣发生的时间。
// 预扣、结算、退款都按同一份快照执行，中途解绑或跨天/跨月都不会改变
// 钱退给谁、用量记到哪个周期。
type WalletCharge struct {
	UserId    int   // 调用者（共享钱包成员或付款账号本人）
	PayerId   int   // 付款钱包；<=0 时按当前绑定关系解析
	ChargedAt int64 // 预扣时间（Unix 秒）；<=0 时按当前时间
}

// NewWalletCharge 解析 userId 当前的付款钱包，并以当前时间作为周期快照。
func NewWalletCharge(userId int) WalletCharge {
	return WalletCharge{UserId: userId, PayerId: WalletUserId(userId), ChargedAt: walletNow().Unix()}
}

func (c WalletCharge) normalized() WalletCharge {
	if c.PayerId <= 0 {
		c.PayerId = WalletUserId(c.UserId)
	}
	if c.ChargedAt <= 0 {
		c.ChargedAt = walletNow().Unix()
	}
	return c
}

// Balance 返回付款钱包的当前余额（不再做共享钱包解析）。
func (c WalletCharge) Balance() (int, error) {
	return getWalletQuota(c.normalized().PayerId, false)
}

// IsMember 返回这笔扣费是否由共享钱包主账号代付。
func (c WalletCharge) IsMember() bool {
	return c.PayerId > 0 && c.PayerId != c.UserId
}

// migrateWalletMemberUsageCounters 为升级前就存在的成员行补出今日 / 本月用量。
// 旧版本只记了 period_used：每日周期的行补今日用量，本月用量也至少有今日这部分；
// 每月周期的行补本月用量，今日用量无从得知，保持 0。
// 只处理两组计数都从未写过的行（新版本任何一次扣费都会写入两个起点），可重复执行。
func migrateWalletMemberUsageCounters(db *gorm.DB) error {
	var rows []WalletMember
	err := db.Where("day_start = 0 AND month_start = 0 AND period_start > 0 AND period_used > 0 AND period_type IN ?",
		[]string{WalletPeriodDay, WalletPeriodMonth}).Find(&rows).Error
	if err != nil {
		return err
	}
	for _, m := range rows {
		updates := map[string]any{
			"month_used":  m.PeriodUsed,
			"month_start": walletPeriodStart(WalletPeriodMonth, time.Unix(m.PeriodStart, 0)),
		}
		if m.PeriodType == WalletPeriodDay {
			updates["day_used"] = m.PeriodUsed
			updates["day_start"] = m.PeriodStart
		}
		err := db.Model(&WalletMember{}).
			Where("user_id = ? AND day_start = 0 AND month_start = 0", m.UserId).
			Updates(updates).Error
		if err != nil {
			return err
		}
	}
	return nil
}

// walletPeriodStartExpr 按行上的 period_type 选出 day/month 周期起点。
const walletPeriodStartExpr = "(CASE period_type WHEN 'day' THEN ? WHEN 'month' THEN ? ELSE 0 END)"

// adjustWalletMemberUsage 调整成员用量，返回是否更新了一行。
//   - enforce=true（预扣）：按当前周期检查并占用上限，到期的周期在同一条语句里清零。
//   - delta>0 且不检查（结算补扣）：只有成员仍在快照所属周期内才计入周期用量；
//     周期已经翻过则只计累计用量。
//   - delta<0（退款）：同理，只回退快照所属周期的用量，均不低于 0。
//
// 列赋值顺序有意让 period_used 先于 period_start：MySQL 按从左到右使用新值。
func adjustWalletMemberUsage(c WalletCharge, delta int64, enforce bool) (bool, error) {
	if delta == 0 {
		return true, nil
	}
	now := walletNow()
	nowUnix := now.Unix()
	snapshot := time.Unix(c.ChargedAt, 0)
	if enforce {
		snapshot = now
	}
	snapDay := walletPeriodStart(WalletPeriodDay, snapshot)
	snapMonth := walletPeriodStart(WalletPeriodMonth, snapshot)
	// 三组周期用量：按 period_type 的本期用量（上限检查用），以及始终累计的今日 / 本月用量。
	// guard 为空表示该组不论周期类型都调整。
	counters := []struct {
		used, start, guard, snap string
		snapArgs                 []any
	}{
		{"period_used", "period_start", "period_type <> '' AND ", walletPeriodStartExpr, []any{snapDay, snapMonth}},
		{"day_used", "day_start", "", "?", []any{snapDay}},
		{"month_used", "month_start", "", "?", []any{snapMonth}},
	}
	var set strings.Builder
	var args []any
	for _, k := range counters {
		switch {
		case delta < 0:
			// 退款：只回退快照所属周期的用量，不低于 0
			fmt.Fprintf(&set, "%[1]s = CASE WHEN %[3]s%[2]s = %[4]s THEN (CASE WHEN %[1]s > ? THEN %[1]s - ? ELSE 0 END) ELSE %[1]s END, ",
				k.used, k.start, k.guard, k.snap)
			args = append(append(args, k.snapArgs...), -delta, -delta)
		case !enforce:
			// 结算补扣：快照周期比行上的新则开新周期，相同则累加，已翻过则不计
			fmt.Fprintf(&set, "%[1]s = CASE WHEN %[2]s < %[3]s THEN ? WHEN %[2]s = %[3]s THEN %[1]s + ? ELSE %[1]s END, "+
				"%[2]s = CASE WHEN %[2]s < %[3]s THEN %[3]s ELSE %[2]s END, ",
				k.used, k.start, k.snap)
			args = append(args, k.snapArgs...)
			args = append(args, delta)
			args = append(args, k.snapArgs...)
			args = append(args, delta)
			args = append(args, k.snapArgs...)
			args = append(args, k.snapArgs...)
		default:
			// 预扣：按当前周期累加，到期的周期清零后重新计
			fmt.Fprintf(&set, "%[1]s = CASE WHEN %[2]s < %[3]s THEN ? ELSE %[1]s + ? END, %[2]s = %[3]s, ",
				k.used, k.start, k.snap)
			args = append(args, k.snapArgs...)
			args = append(args, delta, delta)
			args = append(args, k.snapArgs...)
		}
	}
	if delta < 0 {
		set.WriteString("total_used = CASE WHEN total_used > ? THEN total_used - ? ELSE 0 END, ")
		args = append(args, -delta, -delta)
	} else {
		set.WriteString("total_used = total_used + ?, ")
		args = append(args, delta)
	}
	query := "UPDATE wallet_members SET " + set.String() + "updated_at = ? WHERE user_id = ? AND owner_id = ?"
	args = append(args, nowUnix, c.UserId, c.PayerId)
	if enforce {
		query += " AND (total_limit < 0 OR total_used + ? <= total_limit)" +
			" AND (period_type = '' OR period_limit < 0 OR (CASE WHEN period_start < " + walletPeriodStartExpr + " THEN 0 ELSE period_used END) + ? <= period_limit)"
		args = append(args, delta, snapDay, snapMonth, delta)
	}
	result := DB.Exec(query, args...)
	return result.RowsAffected == 1, result.Error
}

// memberLimitRoom 检查成员按当前周期还能不能再花 amount（amount<=0 时检查是否已用尽）。
// 只读检查，不占用额度；用于预扣估算为 0、Midjourney、Realtime 这类先查后扣的路径。
func memberLimitRoom(c WalletCharge, amount int64) error {
	var m WalletMember
	err := DB.Where("user_id = ? AND owner_id = ?", c.UserId, c.PayerId).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return walletMembershipMissing(c)
	}
	if err != nil {
		return err
	}
	need := max(amount, 1)
	if m.TotalLimit >= 0 && m.TotalUsed+need > m.TotalLimit {
		return &WalletLimitError{Kind: WalletLimitTotal}
	}
	if m.PeriodType == WalletPeriodNone || m.PeriodLimit < 0 {
		return nil
	}
	periodUsed := m.PeriodUsed
	if m.PeriodStart < walletPeriodStart(m.PeriodType, walletNow()) {
		periodUsed = 0
	}
	if periodUsed+need > m.PeriodLimit {
		return &WalletLimitError{Kind: m.PeriodType}
	}
	return nil
}

// walletMembershipMissing 处理「缓存认为是成员，但找不到对应的上限记录」：
// 清掉可能过期的用户缓存，并拒绝本次扣费，下一次请求按数据库的真实关系解析。
func walletMembershipMissing(c WalletCharge) error {
	if err := invalidateUserCache(c.UserId); err != nil {
		common.SysError(fmt.Sprintf("failed to invalidate stale shared wallet cache for user %d: %v", c.UserId, err))
	}
	return ErrWalletMemberNotFound
}

// walletLimitKind 在预扣失败后判断是哪个上限挡住了请求。
func walletLimitKind(m WalletMember, amount int64) string {
	if m.TotalLimit >= 0 && m.TotalUsed+amount > m.TotalLimit {
		return WalletLimitTotal
	}
	if m.PeriodType == WalletPeriodMonth {
		return WalletLimitMonth
	}
	return WalletLimitDay
}

// Reserve 预扣钱包额度。成员先占用自己的上限，再从主账号钱包预扣；
// 主账号余额不足时回滚成员用量。超出成员上限时返回 *WalletLimitError；
// 成员预扣估算为 0 时也会检查上限是否已经用尽。
func (c WalletCharge) Reserve(quota int) (bool, error) {
	if quota < 0 {
		return false, errors.New("quota 不能为负数！")
	}
	c = c.normalized()
	if !c.IsMember() {
		if quota == 0 {
			return true, nil
		}
		return tryReserveWalletQuota(c.PayerId, quota)
	}
	if quota == 0 {
		if err := memberLimitRoom(c, 0); err != nil {
			return false, err
		}
		return true, nil
	}
	ok, err := adjustWalletMemberUsage(c, int64(quota), true)
	if err != nil {
		return false, err
	}
	if !ok {
		var m WalletMember
		err := DB.Where("user_id = ? AND owner_id = ?", c.UserId, c.PayerId).First(&m).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, walletMembershipMissing(c)
		}
		if err != nil {
			return false, err
		}
		return false, &WalletLimitError{Kind: walletLimitKind(m, int64(quota))}
	}
	reserved, err := tryReserveWalletQuota(c.PayerId, quota)
	if err != nil || !reserved {
		if _, rollbackErr := adjustWalletMemberUsage(c, -int64(quota), false); rollbackErr != nil {
			common.SysError(fmt.Sprintf("failed to roll back shared wallet usage: member=%d owner=%d quota=%d err=%v", c.UserId, c.PayerId, quota, rollbackErr))
		}
		return false, err
	}
	return true, nil
}

// Charge 无条件调整钱包：delta > 0 扣费、< 0 退还。先动付款钱包，成功后再
// 按快照调整成员用量（用量调整失败只记日志，钱包以实际扣款为准）。
func (c WalletCharge) Charge(delta int) error {
	if delta == 0 {
		return nil
	}
	c = c.normalized()
	var err error
	if delta > 0 {
		err = decreaseWalletQuota(c.PayerId, delta, false)
	} else {
		err = increaseWalletQuota(c.PayerId, -delta, false)
	}
	if err != nil {
		return err
	}
	if c.IsMember() {
		if _, usageErr := adjustWalletMemberUsage(c, int64(delta), false); usageErr != nil {
			common.SysError(fmt.Sprintf("failed to adjust shared wallet usage: member=%d owner=%d delta=%d err=%v", c.UserId, c.PayerId, delta, usageErr))
		}
	}
	return nil
}

// ReserveWalletQuota 以当前绑定关系预扣（见 WalletCharge.Reserve）。
func ReserveWalletQuota(userId int, quota int) (bool, error) {
	return NewWalletCharge(userId).Reserve(quota)
}

// ChargeWalletQuota 无条件调整钱包。payerId 是提交时记下的付费方快照，
// 为 0 时按当前关系解析；周期按当前时间计。
func ChargeWalletQuota(userId int, payerId int, delta int) error {
	return WalletCharge{UserId: userId, PayerId: payerId}.Charge(delta)
}

// CheckWalletSpend 检查 userId 能否花 amount：付款钱包余额足够，成员还在上限内。
// 只检查不扣费，返回本次扣费应使用的快照。用于先查后扣的旧计费路径。
func CheckWalletSpend(userId int, amount int) (WalletCharge, error) {
	c := NewWalletCharge(userId)
	balance, err := getWalletQuota(c.PayerId, false)
	if err != nil {
		return c, err
	}
	if balance < amount {
		return c, ErrWalletBalanceInsufficient
	}
	if c.IsMember() {
		if err := memberLimitRoom(c, int64(amount)); err != nil {
			return c, err
		}
	}
	return c, nil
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
	var authVersion int64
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
		// 提升认证版本：绑定前读到的旧用户缓存（含旧钱包与余额）不能再回写 Redis
		var err error
		if authVersion, err = IncrementUserAuthVersionWithTx(tx, memberId); err != nil {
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
	publishWalletMemberChange(memberId, authVersion)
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

// publishWalletMemberChange 在绑定/解绑提交后发布新的认证版本并清掉成员的用户缓存，
// 与其他认证敏感变更（删除用户等）的发布方式一致。发布失败只记日志：数据库已是
// 新关系，认证版本栅栏会拒绝旧快照回写，缓存过期后按数据库重新水合。
func publishWalletMemberChange(memberId int, authVersion int64) {
	if err := publishCommittedUserAuthVersion(memberId, authVersion); err != nil {
		common.SysError(fmt.Sprintf("failed to publish auth version after shared wallet change for user %d: %v", memberId, err))
	}
	if err := invalidateUserCache(memberId); err != nil {
		common.SysError(fmt.Sprintf("failed to invalidate user cache after shared wallet change for user %d: %v", memberId, err))
	}
}

// walletLinked 返回 userId 是否是共享钱包主账号（有成员指向它）或成员（它指向主账号）。
// users.wallet_user_id 与 wallet_members 同步维护，只查 users 一张表即可。
func walletLinked(tx *gorm.DB, userId int) (bool, error) {
	var count int64
	err := tx.Unscoped().Model(&User{}).
		Where("wallet_user_id = ? OR (id = ? AND wallet_user_id > 0)", userId, userId).
		Count(&count).Error
	return count > 0, err
}

// UnbindWalletMember 解除成员与主账号的共享钱包关系（仅管理员调用）。余额不退回。
func UnbindWalletMember(memberId int) error {
	var ownerId int
	var authVersion int64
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
		if err := tx.Model(&User{}).Where("id = ?", memberId).Update("wallet_user_id", 0).Error; err != nil {
			return err
		}
		var err error
		authVersion, err = IncrementUserAuthVersionWithTx(tx, memberId)
		return err
	})
	if err != nil {
		return err
	}
	publishWalletMemberChange(memberId, authVersion)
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
			// 新周期的已用额度直接取同时累计的今日 / 本月用量（仍在当前周期内才算）
			start := walletPeriodStart(limits.PeriodType, now)
			var used int64
			switch {
			case limits.PeriodType == WalletPeriodDay && before.DayStart == start:
				used = before.DayUsed
			case limits.PeriodType == WalletPeriodMonth && before.MonthStart == start:
				used = before.MonthUsed
			}
			updates["period_used"] = used
			updates["period_start"] = start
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

// PersonalRemaining 返回成员自己还能用的额度：累计与本期剩余中的较小值。
// 两者都不限时 limited 为 false。成员不能看到主账号钱包余额，所以这里不涉及共享余额。
func (v WalletMemberView) PersonalRemaining() (remaining int64, limited bool) {
	remaining = -1
	for _, r := range []int64{v.TotalRemaining, v.PeriodRemaining} {
		if r < 0 {
			continue
		}
		if remaining < 0 || r < remaining {
			remaining = r
		}
	}
	return remaining, remaining >= 0
}

// WalletBalance 是对外展示的余额。普通账号与主账号是自己的钱包余额；
// 共享钱包成员只有个人剩余额度（Unlimited 时无）与通过共享钱包已用的金额。
type WalletBalance struct {
	Quota     int64
	Member    bool
	Unlimited bool
	Used      int64
}

// WalletBalanceOf 返回 userId 可对外展示的余额，见 WalletBalance。
func WalletBalanceOf(userId int) (WalletBalance, error) {
	if WalletUserId(userId) != userId {
		member, err := GetWalletMember(userId)
		if err != nil {
			return WalletBalance{}, err
		}
		if member != nil {
			remaining, limited := member.PersonalRemaining()
			return WalletBalance{Quota: remaining, Member: true, Unlimited: !limited, Used: member.TotalUsed}, nil
		}
	}
	quota, err := GetUserQuota(userId, false)
	return WalletBalance{Quota: int64(quota)}, err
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
	// Breakdown; InputTokens includes cache reads and writes. Usage recorded
	// before the breakdown existed only counts towards Tokens.
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
}

// walletTokenCounts is one source row's usage, summed into a summary item.
type walletTokenCounts struct {
	Requests, Tokens, Quota                                      int64
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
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
	ids := make([]int, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.UserId)
	}
	usernames, err := walletUsernames(ids)
	if err != nil {
		return nil, err
	}
	sums := map[key]*WalletUsageSummaryItem{}
	add := func(userId int, modelName string, at int64, counts walletTokenCounts) {
		k := key{userId, modelName, time.Unix(at, 0).In(walletLocation).Format(layout)}
		item := sums[k]
		if item == nil {
			item = &WalletUsageSummaryItem{UserId: userId, Username: usernames[userId], ModelName: modelName, Bucket: k.bucket, IsOwner: userId == ownerId}
			sums[k] = item
		}
		item.Requests += counts.Requests
		item.Tokens += counts.Tokens
		item.Quota += counts.Quota
		item.InputTokens += counts.InputTokens
		item.OutputTokens += counts.OutputTokens
		item.CacheReadTokens += counts.CacheReadTokens
		item.CacheWriteTokens += counts.CacheWriteTokens
	}
	for _, m := range members {
		from := max(start, m.CreatedAt)
		if from >= end {
			continue
		}
		// quota_data 按小时起点记账，绑定当小时的汇总行里混有绑定前的消费。
		// 这一小时改按消费日志从绑定时刻起统计，之后的整小时再用 quota_data。
		if m.CreatedAt%3600 != 0 && m.UserId != ownerId {
			hourEnd := m.CreatedAt - m.CreatedAt%3600 + 3600
			logTo := min(end, hourEnd)
			if from < logTo {
				// At most one hour of one member's logs; the breakdown needs each
				// row's other JSON, so it is summed here rather than in SQL.
				var logRows []Log
				if err := LOG_DB.Select("model_name", "prompt_tokens", "completion_tokens", "quota", "other").
					Where("user_id = ? AND type = ? AND created_at >= ? AND created_at < ?", m.UserId, LogTypeConsume, from, logTo).
					Find(&logRows).Error; err != nil {
					return nil, err
				}
				for _, r := range logRows {
					input, output, cacheRead, cacheWrite := LogTokenBreakdown(r.PromptTokens, r.CompletionTokens, r.Other)
					add(m.UserId, r.ModelName, from, walletTokenCounts{
						Requests: 1, Tokens: int64(r.PromptTokens + r.CompletionTokens), Quota: int64(r.Quota),
						InputTokens: input, OutputTokens: output, CacheReadTokens: cacheRead, CacheWriteTokens: cacheWrite,
					})
				}
			}
			from = max(from, hourEnd)
			if from >= end {
				continue
			}
		}
		var rows []struct {
			ModelName        string
			CreatedAt        int64
			Count            int64
			TokenUsed        int64
			Quota            int64
			InputTokens      int64
			OutputTokens     int64
			CacheReadTokens  int64
			CacheWriteTokens int64
		}
		if err := DB.Table("quota_data").
			Select("model_name, created_at, SUM(count) AS count, SUM(token_used) AS token_used, SUM(quota) AS quota, "+
				"SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens, "+
				"SUM(cache_read_tokens) AS cache_read_tokens, SUM(cache_write_tokens) AS cache_write_tokens").
			Where("user_id = ? AND created_at >= ? AND created_at < ?", m.UserId, from, end).
			Group("model_name, created_at").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			add(m.UserId, r.ModelName, r.CreatedAt, walletTokenCounts{
				Requests: r.Count, Tokens: r.TokenUsed, Quota: r.Quota,
				InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens,
			})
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

// walletUsernames 一次查出一批用户的用户名（含已软删除的用户）。
func walletUsernames(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	var users []User
	if err := DB.Unscoped().Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, u := range users {
		names[u.Id] = u.Username
	}
	return names, nil
}
