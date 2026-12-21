package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/directpay"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// 官方微信支付与支付宝直连：钱包充值与套餐购买。
//
// 场景（scene）：
//   - qr：电脑端扫码（微信 Native / 支付宝当面付），返回 code_url，前端画二维码
//   - mobile：手机浏览器（微信 H5 / 支付宝手机网站支付），返回 pay_url，前端跳转
//
// 付款后平台异步通知 /api/payment/{wxpay,alipay}/notify，验签、核对金额后入账；
// 订单号以 SUB 开头的是套餐订单，其余是充值订单。前端轮询
// /api/user/direct-pay/status，订单仍待支付时主动查单，通知丢失也能到账。
// 开关只控制新订单；关闭开关后，已下单的订单仍会正常入账。

// 测试时替换为模拟服务器地址。
var (
	directPayWeChatBaseURL string
	directPayAlipayGateway string
)

const (
	weChatPayMethod  = "wxpay"
	alipayMethod     = "alipay"
	directPaySubject = "钜敖账户充值"

	directPaySceneQR     = "qr"
	directPaySceneMobile = "mobile"
)

func newWeChatPayClient() (*directpay.WeChatPayClient, error) {
	if !setting.WeChatPayConfigured() {
		return nil, errors.New("微信支付未配置")
	}
	return directpay.NewWeChatPayClient(directpay.WeChatPayConfig{
		MchID:        setting.WeChatPayMchID,
		AppID:        setting.WeChatPayAppID,
		CertSerialNo: setting.WeChatPayCertSerialNo,
		PrivateKey:   setting.WeChatPayMerchantPrivateKey,
		PublicKeyID:  setting.WeChatPayPublicKeyID,
		PublicKey:    setting.WeChatPayPublicKey,
		APIv3Key:     setting.WeChatPayAPIv3Key,
		BaseURL:      directPayWeChatBaseURL,
	})
}

func newAlipayClient() (*directpay.AlipayClient, error) {
	if !setting.AlipayConfigured() {
		return nil, errors.New("支付宝未配置")
	}
	return directpay.NewAlipayClient(directpay.AlipayConfig{
		AppID:           setting.AlipayAppID,
		PrivateKey:      setting.AlipayAppPrivateKey,
		AlipayPublicKey: setting.AlipayPublicKey,
		Gateway:         directPayAlipayGateway,
	})
}

// directPayFlags reports which direct channels and scenes are open. All are
// off by default; the mobile scenes also need their channel's main switch.
type directPayFlags struct {
	WeChat, WeChatH5, Alipay, AlipayWap bool
}

func currentDirectPayFlags() directPayFlags {
	if !isPaymentComplianceConfirmed() {
		return directPayFlags{}
	}
	wechat := setting.WeChatPayEnabled && setting.WeChatPayConfigured()
	alipay := setting.AlipayEnabled && setting.AlipayConfigured()
	return directPayFlags{
		WeChat:    wechat,
		WeChatH5:  wechat && setting.WeChatPayH5Enabled,
		Alipay:    alipay,
		AlipayWap: alipay && setting.AlipayWapEnabled,
	}
}

func (f directPayFlags) allows(provider, scene string) bool {
	if provider == model.PaymentProviderWeChatDirect {
		if scene == directPaySceneMobile {
			return f.WeChatH5
		}
		return f.WeChat
	}
	if scene == directPaySceneMobile {
		return f.AlipayWap
	}
	return f.Alipay
}

// appendDirectPayMethods makes sure the wallet offers 微信 / 支付宝 when the
// direct channels are on, even if epay is not configured.
func appendDirectPayMethods(payMethods []map[string]string, flags directPayFlags) []map[string]string {
	has := map[string]bool{}
	for _, method := range payMethods {
		has[method["type"]] = true
	}
	result := append([]map[string]string{}, payMethods...)
	if flags.Alipay && !has[alipayMethod] {
		result = append(result, map[string]string{"name": "支付宝", "icon": "SiAlipay", "type": alipayMethod})
	}
	if flags.WeChat && !has[weChatPayMethod] {
		result = append(result, map[string]string{"name": "微信", "icon": "SiWechat", "type": weChatPayMethod})
	}
	return result
}

