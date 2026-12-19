package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// 官方微信支付与支付宝直连，不经易支付。同一个商户账号的扫码与手机支付共用
// 一个渠道标识（异步通知与查单接口相同）。
const (
	PaymentProviderWeChatDirect = "wechat_direct"
	PaymentProviderAlipayDirect = "alipay_direct"
)

// ErrPaymentAmountMismatch 表示支付平台确认的实付金额与订单金额不一致。
var ErrPaymentAmountMismatch = errors.New("paid amount does not match the order")

// topUpMoneyFen 把订单金额（元，两位小数）换算成分。
func topUpMoneyFen(money float64) int64 {
	return decimal.NewFromFloat(money).Mul(decimal.NewFromInt(100)).Round(0).IntPart()
}

// GetUserTopUpByTradeNo 读取属于该用户的充值订单。
func GetUserTopUpByTradeNo(userId int, tradeNo string) (*TopUp, error) {
	topUp := &TopUp{}
	err := DB.Where("trade_no = ? AND user_id = ?", tradeNo, userId).First(topUp).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTopUpNotFound
	}
	if err != nil {
		return nil, err
	}
	return topUp, nil
}

// RechargeDirectPay 在支付平台确认付款后入账（异步通知与主动查单共用）。
// paidFen 是平台确认的实付金额（分），必须与订单金额一致才入账。
// alreadyDone=true 表示订单此前已完成，本次为重复通知或重复查单。
// 正确性由数据库行锁 + 事务内状态校验保证，多实例下同样安全。
func RechargeDirectPay(tradeNo string, provider string, paidFen int64, providerTradeNo string, callerIp string) (alreadyDone bool, err error) {
	if tradeNo == "" {
		return false, errors.New("未提供支付单号")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var quotaToAdd int
	topUp := &TopUp{}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if topUp.PaymentProvider != provider {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			alreadyDone = true
			return nil
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}
		if paidFen != topUpMoneyFen(topUp.Money) {
			return ErrPaymentAmountMismatch
		}
		var quotaErr error
		quotaToAdd, quotaErr = common.WalletQuotaFromDecimalStrict(
			decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
		)
		if quotaErr != nil || quotaToAdd <= 0 {
			return ErrInvalidTopUpQuota
		}
		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}
		return creditTopUpQuota(tx, topUp.UserId, quotaToAdd, nil, provider)
	})
	if err != nil {
		if errors.Is(err, ErrPaymentAmountMismatch) {
			common.SysError(fmt.Sprintf("直连支付金额不符，未入账 provider=%s trade_no=%s provider_trade_no=%s paid_fen=%d order_money=%.2f",
				provider, tradeNo, providerTradeNo, paidFen, topUp.Money))
		} else if !errors.Is(err, ErrTopUpNotFound) && !errors.Is(err, ErrPaymentMethodMismatch) && !errors.Is(err, ErrTopUpStatusInvalid) {
			common.SysError(fmt.Sprintf("直连支付入账失败 provider=%s trade_no=%s error=%v", provider, tradeNo, err))
		}
		return false, err
	}
	if alreadyDone {
		return true, nil
	}
	syncCreditUserQuotaCache(topUp.UserId, quotaToAdd, provider+" topup")
	common.SysLog(fmt.Sprintf("直连支付充值成功 provider=%s trade_no=%s provider_trade_no=%s user_id=%d quota_to_add=%d money=%.2f",
		provider, tradeNo, providerTradeNo, topUp.UserId, quotaToAdd, topUp.Money))
	RecordTopupLog(topUp.UserId, fmt.Sprintf("使用在线充值成功，充值金额: %v，支付金额：%.2f", logger.LogQuota(quotaToAdd), topUp.Money),
		quotaToAdd, callerIp, topUp.PaymentMethod, provider)
	return false, nil
}

// RechargeDirectSubscription 完成直连支付的套餐订单：先核对实付金额，再走通用的
// 套餐订单完成流程（行锁 + 状态校验，重复确认幂等）。
func RechargeDirectSubscription(tradeNo string, provider string, paidFen int64, providerTradeNo string) (alreadyDone bool, err error) {
	order := GetSubscriptionOrderByTradeNo(tradeNo)
	if order == nil {
		return false, ErrSubscriptionOrderNotFound
	}
	if order.PaymentProvider != provider {
		return false, ErrPaymentMethodMismatch
	}
	if order.Status == common.TopUpStatusSuccess {
		return true, nil
	}
	if order.Status != common.TopUpStatusPending {
		return false, ErrSubscriptionOrderStatusInvalid
	}
	if paidFen != topUpMoneyFen(order.Money) {
		common.SysError(fmt.Sprintf("直连支付套餐金额不符，未开通 provider=%s trade_no=%s provider_trade_no=%s paid_fen=%d order_money=%.2f",
			provider, tradeNo, providerTradeNo, paidFen, order.Money))
		return false, ErrPaymentAmountMismatch
	}
	payload := common.GetJsonString(map[string]any{"provider_trade_no": providerTradeNo, "paid_fen": paidFen})
	if err := CompleteSubscriptionOrder(tradeNo, payload, provider, order.PaymentMethod); err != nil {
		return false, err
	}
	return false, nil
}

// GetUserSubscriptionOrderByTradeNo 读取属于该用户的套餐订单。
func GetUserSubscriptionOrderByTradeNo(userId int, tradeNo string) (*SubscriptionOrder, error) {
	order := GetSubscriptionOrderByTradeNo(tradeNo)
	if order == nil || order.UserId != userId {
		return nil, ErrSubscriptionOrderNotFound
	}
	return order, nil
}
