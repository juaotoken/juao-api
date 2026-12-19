package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// 共享钱包（付费主账号）接口。
// 管理员：绑定 / 解绑 / 调整成员额度（/api/user/:id/wallet）。
// 主账号：查看并调整自己名下成员的额度、消费汇总、充值记录（/api/user/wallet-members）。
// 主账号拿不到成员的令牌、日志明细；汇总不含令牌、渠道、IP 与请求内容。

type walletBindRequest struct {
	OwnerId       int    `json:"owner_id"`
	OwnerUsername string `json:"owner_username"`
	model.WalletMemberLimits
}

func walletErrorMessage(err error) string {
	switch {
	case errors.Is(err, model.ErrWalletBindInvalid):
		return "无法绑定：主账号不能是成员，成员不能已有成员或已绑定其他主账号，上限需为 -1（不限）或非负数，周期只能是不设、每日或每月"
	case errors.Is(err, model.ErrWalletMemberNotFound):
		return "该用户不是共享钱包成员"
	default:
		return err.Error()
	}
}

func walletTargetUser(c *gin.Context) (*model.User, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的用户 ID")
		return nil, false
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorMsg(c, "无权管理该用户")
		return nil, false
	}
	return user, true
}

// AdminGetUserWallet 返回用户的共享钱包状态：作为成员的额度，以及作为主账号的成员数。
func AdminGetUserWallet(c *gin.Context) {
	user, ok := walletTargetUser(c)
	if !ok {
		return
	}
	member, err := model.GetWalletMember(user.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	count, err := model.CountWalletMembers(user.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"member": member, "member_count": count, "company_name": user.CompanyName})
}

// AdminSetUserCompany 设置（或清空）付费主账号代表的公司名称；成员不能设置。
func AdminSetUserCompany(c *gin.Context) {
	user, ok := walletTargetUser(c)
	if !ok {
		return
	}
	var req struct {
		CompanyName string `json:"company_name"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "无效的参数")
		return
	}
	if err := model.SetWalletCompanyName(user.Id, req.CompanyName); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, user.Id, "user.company_name", map[string]any{"user_id": user.Id, "company_name": strings.TrimSpace(req.CompanyName)})
	common.ApiSuccess(c, nil)
}

// AdminBindUserWallet 把 :id 绑定为主账号的成员；成员原有余额转入主账号。
func AdminBindUserWallet(c *gin.Context) {
	member, ok := walletTargetUser(c)
	if !ok {
		return
	}
	var req walletBindRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "无效的参数")
		return
	}
	var owner *model.User
	var err error
	if req.OwnerId > 0 {
		owner, err = model.GetUserById(req.OwnerId, false)
	} else if name := strings.TrimSpace(req.OwnerUsername); name != "" {
		owner = &model.User{}
		err = model.DB.Where("username = ?", name).First(owner).Error
	} else {
		common.ApiErrorMsg(c, "请指定主账号")
		return
	}
	if err != nil {
		common.ApiErrorMsg(c, "主账号不存在")
		return
	}
	if !canManageTargetRole(c.GetInt("role"), owner.Role) {
		common.ApiErrorMsg(c, "无权管理该主账号")
		return
	}
	if err := model.BindWalletMember(member.Id, owner.Id, req.WalletMemberLimits); err != nil {
		common.ApiErrorMsg(c, walletErrorMessage(err))
		return
	}
	recordManageAuditFor(c, member.Id, "user.wallet_bind", map[string]any{
		"member_id": member.Id, "owner_id": owner.Id,
		"total_limit": req.TotalLimit, "period_type": req.PeriodType, "period_limit": req.PeriodLimit,
	})
	common.ApiSuccess(c, nil)
}

// AdminUpdateUserWallet 由管理员调整成员额度。
func AdminUpdateUserWallet(c *gin.Context) {
	member, ok := walletTargetUser(c)
	if !ok {
		return
	}
	var limits model.WalletMemberLimits
	if err := common.DecodeJson(c.Request.Body, &limits); err != nil {
		common.ApiErrorMsg(c, "无效的参数")
		return
	}
	if err := model.UpdateWalletMemberLimits(member.Id, 0, limits); err != nil {
		common.ApiErrorMsg(c, walletErrorMessage(err))
		return
	}
	recordManageAuditFor(c, member.Id, "user.wallet_limits", map[string]any{
		"member_id": member.Id, "total_limit": limits.TotalLimit, "period_type": limits.PeriodType, "period_limit": limits.PeriodLimit,
	})
	common.ApiSuccess(c, nil)
}

// AdminUnbindUserWallet 解除共享钱包关系，余额不退回。
func AdminUnbindUserWallet(c *gin.Context) {
	member, ok := walletTargetUser(c)
	if !ok {
		return
	}
	if err := model.UnbindWalletMember(member.Id); err != nil {
		common.ApiErrorMsg(c, walletErrorMessage(err))
		return
	}
	recordManageAuditFor(c, member.Id, "user.wallet_unbind", map[string]any{"member_id": member.Id})
	common.ApiSuccess(c, nil)
}

// GetWalletMembers 列出当前用户（主账号）名下的成员及额度。
func GetWalletMembers(c *gin.Context) {
	members, err := model.ListWalletMembers(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, members)
}

// UpdateWalletMemberLimitsSelf 主账号调整自己名下成员的额度；不能添加或移除成员。
func UpdateWalletMemberLimitsSelf(c *gin.Context) {
	ownerId := c.GetInt("id")
	memberId, err := strconv.Atoi(c.Param("member_id"))
	if err != nil || memberId <= 0 || ownerId <= 0 {
		common.ApiErrorMsg(c, "无效的成员 ID")
		return
	}
	var limits model.WalletMemberLimits
	if err := common.DecodeJson(c.Request.Body, &limits); err != nil {
		common.ApiErrorMsg(c, "无效的参数")
		return
	}
	if err := model.UpdateWalletMemberLimits(memberId, ownerId, limits); err != nil {
		common.ApiErrorMsg(c, walletErrorMessage(err))
		return
	}
	common.ApiSuccess(c, nil)
}

// GetWalletMemberUsage 返回主账号名下成员的消费汇总（按日或按月、按模型）。
func GetWalletMemberUsage(c *gin.Context) {
	start, _ := strconv.ParseInt(c.Query("start"), 10, 64)
	end, _ := strconv.ParseInt(c.Query("end"), 10, 64)
	memberId, _ := strconv.Atoi(c.Query("member_id"))
	granularity := c.DefaultQuery("granularity", model.WalletPeriodDay)
	if granularity != model.WalletPeriodDay && granularity != model.WalletPeriodMonth {
		common.ApiErrorMsg(c, "granularity 只能是 day 或 month")
		return
	}
	if start <= 0 || end <= start || end-start > model.WalletUsageMaxRangeSeconds {
		common.ApiErrorMsg(c, "时间范围无效，最长 366 天")
		return
	}
	items, err := model.GetWalletMemberUsageSummary(c.GetInt("id"), memberId, start, end, granularity)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, items)
}

// GetWalletMemberCredits 分页返回主账号名下成员充值进共享钱包的记录。
func GetWalletMemberCredits(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	memberId, _ := strconv.Atoi(c.Query("member_id"))
	items, total, err := model.ListWalletMemberCredits(c.GetInt("id"), memberId, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(items)
	common.ApiSuccess(c, pageInfo)
}