func directPayLabel(provider string) string {
	if provider == model.PaymentProviderWeChatDirect {
		return "微信支付"
	}
	return "支付宝"
}

func directPayMethod(provider string) string {
	if provider == model.PaymentProviderWeChatDirect {
		return weChatPayMethod
	}
	return alipayMethod
}

func normalizeDirectPayScene(scene string) string {
	if scene == directPaySceneMobile {
		return directPaySceneMobile
	}
	return directPaySceneQR
}

func directPayFail(c *gin.Context, message string) {
	c.JSON(http.StatusOK, gin.H{"message": "error", "data": message})
}

// ---------------------------------------------------------------------------
// 钱包充值
// ---------------------------------------------------------------------------

type directPayTopUpRequest struct {
	Amount int64  `json:"amount"`
	Scene  string `json:"scene"`
}

func RequestWeChatDirectPay(c *gin.Context) { requestDirectTopUp(c, model.PaymentProviderWeChatDirect) }
func RequestAlipayDirectPay(c *gin.Context) { requestDirectTopUp(c, model.PaymentProviderAlipayDirect) }

func requestDirectTopUp(c *gin.Context, provider string) {
	ctx := c.Request.Context()
	label := directPayLabel(provider)
	var req directPayTopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		directPayFail(c, "参数错误")
		return
	}
	scene := normalizeDirectPayScene(req.Scene)
	if !currentDirectPayFlags().allows(provider, scene) {
		directPayFail(c, label+"未启用")
		return
	}
	if req.Amount < getMinTopup() {
		directPayFail(c, fmt.Sprintf("充值数量不能小于 %d", getMinTopup()))
		return
	}
	userId := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userId, req.Amount) {
		return
	}
	group, err := model.GetUserGroup(userId, true)
	if err != nil {
		directPayFail(c, "获取用户分组失败")
		return
	}
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		directPayFail(c, "充值金额过低")
		return
	}
	fen := directpay.FenFromYuan(payMoney)
	amount := req.Amount
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		amount = decimal.NewFromInt(amount).Div(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart()
	}

	now := time.Now()
	tradeNo := fmt.Sprintf("USR%dNO%s%d", userId, common.GetRandomString(6), now.Unix())
	topUp := &model.TopUp{
		UserId:          userId,
		Amount:          amount,
		Money:           float64(fen) / 100,
		TradeNo:         tradeNo,
		PaymentMethod:   directPayMethod(provider),
		PaymentProvider: provider,
		CreateTime:      now.Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		logger.LogError(ctx, fmt.Sprintf("%s 创建充值订单失败 user_id=%d trade_no=%s error=%q", label, userId, tradeNo, err.Error()))
		directPayFail(c, "创建订单失败")
		return
	}
	payment, err := startDirectPayment(ctx, provider, scene, tradeNo, directPaySubject, userId, fen, now, c.ClientIP())
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("%s 预下单失败 scene=%s user_id=%d trade_no=%s fen=%d error=%q", label, scene, userId, tradeNo, fen, err.Error()))
		_ = model.UpdatePendingTopUpStatus(tradeNo, provider, common.TopUpStatusFailed)
		directPayFail(c, "拉起"+label+"失败，请稍后重试或更换支付方式")
		return
	}
	logger.LogInfo(ctx, fmt.Sprintf("%s 充值订单创建成功 scene=%s user_id=%d trade_no=%s amount=%d fen=%d", label, scene, userId, tradeNo, req.Amount, fen))
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": payment})
}

// ---------------------------------------------------------------------------
// 套餐购买
// ---------------------------------------------------------------------------

type directPaySubscriptionRequest struct {
	PlanId int    `json:"plan_id"`
	Scene  string `json:"scene"`
}

func SubscriptionRequestWeChatDirectPay(c *gin.Context) {
	requestDirectSubscription(c, model.PaymentProviderWeChatDirect)
}

func SubscriptionRequestAlipayDirectPay(c *gin.Context) {
	requestDirectSubscription(c, model.PaymentProviderAlipayDirect)
}

