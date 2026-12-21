package directpay

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
)

const (
	weChatPayDefaultBaseURL = "https://api.mch.weixin.qq.com"
	weChatAuthSchema        = "WECHATPAY2-SHA256-RSA2048"
	weChatMaxResponseBytes  = 1 << 20
)

// WeChatPayConfig holds the merchant credentials from the WeChat Pay merchant
// platform (账户中心 → API 安全).
type WeChatPayConfig struct {
	MchID        string // 商户号
	AppID        string // 与商户号绑定的服务号/公众号 AppID
	CertSerialNo string // 商户 API 证书序列号
	PrivateKey   string // 商户 API 证书私钥 apiclient_key.pem
	PublicKeyID  string // 微信支付公钥 ID（PUB_KEY_ID_...）
	PublicKey    string // 微信支付公钥
	APIv3Key     string // APIv3 密钥（32 字节）

	BaseURL       string        // 默认 https://api.mch.weixin.qq.com，测试时替换
	HTTPClient    *http.Client  // 默认 15 秒超时
	NotifyMaxSkew time.Duration // 回调时间戳允许偏差，默认 5 分钟
}

// WeChatPayClient signs APIv3 requests with the merchant key and verifies
// responses and notifications with the WeChat Pay public key.
type WeChatPayClient struct {
	cfg        WeChatPayConfig
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	httpClient *http.Client
}

func NewWeChatPayClient(cfg WeChatPayConfig) (*WeChatPayClient, error) {
	cfg.MchID = strings.TrimSpace(cfg.MchID)
	cfg.AppID = strings.TrimSpace(cfg.AppID)
	cfg.CertSerialNo = strings.TrimSpace(cfg.CertSerialNo)
	cfg.PublicKeyID = strings.TrimSpace(cfg.PublicKeyID)
	cfg.APIv3Key = strings.TrimSpace(cfg.APIv3Key)
	if cfg.MchID == "" || cfg.AppID == "" || cfg.CertSerialNo == "" || cfg.PublicKeyID == "" {
		return nil, errors.New("微信支付配置不完整：商户号、AppID、证书序列号、微信支付公钥 ID 均为必填")
	}
	if len(cfg.APIv3Key) != 32 {
		return nil, errors.New("APIv3 密钥应为 32 个字符")
	}
	privateKey, err := ParseRSAPrivateKey(cfg.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("商户 API 证书私钥：%w", err)
	}
	publicKey, err := ParseRSAPublicKey(cfg.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("微信支付公钥：%w", err)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = weChatPayDefaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.NotifyMaxSkew <= 0 {
		cfg.NotifyMaxSkew = 5 * time.Minute
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &WeChatPayClient{cfg: cfg, privateKey: privateKey, publicKey: publicKey, httpClient: httpClient}, nil
}

// NativeOrder is one Native (QR code) payment.
type NativeOrder struct {
	OutTradeNo  string
	Description string // 商品描述，商户平台与付款人账单可见
	Attach      string // 附加数据，查询与支付通知原样返回；可为空
	AmountFen   int64
	NotifyURL   string
	ExpireAt    time.Time
}

// weChatTextMaxBytes 是 description / attach 的长度上限（微信 APIv3：string(127)）。
const weChatTextMaxBytes = 127

// truncateUTF8 把 s 截到不超过 maxBytes 字节，且不切坏多字节字符。
func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// prepayPayload 是 Native / H5 下单共用的请求字段。
func (c *WeChatPayClient) prepayPayload(order NativeOrder) map[string]any {
	payload := map[string]any{
		"appid":        c.cfg.AppID,
		"mchid":        c.cfg.MchID,
		"description":  truncateUTF8(order.Description, weChatTextMaxBytes),
		"out_trade_no": order.OutTradeNo,
		"notify_url":   order.NotifyURL,
		"amount":       map[string]any{"total": order.AmountFen, "currency": "CNY"},
	}
	if order.Attach != "" {
		payload["attach"] = truncateUTF8(order.Attach, weChatTextMaxBytes)
	}
	if !order.ExpireAt.IsZero() {
		payload["time_expire"] = order.ExpireAt.Format(time.RFC3339)
	}
	return payload
}

// WeChatTransaction is the decrypted payment notification / query result.
type WeChatTransaction struct {
	AppID         string `json:"appid"`
	MchID         string `json:"mchid"`
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeState    string `json:"trade_state"` // SUCCESS / NOTPAY / CLOSED / ...
	Amount        struct {
		Total      int64  `json:"total"`
		PayerTotal int64  `json:"payer_total"`
		Currency   string `json:"currency"`
	} `json:"amount"`
}

// MchID / AppID expose the configured identities for notification checks.
func (c *WeChatPayClient) MchID() string { return c.cfg.MchID }
func (c *WeChatPayClient) AppID() string { return c.cfg.AppID }

// NativePrepay creates a Native order and returns its code_url (render as QR).
func (c *WeChatPayClient) NativePrepay(ctx context.Context, order NativeOrder) (string, error) {
	body, err := common.Marshal(c.prepayPayload(order))
	if err != nil {
		return "", err
	}
	respBody, err := c.do(ctx, http.MethodPost, "/v3/pay/transactions/native", body)
	if err != nil {
		return "", err
	}
	var resp struct {
		CodeURL string `json:"code_url"`
	}
	if err := common.Unmarshal(respBody, &resp); err != nil || resp.CodeURL == "" {
		return "", errors.New("微信支付未返回二维码链接")
	}
	return resp.CodeURL, nil
}

// H5Prepay creates an H5 order for mobile browsers (not the WeChat in-app
// browser) and returns h5_url. The merchant must have H5 支付 enabled and the
// site domain registered in the merchant platform.
func (c *WeChatPayClient) H5Prepay(ctx context.Context, order NativeOrder, payerClientIP string) (string, error) {
	payload := c.prepayPayload(order)
	payload["scene_info"] = map[string]any{
		"payer_client_ip": payerClientIP,
		"h5_info":         map[string]any{"type": "Wap"},
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return "", err
	}
	respBody, err := c.do(ctx, http.MethodPost, "/v3/pay/transactions/h5", body)
	if err != nil {
		return "", err
	}
	var resp struct {
		H5URL string `json:"h5_url"`
	}
	if err := common.Unmarshal(respBody, &resp); err != nil || resp.H5URL == "" {
		return "", errors.New("微信支付未返回 H5 支付链接")
	}
	return resp.H5URL, nil
}

// QueryOrder reads the order by our trade number.
func (c *WeChatPayClient) QueryOrder(ctx context.Context, outTradeNo string) (*WeChatTransaction, error) {
	path := "/v3/pay/transactions/out-trade-no/" + url.PathEscape(outTradeNo) + "?mchid=" + url.QueryEscape(c.cfg.MchID)
	respBody, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var tx WeChatTransaction
	if err := common.Unmarshal(respBody, &tx); err != nil {
		return nil, errors.New("微信支付订单查询结果无法解析")
	}
	return &tx, nil
}

// ParseNotify verifies a payment notification (signature by the WeChat Pay
// public key, timestamp within the allowed skew) and decrypts its resource.
func (c *WeChatPayClient) ParseNotify(header http.Header, body []byte) (*WeChatTransaction, error) {
	if err := c.verifySigned(header, body, true); err != nil {
		return nil, err
	}
	var notification struct {
		EventType string `json:"event_type"`
		Resource  struct {
			Algorithm      string `json:"algorithm"`
			Ciphertext     string `json:"ciphertext"`
			AssociatedData string `json:"associated_data"`
			Nonce          string `json:"nonce"`
		} `json:"resource"`
	}
	if err := common.Unmarshal(body, &notification); err != nil {
		return nil, errors.New("微信支付通知格式错误")
	}
	if notification.Resource.Algorithm != "AEAD_AES_256_GCM" {
		return nil, fmt.Errorf("不支持的通知加密算法 %q", notification.Resource.Algorithm)
	}
	plaintext, err := c.decryptResource(notification.Resource.Ciphertext, notification.Resource.Nonce, notification.Resource.AssociatedData)
	if err != nil {
		return nil, err
	}
	var tx WeChatTransaction
	if err := common.Unmarshal(plaintext, &tx); err != nil {
		return nil, errors.New("微信支付通知内容无法解析")
	}
	return &tx, nil
}

func (c *WeChatPayClient) decryptResource(ciphertext, nonce, associatedData string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, errors.New("通知密文格式错误")
	}
	block, err := aes.NewCipher([]byte(c.cfg.APIv3Key))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("通知随机串长度错误")
	}
	plaintext, err := gcm.Open(nil, []byte(nonce), data, []byte(associatedData))
	if err != nil {
		return nil, errors.New("通知解密失败，请检查 APIv3 密钥")
	}
	return plaintext, nil
}

