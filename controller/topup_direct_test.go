package controller

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const directTestAPIv3Key = "0123456789abcdefghijABCDEFGHIJ01"

type directTestKey struct {
	private *rsa.PrivateKey
	privPEM string
	pubPEM  string
}

func newDirectTestKey(t *testing.T) directTestKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return directTestKey{
		private: key,
		privPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		pubPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})),
	}
}

func directSign(t *testing.T, key *rsa.PrivateKey, message string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(sig)
}

type directPayEnv struct {
	userId       int
	wxPlatform   directTestKey
	aliKey       directTestKey
	wxTradeState string // what the fake WeChat order query reports
	wxQueryTotal int64
	wxLastOrder  map[string]any // body of the last WeChat prepay request
	aliStatus    string
	aliTotal     string
}

// setupDirectPayEnv: in-memory DB, payment compliance confirmed, both direct
// channels configured, and fake WeChat Pay / Alipay servers.
func setupDirectPayEnv(t *testing.T) *directPayEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	prevDB, prevLogDB, prevRedis, prevSQLite := model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath
	prevTypes := [2]common.DatabaseType{common.MainDatabaseType(), common.LogDatabaseType()}
	common.RedisEnabled = false
	common.SQLitePath = filepath.Join(t.TempDir(), "direct-pay.db")
	require.NoError(t, model.InitDB()) // also initializes dialect-specific column names
	db := model.DB
	model.LOG_DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.Log{}, &model.WalletMember{}, &model.WalletCredit{},
		&model.SubscriptionPlan{}, &model.SubscriptionOrder{}, &model.UserSubscription{}))
	paymentSetting := operation_setting.GetPaymentSetting()
	prevCompliance, prevTerms := paymentSetting.ComplianceConfirmed, paymentSetting.ComplianceTermsVersion
	paymentSetting.ComplianceConfirmed, paymentSetting.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	prevQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000

	env := &directPayEnv{wxPlatform: newDirectTestKey(t), aliKey: newDirectTestKey(t), wxTradeState: "NOTPAY", aliStatus: ""}
	merchant := newDirectTestKey(t)
	app := newDirectTestKey(t)

	wx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqBody, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPost {
			env.wxLastOrder = nil
			_ = common.Unmarshal(reqBody, &env.wxLastOrder)
		}
		var body string
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v3/pay/transactions/native":
			body = `{"code_url":"weixin://wxpay/bizpayurl?pr=test"}`
		case r.Method == http.MethodPost && r.URL.Path == "/v3/pay/transactions/h5":
			body = `{"h5_url":"https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?prepay_id=wxh5"}`
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/"):
			outTradeNo := strings.TrimPrefix(r.URL.Path, "/v3/pay/transactions/out-trade-no/")
			body = fmt.Sprintf(`{"appid":"wxtest","mchid":"1900000001","out_trade_no":"%s","transaction_id":"4200009","trade_state":"%s","amount":{"total":%d,"currency":"CNY"}}`,
				outTradeNo, env.wxTradeState, env.wxQueryTotal)
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		w.Header().Set("Wechatpay-Timestamp", ts)
		w.Header().Set("Wechatpay-Nonce", "n")
		w.Header().Set("Wechatpay-Serial", "PUB_KEY_ID_TEST")
		w.Header().Set("Wechatpay-Signature", directSign(t, env.wxPlatform.private, ts+"\nn\n"+body+"\n"))
		_, _ = w.Write([]byte(body))
	}))
	ali := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		var inner string
		switch r.Form.Get("method") {
		case "alipay.trade.precreate":
			inner = `{"code":"10000","msg":"Success","qr_code":"https://qr.alipay.com/test"}`
		case "alipay.trade.query":
			if env.aliStatus == "" {
				inner = `{"code":"40004","msg":"Business Failed","sub_code":"ACQ.TRADE_NOT_EXIST","sub_msg":"交易不存在"}`
			} else {
				inner = fmt.Sprintf(`{"code":"10000","msg":"Success","trade_no":"2026x","trade_status":"%s","total_amount":"%s"}`, env.aliStatus, env.aliTotal)
			}
		}
		node := strings.ReplaceAll(r.Form.Get("method"), ".", "_") + "_response"
		_, _ = fmt.Fprintf(w, `{"%s":%s,"sign":"%s"}`, node, inner, directSign(t, env.aliKey.private, inner))
	}))

	prevSettings := []any{setting.WeChatPayEnabled, setting.WeChatPayMchID, setting.WeChatPayAppID, setting.WeChatPayCertSerialNo,
		setting.WeChatPayMerchantPrivateKey, setting.WeChatPayPublicKeyID, setting.WeChatPayPublicKey, setting.WeChatPayAPIv3Key,
		setting.AlipayEnabled, setting.AlipayAppID, setting.AlipayAppPrivateKey, setting.AlipayPublicKey}
	setting.WeChatPayEnabled, setting.WeChatPayMchID, setting.WeChatPayAppID, setting.WeChatPayCertSerialNo = true, "1900000001", "wxtest", "MERCHANT-SERIAL"
	setting.WeChatPayMerchantPrivateKey, setting.WeChatPayPublicKeyID, setting.WeChatPayPublicKey, setting.WeChatPayAPIv3Key = merchant.privPEM, "PUB_KEY_ID_TEST", env.wxPlatform.pubPEM, directTestAPIv3Key
	setting.AlipayEnabled, setting.AlipayAppID, setting.AlipayAppPrivateKey, setting.AlipayPublicKey = true, "2021000000000001", app.privPEM, env.aliKey.pubPEM
	prevMobile := [2]bool{setting.WeChatPayH5Enabled, setting.AlipayWapEnabled}
	setting.WeChatPayH5Enabled, setting.AlipayWapEnabled = false, false
	directPayWeChatBaseURL, directPayAlipayGateway = wx.URL, ali.URL+"/gateway.do"

	t.Cleanup(func() {
		wx.Close()
		ali.Close()
		directPayWeChatBaseURL, directPayAlipayGateway = "", ""
		setting.WeChatPayH5Enabled, setting.AlipayWapEnabled = prevMobile[0], prevMobile[1]
		setting.WeChatPayEnabled, setting.WeChatPayMchID, setting.WeChatPayAppID, setting.WeChatPayCertSerialNo = prevSettings[0].(bool), prevSettings[1].(string), prevSettings[2].(string), prevSettings[3].(string)
		setting.WeChatPayMerchantPrivateKey, setting.WeChatPayPublicKeyID, setting.WeChatPayPublicKey, setting.WeChatPayAPIv3Key = prevSettings[4].(string), prevSettings[5].(string), prevSettings[6].(string), prevSettings[7].(string)
		setting.AlipayEnabled, setting.AlipayAppID, setting.AlipayAppPrivateKey, setting.AlipayPublicKey = prevSettings[8].(bool), prevSettings[9].(string), prevSettings[10].(string), prevSettings[11].(string)
		paymentSetting.ComplianceConfirmed, paymentSetting.ComplianceTermsVersion = prevCompliance, prevTerms
		common.QuotaPerUnit = prevQuotaPerUnit
		model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath = prevDB, prevLogDB, prevRedis, prevSQLite
		common.SetDatabaseTypes(prevTypes[0], prevTypes[1])
		_ = sqlDB.Close()
	})

	user := &model.User{Username: "direct-pay-user", Password: "x", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "direct-pay"}
	require.NoError(t, db.Create(user).Error)
	env.userId = user.Id
	return env
}