func requestDirectSubscription(c *gin.Context, provider string) {
	ctx := c.Request.Context()
	label := directPayLabel(provider)
	var req directPaySubscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	scene := normalizeDirectPayScene(req.Scene)
	if !currentDirectPayFlags().allows(provider, scene) {
		common.ApiErrorMsg(c, label+"未启用")
		return
	}
	plan, err := model.GetSubscriptionPlanById(req.PlanId)
	if err != nil {
		common.ApiErrorMsg(c, "套餐不存在")
		return
	}
	if !plan.Enabled {
		common.ApiErrorMsg(c, "套餐未启用")
		return
	}
	if plan.PriceAmount < 0.01 {
		common.ApiErrorMsg(c, "套餐金额过低")
		return
	}
	userId := c.GetInt("id")
	if plan.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(userId, plan.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			common.ApiErrorMsg(c, "已达到该套餐购买上限")
			return
		}
	}
	fen := directpay.FenFromYuan(plan.PriceAmount)
	now := time.Now()
	tradeNo := fmt.Sprintf("SUBUSR%dNO%s%d", userId, common.GetRandomString(6), now.Unix())
	order := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           float64(fen) / 100,
		TradeNo:         tradeNo,
		PaymentMethod:   directPayMethod(provider),
		PaymentProvider: provider,
		CreateTime:      now.Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := order.Insert(); err != nil {
		common.ApiErrorMsg(c, "创建订单失败")
		return
	}
	payment, err := startDirectPayment(ctx, provider, scene, tradeNo, "钜敖套餐："+plan.Title, userId, fen, now, c.ClientIP())
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("%s 套餐预下单失败 scene=%s user_id=%d trade_no=%s plan_id=%d error=%q", label, scene, userId, tradeNo, plan.Id, err.Error()))
		_ = model.ExpireSubscriptionOrder(tradeNo, provider)
		common.ApiErrorMsg(c, "拉起"+label+"失败，请稍后重试或更换支付方式")
		return
	}
	logger.LogInfo(ctx, fmt.Sprintf("%s 套餐订单创建成功 scene=%s user_id=%d trade_no=%s plan_id=%d fen=%d", label, scene, userId, tradeNo, plan.Id, fen))
	common.ApiSuccess(c, payment)
}

// ---------------------------------------------------------------------------
// 下单
// ---------------------------------------------------------------------------

// startDirectPayment places the order with the provider. QR scenes return
// code_url; mobile scenes return pay_url for the browser to open. After a
// mobile payment the browser comes back to the wallet with direct_trade_no so
// the page can confirm the order.
//
// 商品描述末尾附上付款用户名，微信 attach 写 uid 与用户名，便于在支付平台后台
// 直接看出是谁付的款（商品描述付款人自己的账单里也能看到）。
func startDirectPayment(ctx context.Context, provider, scene, tradeNo, subject string, userId int, fen int64, createdAt time.Time, clientIP string) (gin.H, error) {
	attach := fmt.Sprintf("uid=%d", userId)
	if username, err := model.GetUsernameById(userId, false); err == nil && username != "" {
		subject += "-" + username
		attach += ";user=" + username
	}
	expireAt := createdAt.Add(setting.DirectPayOrderMinutes * time.Minute)
	callback := strings.TrimRight(service.GetCallbackAddress(), "/")
	returnURL := paymentReturnPath("/wallet?direct_trade_no=" + url.QueryEscape(tradeNo))
	result := gin.H{
		"trade_no":       tradeNo,
		"money":          directpay.YuanString(fen),
		"expire_at":      expireAt.Unix(),
		"payment_method": directPayMethod(provider),
		"scene":          scene,
	}

	if provider == model.PaymentProviderWeChatDirect {
		client, err := newWeChatPayClient()
		if err != nil {
			return nil, err
		}
		order := directpay.NativeOrder{
			OutTradeNo:  tradeNo,
			Description: subject,
			Attach:      attach,
			AmountFen:   fen,
			NotifyURL:   callback + "/api/payment/wxpay/notify",
			ExpireAt:    expireAt,
		}
		if scene == directPaySceneMobile {
			h5URL, err := client.H5Prepay(ctx, order, clientIP)
			if err != nil {
				return nil, err
			}
			result["pay_url"] = h5URL + "&redirect_url=" + url.QueryEscape(returnURL)
			return result, nil
		}
		codeURL, err := client.NativePrepay(ctx, order)
		if err != nil {
			return nil, err
		}
		result["code_url"] = codeURL
		return result, nil
	}

	client, err := newAlipayClient()
	if err != nil {
		return nil, err
	}
	order := directpay.AlipayOrder{
		OutTradeNo:  tradeNo,
		Subject:     subject,
		TotalAmount: directpay.YuanString(fen),
		NotifyURL:   callback + "/api/payment/alipay/notify",
		Timeout:     setting.DirectPayOrderMinutes * time.Minute,
	}
	if scene == directPaySceneMobile {
		payURL, err := client.WapPayURL(order, returnURL, paymentReturnPath("/wallet"))
		if err != nil {
			return nil, err
		}
		result["pay_url"] = payURL
		return result, nil
	}
	codeURL, err := client.Precreate(ctx, order)
	if err != nil {
		return nil, err
	}
	result["code_url"] = codeURL
	return result, nil
}