// verifySigned checks Wechatpay-* headers against the body. Notifications
// also get a replay window check.
func (c *WeChatPayClient) verifySigned(header http.Header, body []byte, checkSkew bool) error {
	timestamp := header.Get("Wechatpay-Timestamp")
	nonce := header.Get("Wechatpay-Nonce")
	signature := header.Get("Wechatpay-Signature")
	serial := header.Get("Wechatpay-Serial")
	if timestamp == "" || nonce == "" || signature == "" {
		return errors.New("缺少微信支付签名头")
	}
	if serial != c.cfg.PublicKeyID {
		return fmt.Errorf("微信支付公钥 ID 不匹配（收到 %q）", serial)
	}
	if checkSkew {
		ts, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			return errors.New("微信支付时间戳格式错误")
		}
		if d := time.Since(time.Unix(ts, 0)); d > c.cfg.NotifyMaxSkew || d < -c.cfg.NotifyMaxSkew {
			return errors.New("微信支付通知已过期")
		}
	}
	message := timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	return verifySHA256WithRSA(c.publicKey, message, signature)
}

func (c *WeChatPayClient) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	nonce, err := randomNonce()
	if err != nil {
		return nil, err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	message := method + "\n" + path + "\n" + timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	signature, err := signSHA256WithRSA(c.privateKey, message)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf(`%s mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		weChatAuthSchema, c.cfg.MchID, nonce, signature, timestamp, c.cfg.CertSerialNo))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Wechatpay-Serial", c.cfg.PublicKeyID)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求微信支付失败：%w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, weChatMaxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = common.Unmarshal(respBody, &apiErr)
		return nil, fmt.Errorf("微信支付返回错误 HTTP %d %s：%s", resp.StatusCode, apiErr.Code, apiErr.Message)
	}
	if err := c.verifySigned(resp.Header, respBody, false); err != nil {
		return nil, fmt.Errorf("微信支付响应验签失败：%w", err)
	}
	return respBody, nil
}

func randomNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(buf)), nil
}