func directCall(t *testing.T, handler gin.HandlerFunc, method, target string, body string, userId int, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range header {
		c.Request.Header[k] = v
	}
	if c.Request.Header.Get("Content-Type") == "" {
		c.Request.Header.Set("Content-Type", "application/json")
	}
	if userId > 0 {
		c.Set("id", userId)
	}
	handler(c)
	return recorder
}

func directUserQuota(t *testing.T, userId int) int {
	t.Helper()
	var quota int
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", userId).Select("quota").Scan(&quota).Error)
	return quota
}

func createDirectOrder(t *testing.T, env *directPayEnv, handler gin.HandlerFunc, wantCode string) (string, *model.TopUp) {
	t.Helper()
	resp := directCall(t, handler, http.MethodPost, "/pay", `{"amount":2}`, env.userId, nil)
	require.Equal(t, http.StatusOK, resp.Code)
	var out struct {
		Message string `json:"message"`
		Data    struct {
			TradeNo  string `json:"trade_no"`
			CodeURL  string `json:"code_url"`
			ExpireAt int64  `json:"expire_at"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out), resp.Body.String())
	require.Equal(t, "success", out.Message, resp.Body.String())
	assert.Equal(t, wantCode, out.Data.CodeURL)
	assert.Greater(t, out.Data.ExpireAt, time.Now().Unix())
	topUp := model.GetTopUpByTradeNo(out.Data.TradeNo)
	require.NotNil(t, topUp)
	assert.Equal(t, common.TopUpStatusPending, topUp.Status)
	return out.Data.TradeNo, topUp
}

func weChatNotifyRequest(t *testing.T, signer *rsa.PrivateKey, outTradeNo string, totalFen int64) (http.Header, string) {
	t.Helper()
	tx := fmt.Sprintf(`{"appid":"wxtest","mchid":"1900000001","out_trade_no":"%s","transaction_id":"4200009","trade_state":"SUCCESS","amount":{"total":%d,"currency":"CNY"}}`, outTradeNo, totalFen)
	block, err := aes.NewCipher([]byte(directTestAPIv3Key))
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	ciphertext := base64.StdEncoding.EncodeToString(gcm.Seal(nil, []byte("notifynonce1"), []byte(tx), []byte("transaction")))
	body := fmt.Sprintf(`{"id":"EV","event_type":"TRANSACTION.SUCCESS","resource_type":"encrypt-resource","resource":{"algorithm":"AEAD_AES_256_GCM","ciphertext":"%s","associated_data":"transaction","nonce":"notifynonce1","original_type":"transaction"}}`, ciphertext)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	header := http.Header{}
	header.Set("Wechatpay-Timestamp", ts)
	header.Set("Wechatpay-Nonce", "nn")
	header.Set("Wechatpay-Serial", "PUB_KEY_ID_TEST")
	header.Set("Wechatpay-Signature", directSign(t, signer, ts+"\nnn\n"+body+"\n"))
	return header, body
}

func moneyFen(money float64) int64 {
	return int64(money*100 + 0.5)
}

func TestWeChatDirectPayAndNotifyCreditsExactlyOnce(t *testing.T) {
	env := setupDirectPayEnv(t)
	tradeNo, topUp := createDirectOrder(t, env, RequestWeChatDirectPay, "weixin://wxpay/bizpayurl?pr=test")
	assert.Equal(t, model.PaymentProviderWeChatDirect, topUp.PaymentProvider)
	assert.Equal(t, "wxpay", topUp.PaymentMethod)
	// 微信商户平台要能看出是谁充值的
	assert.Equal(t, "钜敖账户充值-direct-pay-user", env.wxLastOrder["description"])
	assert.Equal(t, fmt.Sprintf("uid=%d;user=direct-pay-user", env.userId), env.wxLastOrder["attach"])

	// 伪造签名：拒绝，不入账
	forger := newDirectTestKey(t)
	header, body := weChatNotifyRequest(t, forger.private, tradeNo, moneyFen(topUp.Money))
	resp := directCall(t, WeChatPayNotify, http.MethodPost, "/api/payment/wxpay/notify", body, 0, header)
	assert.Equal(t, http.StatusUnauthorized, resp.Code)
	assert.Zero(t, directUserQuota(t, env.userId))

	// 金额不符：应答 200（停止重发），不入账
	header, body = weChatNotifyRequest(t, env.wxPlatform.private, tradeNo, 1)
	resp = directCall(t, WeChatPayNotify, http.MethodPost, "/api/payment/wxpay/notify", body, 0, header)
	assert.Equal(t, http.StatusOK, resp.Code)
	assert.Zero(t, directUserQuota(t, env.userId))

	// 正确通知：入账；重复通知：不重复入账
	for range 2 {
		header, body = weChatNotifyRequest(t, env.wxPlatform.private, tradeNo, moneyFen(topUp.Money))
		resp = directCall(t, WeChatPayNotify, http.MethodPost, "/api/payment/wxpay/notify", body, 0, header)
		assert.Equal(t, http.StatusOK, resp.Code)
	}
	assert.Equal(t, 2*500000, directUserQuota(t, env.userId))
	assert.Equal(t, common.TopUpStatusSuccess, model.GetTopUpByTradeNo(tradeNo).Status)
}

func TestDirectPayStatusQueriesProviderWhenNotifyIsLost(t *testing.T) {
	env := setupDirectPayEnv(t)
	tradeNo, topUp := createDirectOrder(t, env, RequestWeChatDirectPay, "weixin://wxpay/bizpayurl?pr=test")

	status := func(userId int) (int, string) {
		resp := directCall(t, GetDirectPayOrderStatus, http.MethodGet, "/api/user/direct-pay/status?trade_no="+tradeNo, "", userId, nil)
		var out struct {
			Success bool `json:"success"`
			Data    struct {
				Status string `json:"status"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out))
		if !out.Success {
			return resp.Code, ""
		}
		return resp.Code, out.Data.Status
	}

	_, s := status(env.userId)
	assert.Equal(t, common.TopUpStatusPending, s, "not paid yet")

	_, s = status(env.userId + 99)
	assert.Equal(t, "", s, "another user cannot read the order")

	env.wxTradeState, env.wxQueryTotal = "SUCCESS", moneyFen(topUp.Money)
	_, s = status(env.userId)
	assert.Equal(t, common.TopUpStatusSuccess, s)
	assert.Equal(t, 2*500000, directUserQuota(t, env.userId))
}