// ---------------------------------------------------------------------------
// 订单状态与入账
// ---------------------------------------------------------------------------

func isSubscriptionTradeNo(tradeNo string) bool {
	return strings.HasPrefix(tradeNo, "SUB")
}

func isDirectPayProvider(provider string) bool {
	return provider == model.PaymentProviderWeChatDirect || provider == model.PaymentProviderAlipayDirect
}

// directPayOrderView is the part of a top-up or subscription order the
// status endpoint needs.
type directPayOrderView struct {
	TradeNo    string
	Provider   string
	Status     string
	CreateTime int64
}

func loadUserDirectPayOrder(userId int, tradeNo string) (*directPayOrderView, error) {
	if isSubscriptionTradeNo(tradeNo) {
		order, err := model.GetUserSubscriptionOrderByTradeNo(userId, tradeNo)
		if err != nil {
			return nil, err
		}
		return &directPayOrderView{order.TradeNo, order.PaymentProvider, order.Status, order.CreateTime}, nil
	}
	topUp, err := model.GetUserTopUpByTradeNo(userId, tradeNo)
	if err != nil {
		return nil, err
	}
	return &directPayOrderView{topUp.TradeNo, topUp.PaymentProvider, topUp.Status, topUp.CreateTime}, nil
}

// GetDirectPayOrderStatus returns a top-up or subscription order's status for
// the paying user. While the order is pending it asks the provider directly,
// so a lost notification does not leave the payment uncredited.
func GetDirectPayOrderStatus(c *gin.Context) {
	userId := c.GetInt("id")
	tradeNo := strings.TrimSpace(c.Query("trade_no"))
	order, err := loadUserDirectPayOrder(userId, tradeNo)
	if err != nil {
		common.ApiErrorMsg(c, "订单不存在")
		return
	}
	if order.Status == common.TopUpStatusPending && isDirectPayProvider(order.Provider) {
		settleDirectPayByQuery(c.Request.Context(), order, c.ClientIP())
		if refreshed, err := loadUserDirectPayOrder(userId, tradeNo); err == nil {
			order = refreshed
		}
	}
	common.ApiSuccess(c, gin.H{"trade_no": order.TradeNo, "status": order.Status, "kind": map[bool]string{true: "subscription", false: "topup"}[isSubscriptionTradeNo(tradeNo)]})
}

