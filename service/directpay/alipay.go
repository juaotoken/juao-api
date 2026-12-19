package directpay

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	AlipayProductionGateway = "https://openapi.alipay.com/gateway.do"
	AlipaySandboxGateway    = "https://openapi-sandbox.dl.alipaydev.com/gateway.do"
	alipayMaxResponseBytes  = 1 << 20
)

var alipayLocation = time.FixedZone("CST", 8*3600)

// AlipayConfig holds an Alipay Open Platform web application's keys
// (公钥模式). The application must have 当面付 signed.
type AlipayConfig struct {
	AppID           string
	PrivateKey      string // 应用私钥
	AlipayPublicKey string // 支付宝公钥（不是应用公钥）
	Gateway         string // 默认正式环境；沙箱用 AlipaySandboxGateway
	HTTPClient      *http.Client
}

type AlipayClient struct {
	cfg        AlipayConfig
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	httpClient *http.Client
}

func NewAlipayClient(cfg AlipayConfig) (*AlipayClient, error) {
	cfg.AppID = strings.TrimSpace(cfg.AppID)
	if cfg.AppID == "" {
		return nil, errors.New("支付宝 AppID 为必填")
	}
	privateKey, err := ParseRSAPrivateKey(cfg.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("支付宝应用私钥：%w", err)
	}
	publicKey, err := ParseRSAPublicKey(cfg.AlipayPublicKey)
	if err != nil {
		return nil, fmt.Errorf("支付宝公钥：%w", err)
	}
	if cfg.Gateway == "" {
		cfg.Gateway = AlipayProductionGateway
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &AlipayClient{cfg: cfg, privateKey: privateKey, publicKey: publicKey, httpClient: httpClient}, nil
}

// AppID exposes the configured application for notification checks.
func (c *AlipayClient) AppID() string { return c.cfg.AppID }

// AlipayOrder is one 当面付 precreate order.
type AlipayOrder struct {
	OutTradeNo  string
	Subject     string
	TotalAmount string // 元，两位小数
	NotifyURL   string
	Timeout     time.Duration
}

// AlipayTrade is a trade query result.
type AlipayTrade struct {
	OutTradeNo  string `json:"out_trade_no"`
	TradeNo     string `json:"trade_no"`
	TradeStatus string `json:"trade_status"` // WAIT_BUYER_PAY / TRADE_SUCCESS / TRADE_FINISHED / TRADE_CLOSED；未扫码时为空
	TotalAmount string `json:"total_amount"`
}

// AlipayNotification is a verified asynchronous notification.
type AlipayNotification struct {
	AppID       string
	OutTradeNo  string
	TradeNo     string
	TradeStatus string
	TotalAmount string
}

type alipayCommon struct {
	Code    string `json:"code"`
	Msg     string `json:"msg"`
	SubCode string `json:"sub_code"`
	SubMsg  string `json:"sub_msg"`
}

// Precreate creates a 当面付 order and returns its qr_code (render as QR).
func (c *AlipayClient) Precreate(ctx context.Context, order AlipayOrder) (string, error) {
	biz := map[string]any{
		"out_trade_no": order.OutTradeNo,
		"total_amount": order.TotalAmount,
		"subject":      order.Subject,
	}
	if order.Timeout > 0 {
		biz["timeout_express"] = fmt.Sprintf("%dm", int(order.Timeout.Minutes()))
	}
	raw, err := c.call(ctx, "alipay.trade.precreate", biz, order.NotifyURL)
	if err != nil {
		return "", err
	}
	var resp struct {
		alipayCommon
		QRCode string `json:"qr_code"`
	}
	if err := common.Unmarshal(raw, &resp); err != nil {
		return "", errors.New("支付宝预下单结果无法解析")
	}
	if resp.Code != "10000" {
		return "", fmt.Errorf("支付宝返回错误 %s %s：%s", resp.Code, resp.SubCode, firstNonEmpty(resp.SubMsg, resp.Msg))
	}
	if resp.QRCode == "" {
		return "", errors.New("支付宝未返回二维码")
	}
	return resp.QRCode, nil
}

// WapPayURL builds the signed 手机网站支付 (alipay.trade.wap.pay) URL. It is a
// page method: the user's browser opens the URL and pays on Alipay's page.
// returnURL is where Alipay sends the browser afterwards; quitURL is used when
// the user abandons payment.
func (c *AlipayClient) WapPayURL(order AlipayOrder, returnURL, quitURL string) (string, error) {
	biz := map[string]any{
		"out_trade_no": order.OutTradeNo,
		"total_amount": order.TotalAmount,
		"subject":      order.Subject,
		"product_code": "QUICK_WAP_WAY",
	}
	if quitURL != "" {
		biz["quit_url"] = quitURL
	}
	if order.Timeout > 0 {
		biz["timeout_express"] = fmt.Sprintf("%dm", int(order.Timeout.Minutes()))
	}
	params, err := c.signedParams("alipay.trade.wap.pay", biz, order.NotifyURL, returnURL)
	if err != nil {
		return "", err
	}
	return c.cfg.Gateway + "?" + params.Encode(), nil
}

// Query reads a trade. A trade the buyer has not scanned yet does not exist
// on Alipay's side; that is reported as an empty status, not an error.
func (c *AlipayClient) Query(ctx context.Context, outTradeNo string) (*AlipayTrade, error) {
	raw, err := c.call(ctx, "alipay.trade.query", map[string]any{"out_trade_no": outTradeNo}, "")
	if err != nil {
		return nil, err
	}
	var resp struct {
		alipayCommon
		AlipayTrade
	}
	if err := common.Unmarshal(raw, &resp); err != nil {
		return nil, errors.New("支付宝查询结果无法解析")
	}
	if resp.Code != "10000" {
		if resp.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return &AlipayTrade{OutTradeNo: outTradeNo}, nil
		}
		return nil, fmt.Errorf("支付宝返回错误 %s %s：%s", resp.Code, resp.SubCode, firstNonEmpty(resp.SubMsg, resp.Msg))
	}
	trade := resp.AlipayTrade
	return &trade, nil
}