func TestAlipayDirectPayAndNotify(t *testing.T) {
	env := setupDirectPayEnv(t)
	tradeNo, topUp := createDirectOrder(t, env, RequestAlipayDirectPay, "https://qr.alipay.com/test")
	assert.Equal(t, model.PaymentProviderAlipayDirect, topUp.PaymentProvider)
	assert.Equal(t, "alipay", topUp.PaymentMethod)

	notify := func(signer *rsa.PrivateKey, total string) string {
		form := url.Values{
			"app_id": {"2021000000000001"}, "out_trade_no": {tradeNo}, "trade_no": {"2026x"},
			"trade_status": {"TRADE_SUCCESS"}, "total_amount": {total}, "charset": {"utf-8"}, "sign_type": {"RSA2"},
		}
		keys := []string{}
		for k := range form {
			if k != "sign_type" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		parts := []string{}
		for _, k := range keys {
			parts = append(parts, k+"="+form.Get(k))
		}
		form.Set("sign", directSign(t, signer, strings.Join(parts, "&")))
		header := http.Header{}
		header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp := directCall(t, AlipayNotify, http.MethodPost, "/api/payment/alipay/notify", form.Encode(), 0, header)
		return resp.Body.String()
	}

	assert.Equal(t, "fail", notify(newDirectTestKey(t).private, fmt.Sprintf("%.2f", topUp.Money)), "forged notification")
	assert.Zero(t, directUserQuota(t, env.userId))

	assert.Equal(t, "success", notify(env.aliKey.private, fmt.Sprintf("%.2f", topUp.Money)))
	assert.Equal(t, "success", notify(env.aliKey.private, fmt.Sprintf("%.2f", topUp.Money)), "duplicate")
	assert.Equal(t, 2*500000, directUserQuota(t, env.userId))
}

func TestTopUpInfoAdvertisesDirectChannels(t *testing.T) {
	setupDirectPayEnv(t)
	resp := directCall(t, GetTopUpInfo, http.MethodGet, "/api/user/topup/info", "", 1, nil)
	var out struct {
		Data struct {
			EnableWeChat bool                `json:"enable_wechat_direct_pay"`
			EnableAlipay bool                `json:"enable_alipay_direct_pay"`
			PayMethods   []map[string]string `json:"pay_methods"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out))
	assert.True(t, out.Data.EnableWeChat)
	assert.True(t, out.Data.EnableAlipay)
	types := map[string]bool{}
	for _, m := range out.Data.PayMethods {
		types[m["type"]] = true
	}
	assert.True(t, types["wxpay"], "WeChat shows up even without epay configured")
	assert.True(t, types["alipay"])

	setting.WeChatPayEnabled = false
	resp = directCall(t, GetTopUpInfo, http.MethodGet, "/api/user/topup/info", "", 1, nil)
	require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out))
	assert.False(t, out.Data.EnableWeChat, "switch off falls back to epay")
}

func TestDirectPayMobileScenesFollowTheirSwitches(t *testing.T) {
	env := setupDirectPayEnv(t)
	payMobile := func(handler gin.HandlerFunc) map[string]any {
		resp := directCall(t, handler, http.MethodPost, "/pay", `{"amount":2,"scene":"mobile"}`, env.userId, nil)
		var out map[string]any
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out))
		return out
	}

	// 手机支付开关默认关闭：拒绝；扫码不受影响
	out := payMobile(RequestWeChatDirectPay)
	assert.Equal(t, "error", out["message"])
	assert.Contains(t, out["data"], "未启用")
	out = payMobile(RequestAlipayDirectPay)
	assert.Equal(t, "error", out["message"])
	createDirectOrder(t, env, RequestWeChatDirectPay, "weixin://wxpay/bizpayurl?pr=test")

	setting.WeChatPayH5Enabled, setting.AlipayWapEnabled = true, true
	out = payMobile(RequestWeChatDirectPay)
	require.Equal(t, "success", out["message"], out)
	data := out["data"].(map[string]any)
	payURL := data["pay_url"].(string)
	assert.True(t, strings.HasPrefix(payURL, "https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?prepay_id=wxh5&redirect_url="), payURL)
	assert.Contains(t, payURL, url.QueryEscape("/wallet?direct_trade_no="))
	assert.Nil(t, data["code_url"])

	out = payMobile(RequestAlipayDirectPay)
	require.Equal(t, "success", out["message"], out)
	parsed, err := url.Parse(out["data"].(map[string]any)["pay_url"].(string))
	require.NoError(t, err)
	assert.Equal(t, "alipay.trade.wap.pay", parsed.Query().Get("method"))
	assert.Contains(t, parsed.Query().Get("return_url"), "/wallet?direct_trade_no=")

	// 总开关关闭时，手机支付即使打开也不可用
	setting.WeChatPayEnabled = false
	out = payMobile(RequestWeChatDirectPay)
	assert.Equal(t, "error", out["message"])
}

func TestSubscriptionDirectPayActivatesPlanOnNotify(t *testing.T) {
	env := setupDirectPayEnv(t)
	plan := &model.SubscriptionPlan{Title: "专业版", PriceAmount: 19.9, Currency: "CNY", DurationUnit: model.SubscriptionDurationMonth,
		DurationValue: 1, Enabled: true, TotalAmount: 1000}
	require.NoError(t, model.DB.Create(plan).Error)

	resp := directCall(t, SubscriptionRequestWeChatDirectPay, http.MethodPost, "/api/subscription/wxpay/pay",
		fmt.Sprintf(`{"plan_id":%d}`, plan.Id), env.userId, nil)
	var out struct {
		Success bool `json:"success"`
		Data    struct {
			TradeNo string `json:"trade_no"`
			CodeURL string `json:"code_url"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out), resp.Body.String())
	require.True(t, out.Success, resp.Body.String())
	assert.True(t, strings.HasPrefix(out.Data.TradeNo, "SUB"))
	assert.Equal(t, "weixin://wxpay/bizpayurl?pr=test", out.Data.CodeURL)
	assert.Equal(t, "钜敖套餐：专业版-direct-pay-user", env.wxLastOrder["description"])
	assert.Equal(t, fmt.Sprintf("uid=%d;user=direct-pay-user", env.userId), env.wxLastOrder["attach"])

	countSubs := func() int64 {
		var n int64
		require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("user_id = ?", env.userId).Count(&n).Error)
		return n
	}
	// 金额不符：不开通
	header, body := weChatNotifyRequest(t, env.wxPlatform.private, out.Data.TradeNo, 1)
	assert.Equal(t, http.StatusOK, directCall(t, WeChatPayNotify, http.MethodPost, "/n", body, 0, header).Code)
	assert.Zero(t, countSubs())

	// 正确金额（19.90 元 = 1990 分）：开通，重复通知不重复开通
	for range 2 {
		header, body = weChatNotifyRequest(t, env.wxPlatform.private, out.Data.TradeNo, 1990)
		assert.Equal(t, http.StatusOK, directCall(t, WeChatPayNotify, http.MethodPost, "/n", body, 0, header).Code)
	}
	assert.EqualValues(t, 1, countSubs())

	resp = directCall(t, GetDirectPayOrderStatus, http.MethodGet, "/api/user/direct-pay/status?trade_no="+out.Data.TradeNo, "", env.userId, nil)
	assert.Contains(t, resp.Body.String(), `"status":"success"`)
	assert.Contains(t, resp.Body.String(), `"kind":"subscription"`)
}