// settleDirectPayByQuery credits a paid order or expires an unpaid one past
// its deadline. Errors are logged; the caller reports the stored status.
func settleDirectPayByQuery(ctx context.Context, order *directPayOrderView, callerIp string) {
	expired := time.Now().Unix() > order.CreateTime+int64(setting.DirectPayOrderMinutes*60)+60
	var paidFen int64
	var providerTradeNo string
	paid, closed := false, false

	if order.Provider == model.PaymentProviderWeChatDirect {
		client, err := newWeChatPayClient()
		if err != nil {
			return
		}
		tx, err := client.QueryOrder(ctx, order.TradeNo)
		if err != nil {
			logger.LogWarn(ctx, fmt.Sprintf("微信支付查单失败 trade_no=%s error=%q", order.TradeNo, err.Error()))
			return
		}
		switch tx.TradeState {
		case "SUCCESS":
			paid, paidFen, providerTradeNo = true, tx.Amount.Total, tx.TransactionID
		case "CLOSED", "REVOKED", "PAYERROR":
			closed = true
		}
	} else {
		client, err := newAlipayClient()
		if err != nil {
			return
		}
		trade, err := client.Query(ctx, order.TradeNo)
		if err != nil {
			logger.LogWarn(ctx, fmt.Sprintf("支付宝查单失败 trade_no=%s error=%q", order.TradeNo, err.Error()))
			return
		}
		switch trade.TradeStatus {
		case "TRADE_SUCCESS", "TRADE_FINISHED":
			fen, err := directpay.FenFromYuanString(trade.TotalAmount)
			if err != nil {
				logger.LogError(ctx, fmt.Sprintf("支付宝查单金额异常 trade_no=%s total_amount=%q", order.TradeNo, trade.TotalAmount))
				return
			}
			paid, paidFen, providerTradeNo = true, fen, trade.TradeNo
		case "TRADE_CLOSED":
			closed = true
		}
	}

	if paid {
		completeDirectPay(ctx, order.TradeNo, order.Provider, paidFen, providerTradeNo, callerIp)
		return
	}
	if !closed && !expired {
		return
	}
	if isSubscriptionTradeNo(order.TradeNo) {
		_ = model.ExpireSubscriptionOrder(order.TradeNo, order.Provider)
	} else {
		_ = model.UpdatePendingTopUpStatus(order.TradeNo, order.Provider, common.TopUpStatusExpired)
	}
}

// completeDirectPay credits a top-up or activates a subscription confirmed as
// paid. It returns false only when the failure is worth a provider retry.
func completeDirectPay(ctx context.Context, tradeNo, provider string, paidFen int64, providerTradeNo, callerIp string) bool {
	LockOrder(tradeNo)
	defer UnlockOrder(tradeNo)
	var alreadyDone bool
	var err error
	if isSubscriptionTradeNo(tradeNo) {
		alreadyDone, err = model.RechargeDirectSubscription(tradeNo, provider, paidFen, providerTradeNo)
	} else {
		alreadyDone, err = model.RechargeDirectPay(tradeNo, provider, paidFen, providerTradeNo, callerIp)
	}
	switch {
	case err == nil && alreadyDone:
		logger.LogInfo(ctx, fmt.Sprintf("直连支付重复确认，已忽略 provider=%s trade_no=%s", provider, tradeNo))
	case err == nil:
		logger.LogInfo(ctx, fmt.Sprintf("直连支付到账 provider=%s trade_no=%s provider_trade_no=%s paid_fen=%d", provider, tradeNo, providerTradeNo, paidFen))
	case errors.Is(err, model.ErrTopUpNotFound), errors.Is(err, model.ErrSubscriptionOrderNotFound),
		errors.Is(err, model.ErrPaymentMethodMismatch), errors.Is(err, model.ErrTopUpStatusInvalid),
		errors.Is(err, model.ErrSubscriptionOrderStatusInvalid), errors.Is(err, model.ErrPaymentAmountMismatch):
		// 业务上无法入账的通知：记录后应答成功，避免平台无限重发；需人工处理。
		logger.LogError(ctx, fmt.Sprintf("直连支付通知无法入账，需人工核对 provider=%s trade_no=%s provider_trade_no=%s paid_fen=%d error=%q",
			provider, tradeNo, providerTradeNo, paidFen, err.Error()))
	default:
		logger.LogError(ctx, fmt.Sprintf("直连支付入账失败，等待平台重发 provider=%s trade_no=%s error=%q", provider, tradeNo, err.Error()))
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// 异步通知
// ---------------------------------------------------------------------------

// WeChatPayNotify handles WeChat Pay APIv3 payment notifications (Native and
// H5). Success is HTTP 200 with no body; verification failures return 4xx so
// WeChat retries.
func WeChatPayNotify(c *gin.Context) {
	ctx := c.Request.Context()
	client, err := newWeChatPayClient()
	if err != nil {
		logger.LogWarn(ctx, "微信支付通知被拒绝：未配置 client_ip="+c.ClientIP())
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "FAIL", "message": "未配置"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "读取失败"})
		return
	}
	tx, err := client.ParseNotify(c.Request.Header, body)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("微信支付通知验签失败 client_ip=%s error=%q", c.ClientIP(), err.Error()))
		c.JSON(http.StatusUnauthorized, gin.H{"code": "FAIL", "message": "验签失败"})
		return
	}
	if tx.MchID != client.MchID() || tx.AppID != client.AppID() {
		logger.LogError(ctx, fmt.Sprintf("微信支付通知商户不匹配 trade_no=%s mchid=%s appid=%s", tx.OutTradeNo, tx.MchID, tx.AppID))
		c.Status(http.StatusOK)
		return
	}
	if tx.TradeState != "SUCCESS" {
		logger.LogInfo(ctx, fmt.Sprintf("微信支付通知忽略 trade_no=%s trade_state=%s", tx.OutTradeNo, tx.TradeState))
		c.Status(http.StatusOK)
		return
	}
	if !completeDirectPay(ctx, tx.OutTradeNo, model.PaymentProviderWeChatDirect, tx.Amount.Total, tx.TransactionID, c.ClientIP()) {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "FAIL", "message": "处理失败"})
		return
	}
	c.Status(http.StatusOK)
}