// VerifyNotify checks an asynchronous notification's RSA2 signature (over the
// sorted parameters without sign and sign_type) and that it is for this app.
func (c *AlipayClient) VerifyNotify(form url.Values) (*AlipayNotification, error) {
	signature := form.Get("sign")
	if signature == "" {
		return nil, errors.New("缺少支付宝签名")
	}
	keys := make([]string, 0, len(form))
	for k := range form {
		if k == "sign" || k == "sign_type" || form.Get(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+form.Get(k))
	}
	if err := verifySHA256WithRSA(c.publicKey, strings.Join(parts, "&"), signature); err != nil {
		return nil, fmt.Errorf("支付宝通知%w", err)
	}
	if form.Get("app_id") != c.cfg.AppID {
		return nil, fmt.Errorf("支付宝通知的 app_id 不匹配（收到 %q）", form.Get("app_id"))
	}
	return &AlipayNotification{
		AppID:       form.Get("app_id"),
		OutTradeNo:  form.Get("out_trade_no"),
		TradeNo:     form.Get("trade_no"),
		TradeStatus: form.Get("trade_status"),
		TotalAmount: form.Get("total_amount"),
	}, nil
}

// call sends one OpenAPI request and returns the verified response node.
func (c *AlipayClient) call(ctx context.Context, method string, biz map[string]any, notifyURL string) (json.RawMessage, error) {
	params, err := c.signedParams(method, biz, notifyURL, "")
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Gateway, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求支付宝失败：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, alipayMaxResponseBytes))
	if err != nil {
		return nil, err
	}
	// The signature covers the exact bytes of the response node, so keep it raw.
	var envelope map[string]json.RawMessage
	if err := common.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("支付宝响应无法解析（HTTP %d）", resp.StatusCode)
	}
	node := strings.ReplaceAll(method, ".", "_") + "_response"
	raw, ok := envelope[node]
	if !ok {
		if errNode, ok := envelope["error_response"]; ok {
			var apiErr alipayCommon
			_ = common.Unmarshal(errNode, &apiErr)
			return nil, fmt.Errorf("支付宝返回错误 %s %s：%s", apiErr.Code, apiErr.SubCode, firstNonEmpty(apiErr.SubMsg, apiErr.Msg))
		}
		return nil, errors.New("支付宝响应缺少结果节点")
	}
	var sign string
	if err := common.Unmarshal(envelope["sign"], &sign); err != nil || sign == "" {
		return nil, errors.New("支付宝响应缺少签名")
	}
	if err := verifySHA256WithRSA(c.publicKey, string(raw), sign); err != nil {
		return nil, fmt.Errorf("支付宝响应%w", err)
	}
	return raw, nil
}

// signedParams builds the common OpenAPI parameters and the RSA2 signature
// over all of them (sorted, sign excluded).
func (c *AlipayClient) signedParams(method string, biz map[string]any, notifyURL, returnURL string) (url.Values, error) {
	bizContent, err := common.Marshal(biz)
	if err != nil {
		return nil, err
	}
	params := url.Values{
		"app_id":      {c.cfg.AppID},
		"method":      {method},
		"format":      {"JSON"},
		"charset":     {"utf-8"},
		"sign_type":   {"RSA2"},
		"timestamp":   {time.Now().In(alipayLocation).Format("2006-01-02 15:04:05")},
		"version":     {"1.0"},
		"biz_content": {string(bizContent)},
	}
	if notifyURL != "" {
		params.Set("notify_url", notifyURL)
	}
	if returnURL != "" {
		params.Set("return_url", returnURL)
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params.Get(k))
	}
	signature, err := signSHA256WithRSA(c.privateKey, strings.Join(parts, "&"))
	if err != nil {
		return nil, err
	}
	params.Set("sign", signature)
	return params, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