func TestDirectPaySwitchesAreOffByDefault(t *testing.T) {
	setupDirectPayEnv(t)
	setting.WeChatPayEnabled, setting.AlipayEnabled = false, false
	resp := directCall(t, GetTopUpInfo, http.MethodGet, "/api/user/topup/info", "", 1, nil)
	var out struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out))
	for _, key := range []string{"enable_wechat_direct_pay", "enable_wechat_direct_h5", "enable_alipay_direct_pay", "enable_alipay_direct_wap"} {
		assert.Equal(t, false, out.Data[key], key)
	}
	resp = directCall(t, RequestWeChatDirectPay, http.MethodPost, "/pay", `{"amount":2}`, 1, nil)
	assert.Contains(t, resp.Body.String(), "未启用")
}

func TestCheckDirectPayConfigReportsStatusAndMissingFields(t *testing.T) {
	setupDirectPayEnv(t)
	type channel struct {
		OK        bool     `json:"ok"`
		Enabled   bool     `json:"enabled"`
		Effective bool     `json:"effective"`
		Missing   []string `json:"missing"`
	}
	read := func() (channel, channel) {
		resp := directCall(t, CheckDirectPayConfig, http.MethodGet, "/api/option/direct-pay/check", "", 1, nil)
		var out struct {
			Data struct {
				WeChat channel `json:"wechat"`
				Alipay channel `json:"alipay"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &out), resp.Body.String())
		return out.Data.WeChat, out.Data.Alipay
	}

	wechat, alipay := read()
	assert.True(t, wechat.Effective)
	assert.Empty(t, wechat.Missing)
	assert.True(t, alipay.Effective)

	// 开关开着但缺字段：不生效，并列出缺少的字段
	setting.WeChatPayMerchantPrivateKey, setting.WeChatPayAPIv3Key = "", ""
	setting.AlipayAppID = ""
	wechat, alipay = read()
	assert.True(t, wechat.Enabled)
	assert.False(t, wechat.Effective)
	assert.Equal(t, []string{"商户 API 证书私钥", "APIv3 密钥"}, wechat.Missing)
	assert.False(t, alipay.Effective)
	assert.Equal(t, []string{"应用 AppID"}, alipay.Missing)

	// 开关关闭：不生效（走易支付）
	setting.AlipayEnabled = false
	_, alipay = read()
	assert.False(t, alipay.Enabled)
	assert.False(t, alipay.Effective)
}