// AlipayNotify handles Alipay asynchronous notifications (当面付 and 手机网站
// 支付); Alipay expects the plain text "success", anything else makes it retry.
func AlipayNotify(c *gin.Context) {
	ctx := c.Request.Context()
	client, err := newAlipayClient()
	if err != nil {
		logger.LogWarn(ctx, "支付宝通知被拒绝：未配置 client_ip="+c.ClientIP())
		c.String(http.StatusOK, "fail")
		return
	}
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusOK, "fail")
		return
	}
	notification, err := client.VerifyNotify(c.Request.PostForm)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("支付宝通知验签失败 client_ip=%s error=%q", c.ClientIP(), err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}
	if notification.TradeStatus != "TRADE_SUCCESS" && notification.TradeStatus != "TRADE_FINISHED" {
		logger.LogInfo(ctx, fmt.Sprintf("支付宝通知忽略 trade_no=%s trade_status=%s", notification.OutTradeNo, notification.TradeStatus))
		c.String(http.StatusOK, "success")
		return
	}
	paidFen, err := directpay.FenFromYuanString(notification.TotalAmount)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("支付宝通知金额异常 trade_no=%s total_amount=%q", notification.OutTradeNo, notification.TotalAmount))
		c.String(http.StatusOK, "success")
		return
	}
	if !completeDirectPay(ctx, notification.OutTradeNo, model.PaymentProviderAlipayDirect, paidFen, notification.TradeNo, c.ClientIP()) {
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}

// CheckDirectPayConfig reports, per channel, whether its switch is on, which
// settings are still empty, whether the saved keys parse, and whether the
// channel is actually in effect (otherwise 微信 / 支付宝 go through epay).
// It does not call the providers.
func CheckDirectPayConfig(c *gin.Context) {
	compliance := isPaymentComplianceConfirmed()
	report := func(enabled bool, missing []string, check func() error) gin.H {
		entry := gin.H{"enabled": enabled, "missing": missing, "ok": false, "effective": false}
		switch {
		case len(missing) > 0:
			entry["message"] = "未填写完整"
		default:
			if err := check(); err != nil {
				entry["message"] = err.Error()
			} else {
				entry["ok"] = true
				entry["message"] = "配置格式正确"
			}
		}
		entry["effective"] = compliance && enabled && entry["ok"] == true
		return entry
	}
	callback := strings.TrimRight(service.GetCallbackAddress(), "/")
	common.ApiSuccess(c, gin.H{
		"wechat":                       report(setting.WeChatPayEnabled, setting.WeChatPayMissingFields(), func() error { _, err := newWeChatPayClient(); return err }),
		"alipay":                       report(setting.AlipayEnabled, setting.AlipayMissingFields(), func() error { _, err := newAlipayClient(); return err }),
		"payment_compliance_confirmed": compliance,
		"notify_urls": gin.H{
			"wechat": callback + "/api/payment/wxpay/notify",
			"alipay": callback + "/api/payment/alipay/notify",
		},
	})
}
