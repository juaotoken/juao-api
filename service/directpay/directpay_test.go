package directpay

import (
	"context"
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
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Fixtures: throwaway RSA keys standing in for the merchant and the provider.
// ---------------------------------------------------------------------------

type keyPair struct {
	private    *rsa.PrivateKey
	privatePEM string // PKCS#8 PEM, as downloaded from WeChat Pay
	privateB64 string // bare base64 PKCS#8, as shown by Alipay
	publicPEM  string
	publicB64  string
}

func newKeyPair(t *testing.T) keyPair {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return keyPair{
		private:    key,
		privatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		privateB64: base64.StdEncoding.EncodeToString(der),
		publicPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})),
		publicB64:  base64.StdEncoding.EncodeToString(pubDER),
	}
}

func signSHA256(t *testing.T, key *rsa.PrivateKey, message string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(sig)
}

func verifySHA256(key *rsa.PublicKey, message, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(message))
	return rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig)
}

// ---------------------------------------------------------------------------
// WeChat Pay (APIv3, Native)
// ---------------------------------------------------------------------------

const testAPIv3Key = "0123456789abcdefghijABCDEFGHIJ01" // 32 bytes

type wechatFixture struct {
	merchant keyPair
	platform keyPair
	client   *WeChatPayClient
	server   *httptest.Server
	lastAuth string
	lastBody string
}

func signWeChatResponse(t *testing.T, w http.ResponseWriter, platform keyPair, serial string, body string) {
	t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "resp-nonce"
	w.Header().Set("Wechatpay-Timestamp", ts)
	w.Header().Set("Wechatpay-Nonce", nonce)
	w.Header().Set("Wechatpay-Serial", serial)
	w.Header().Set("Wechatpay-Signature", signSHA256(t, platform.private, ts+"\n"+nonce+"\n"+body+"\n"))
}

func newWeChatFixture(t *testing.T, handler func(f *wechatFixture, w http.ResponseWriter, r *http.Request)) *wechatFixture {
	t.Helper()
	f := &wechatFixture{merchant: newKeyPair(t), platform: newKeyPair(t)}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.lastAuth = r.Header.Get("Authorization")
		f.lastBody = string(body)
		handler(f, w, r)
	}))
	t.Cleanup(f.server.Close)
	client, err := NewWeChatPayClient(WeChatPayConfig{
		MchID:         "1900000001",
		AppID:         "wx1234567890",
		CertSerialNo:  "MERCHANT-SERIAL",
		PrivateKey:    f.merchant.privatePEM,
		PublicKeyID:   "PUB_KEY_ID_0001",
		PublicKey:     f.platform.publicPEM,
		APIv3Key:      testAPIv3Key,
		BaseURL:       f.server.URL,
		HTTPClient:    f.server.Client(),
		NotifyMaxSkew: 5 * time.Minute,
	})
	require.NoError(t, err)
	f.client = client
	return f
}

// merchantSignatureValid checks the Authorization header the way WeChat Pay does.
func merchantSignatureValid(t *testing.T, f *wechatFixture, method, path string) bool {
	t.Helper()
	auth := strings.TrimPrefix(f.lastAuth, "WECHATPAY2-SHA256-RSA2048 ")
	fields := map[string]string{}
	for _, part := range strings.Split(auth, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return false
		}
		fields[k] = strings.Trim(v, `"`)
	}
	assert.Equal(t, "1900000001", fields["mchid"])
	assert.Equal(t, "MERCHANT-SERIAL", fields["serial_no"])
	message := method + "\n" + path + "\n" + fields["timestamp"] + "\n" + fields["nonce_str"] + "\n" + f.lastBody + "\n"
	return verifySHA256(&f.merchant.private.PublicKey, message, fields["signature"]) == nil
}

func TestWeChatNativePrepaySignsRequestAndVerifiesResponse(t *testing.T) {
	f := newWeChatFixture(t, func(f *wechatFixture, w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v3/pay/transactions/native", r.URL.Path)
		require.True(t, merchantSignatureValid(t, f, http.MethodPost, "/v3/pay/transactions/native"))
		var req map[string]any
		require.NoError(t, common.Unmarshal([]byte(f.lastBody), &req))
		assert.Equal(t, "wx1234567890", req["appid"])
		assert.Equal(t, "1900000001", req["mchid"])
		assert.Equal(t, "USR1NOabc", req["out_trade_no"])
		assert.Equal(t, "https://example.com/api/payment/wxpay/notify", req["notify_url"])
		assert.EqualValues(t, 1234, req["amount"].(map[string]any)["total"])
		assert.Equal(t, "CNY", req["amount"].(map[string]any)["currency"])
		assert.Equal(t, "钜敖充值-juaoroot", req["description"])
		assert.Equal(t, "uid=1;user=juaoroot", req["attach"])
		body := `{"code_url":"weixin://wxpay/bizpayurl?pr=abc"}`
		signWeChatResponse(t, w, f.platform, "PUB_KEY_ID_0001", body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	})

	codeURL, err := f.client.NativePrepay(context.Background(), NativeOrder{
		OutTradeNo:  "USR1NOabc",
		Description: "钜敖充值-juaoroot",
		Attach:      "uid=1;user=juaoroot",
		AmountFen:   1234,
		NotifyURL:   "https://example.com/api/payment/wxpay/notify",
		ExpireAt:    time.Now().Add(15 * time.Minute),
	})
	require.NoError(t, err)
	assert.Equal(t, "weixin://wxpay/bizpayurl?pr=abc", codeURL)
}

func TestWeChatRejectsResponseNotSignedByWeChatPay(t *testing.T) {
	impostor := newKeyPair(t)
	f := newWeChatFixture(t, func(f *wechatFixture, w http.ResponseWriter, r *http.Request) {
		body := `{"code_url":"weixin://wxpay/bizpayurl?pr=evil"}`
		signWeChatResponse(t, w, impostor, "PUB_KEY_ID_0001", body)
		_, _ = w.Write([]byte(body))
	})
	_, err := f.client.NativePrepay(context.Background(), NativeOrder{OutTradeNo: "x", Description: "d", AmountFen: 1, NotifyURL: "https://e/n", ExpireAt: time.Now().Add(time.Minute)})
	require.Error(t, err)
}

func TestWeChatPrepayErrorCarriesProviderMessage(t *testing.T) {
	f := newWeChatFixture(t, func(f *wechatFixture, w http.ResponseWriter, r *http.Request) {
		body := `{"code":"NO_AUTH","message":"商户号该产品权限未开通"}`
		signWeChatResponse(t, w, f.platform, "PUB_KEY_ID_0001", body)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(body))
	})
	_, err := f.client.NativePrepay(context.Background(), NativeOrder{OutTradeNo: "x", Description: "d", AmountFen: 1, NotifyURL: "https://e/n", ExpireAt: time.Now().Add(time.Minute)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "NO_AUTH")
}

func TestWeChatQueryOrder(t *testing.T) {
	f := newWeChatFixture(t, func(f *wechatFixture, w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/v3/pay/transactions/out-trade-no/USR1NOabc", r.URL.Path)
		require.Equal(t, "1900000001", r.URL.Query().Get("mchid"))
		require.True(t, merchantSignatureValid(t, f, http.MethodGet, "/v3/pay/transactions/out-trade-no/USR1NOabc?mchid=1900000001"))
		body := `{"appid":"wx1234567890","mchid":"1900000001","out_trade_no":"USR1NOabc","transaction_id":"4200001","trade_state":"SUCCESS","amount":{"total":1234,"payer_total":1234,"currency":"CNY"}}`
		signWeChatResponse(t, w, f.platform, "PUB_KEY_ID_0001", body)
		_, _ = w.Write([]byte(body))
	})
	tx, err := f.client.QueryOrder(context.Background(), "USR1NOabc")
	require.NoError(t, err)
	assert.Equal(t, "SUCCESS", tx.TradeState)
	assert.EqualValues(t, 1234, tx.Amount.Total)
	assert.Equal(t, "4200001", tx.TransactionID)
}

func encryptWeChatResource(t *testing.T, key, nonce, aad, plaintext string) string {
	t.Helper()
	block, err := aes.NewCipher([]byte(key))
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(gcm.Seal(nil, []byte(nonce), []byte(plaintext), []byte(aad)))
}

func weChatNotify(t *testing.T, f *wechatFixture, signer keyPair, ts time.Time, transaction string) (http.Header, []byte) {
	t.Helper()
	ciphertext := encryptWeChatResource(t, testAPIv3Key, "resourcenonc", "transaction", transaction)
	body := fmt.Sprintf(`{"id":"EV-1","create_time":"2026-12-19T12:00:00+08:00","resource_type":"encrypt-resource","event_type":"TRANSACTION.SUCCESS","summary":"支付成功","resource":{"original_type":"transaction","algorithm":"AEAD_AES_256_GCM","ciphertext":"%s","associated_data":"transaction","nonce":"resourcenonc"}}`, ciphertext)
	tsStr := strconv.FormatInt(ts.Unix(), 10)
	header := http.Header{}
	header.Set("Wechatpay-Timestamp", tsStr)
	header.Set("Wechatpay-Nonce", "notify-nonce")
	header.Set("Wechatpay-Serial", "PUB_KEY_ID_0001")
	header.Set("Wechatpay-Signature", signSHA256(t, signer.private, tsStr+"\nnotify-nonce\n"+body+"\n"))
	return header, []byte(body)
}

const paidTransaction = `{"appid":"wx1234567890","mchid":"1900000001","out_trade_no":"USR1NOabc","transaction_id":"4200001","trade_state":"SUCCESS","amount":{"total":1234,"payer_total":1234,"currency":"CNY"}}`

func TestWeChatParseNotifyDecryptsVerifiedTransaction(t *testing.T) {
	f := newWeChatFixture(t, func(*wechatFixture, http.ResponseWriter, *http.Request) {})
	header, body := weChatNotify(t, f, f.platform, time.Now(), paidTransaction)

	tx, err := f.client.ParseNotify(header, body)
	require.NoError(t, err)
	assert.Equal(t, "USR1NOabc", tx.OutTradeNo)
	assert.Equal(t, "SUCCESS", tx.TradeState)
	assert.EqualValues(t, 1234, tx.Amount.Total)
	assert.Equal(t, "1900000001", tx.MchID)
}

func TestWeChatParseNotifyRejectsForgedOrStaleOrTampered(t *testing.T) {
	f := newWeChatFixture(t, func(*wechatFixture, http.ResponseWriter, *http.Request) {})

	forger := newKeyPair(t)
	header, body := weChatNotify(t, f, forger, time.Now(), paidTransaction)
	_, err := f.client.ParseNotify(header, body)
	assert.Error(t, err, "signature by a key other than the WeChat Pay public key")

	header, body = weChatNotify(t, f, f.platform, time.Now().Add(-10*time.Minute), paidTransaction)
	_, err = f.client.ParseNotify(header, body)
	assert.Error(t, err, "replayed notification outside the allowed time window")

	header, body = weChatNotify(t, f, f.platform, time.Now(), paidTransaction)
	tampered := []byte(strings.Replace(string(body), `"TRANSACTION.SUCCESS"`, `"TRANSACTION.SUCCESZ"`, 1))
	_, err = f.client.ParseNotify(header, tampered)
	assert.Error(t, err, "body changed after signing")

	header, body = weChatNotify(t, f, f.platform, time.Now(), paidTransaction)
	header.Set("Wechatpay-Signature", "WECHATPAY/SIGNTEST/"+header.Get("Wechatpay-Signature"))
	_, err = f.client.ParseNotify(header, body)
	assert.Error(t, err, "WeChat Pay probe signatures must fail verification")
}

func TestNewWeChatPayClientValidatesConfig(t *testing.T) {
	kp := newKeyPair(t)
	base := WeChatPayConfig{MchID: "1", AppID: "wx", CertSerialNo: "S", PrivateKey: kp.privatePEM, PublicKeyID: "P", PublicKey: kp.publicPEM, APIv3Key: testAPIv3Key}
	_, err := NewWeChatPayClient(base)
	require.NoError(t, err)

	short := base
	short.APIv3Key = "too-short"
	_, err = NewWeChatPayClient(short)
	assert.Error(t, err)

	badKey := base
	badKey.PrivateKey = "not a key"
	_, err = NewWeChatPayClient(badKey)
	assert.Error(t, err)

	missing := base
	missing.AppID = ""
	_, err = NewWeChatPayClient(missing)
	assert.Error(t, err)
}

// ---------------------------------------------------------------------------
// Alipay (当面付 precreate)
// ---------------------------------------------------------------------------

type alipayFixture struct {
	app    keyPair
	alipay keyPair
	client *AlipayClient
	server *httptest.Server
	form   url.Values
}

func alipaySignContent(values url.Values) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		if k == "sign" || k == "sign_type" || values.Get(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+values.Get(k))
	}
	return strings.Join(parts, "&")
}

func newAlipayFixture(t *testing.T, respond func(f *alipayFixture, method string) string) *alipayFixture {
	t.Helper()
	f := &alipayFixture{app: newKeyPair(t), alipay: newKeyPair(t)}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		f.form = r.Form
		// Alipay verifies the app signature over the sorted parameters
		// (sign_type included for requests).
		values := url.Values{}
		for k, v := range r.Form {
			if k != "sign" {
				values[k] = v
			}
		}
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := []string{}
		for _, k := range keys {
			if values.Get(k) != "" {
				parts = append(parts, k+"="+values.Get(k))
			}
		}
		require.NoError(t, verifySHA256(&f.app.private.PublicKey, strings.Join(parts, "&"), r.Form.Get("sign")), "app signature")
		method := r.Form.Get("method")
		inner := respond(f, method)
		node := strings.ReplaceAll(method, ".", "_") + "_response"
		w.Header().Set("Content-Type", "application/json;charset=utf-8")
		_, _ = fmt.Fprintf(w, `{"%s":%s,"sign":"%s"}`, node, inner, signSHA256(t, f.alipay.private, inner))
	}))
	t.Cleanup(f.server.Close)
	client, err := NewAlipayClient(AlipayConfig{
		AppID:           "2021000000000001",
		PrivateKey:      f.app.privateB64,
		AlipayPublicKey: f.alipay.publicB64,
		Gateway:         f.server.URL + "/gateway.do",
		HTTPClient:      f.server.Client(),
	})
	require.NoError(t, err)
	f.client = client
	return f
}

func TestAlipayPrecreateSignsRequestAndVerifiesResponse(t *testing.T) {
	f := newAlipayFixture(t, func(f *alipayFixture, method string) string {
		require.Equal(t, "alipay.trade.precreate", method)
		return `{"code":"10000","msg":"Success","out_trade_no":"USR1NOabc","qr_code":"https://qr.alipay.com/bax0001"}`
	})
	qr, err := f.client.Precreate(context.Background(), AlipayOrder{
		OutTradeNo:  "USR1NOabc",
		Subject:     "钜敖充值",
		TotalAmount: "12.34",
		NotifyURL:   "https://example.com/api/payment/alipay/notify",
		Timeout:     15 * time.Minute,
	})
	require.NoError(t, err)
	assert.Equal(t, "https://qr.alipay.com/bax0001", qr)

	assert.Equal(t, "2021000000000001", f.form.Get("app_id"))
	assert.Equal(t, "RSA2", f.form.Get("sign_type"))
	assert.Equal(t, "https://example.com/api/payment/alipay/notify", f.form.Get("notify_url"))
	var biz map[string]any
	require.NoError(t, common.Unmarshal([]byte(f.form.Get("biz_content")), &biz))
	assert.Equal(t, "USR1NOabc", biz["out_trade_no"])
	assert.Equal(t, "12.34", biz["total_amount"])
	assert.Equal(t, "15m", biz["timeout_express"])
}

func TestAlipayRejectsResponseNotSignedByAlipay(t *testing.T) {
	impostor := newKeyPair(t)
	f := newAlipayFixture(t, func(f *alipayFixture, method string) string {
		return `{"code":"10000","msg":"Success","qr_code":"https://qr.alipay.com/evil"}`
	})
	// Swap the server's signing key after setup.
	f.alipay = impostor
	_, err := f.client.Precreate(context.Background(), AlipayOrder{OutTradeNo: "x", Subject: "s", TotalAmount: "1.00", NotifyURL: "https://e/n", Timeout: time.Minute})
	require.Error(t, err)
}

func TestAlipayBusinessErrorIsReported(t *testing.T) {
	f := newAlipayFixture(t, func(f *alipayFixture, method string) string {
		return `{"code":"40004","msg":"Business Failed","sub_code":"ACQ.ACCESS_FORBIDDEN","sub_msg":"交易未被允许"}`
	})
	_, err := f.client.Precreate(context.Background(), AlipayOrder{OutTradeNo: "x", Subject: "s", TotalAmount: "1.00", NotifyURL: "https://e/n", Timeout: time.Minute})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ACQ.ACCESS_FORBIDDEN")
}

func TestAlipayQuery(t *testing.T) {
	f := newAlipayFixture(t, func(f *alipayFixture, method string) string {
		require.Equal(t, "alipay.trade.query", method)
		return `{"code":"10000","msg":"Success","out_trade_no":"USR1NOabc","trade_no":"2026121922001","trade_status":"TRADE_SUCCESS","total_amount":"12.34"}`
	})
	trade, err := f.client.Query(context.Background(), "USR1NOabc")
	require.NoError(t, err)
	assert.Equal(t, "TRADE_SUCCESS", trade.TradeStatus)
	assert.Equal(t, "12.34", trade.TotalAmount)
}

func TestAlipayQueryTradeNotExistIsNotPaid(t *testing.T) {
	f := newAlipayFixture(t, func(f *alipayFixture, method string) string {
		return `{"code":"40004","msg":"Business Failed","sub_code":"ACQ.TRADE_NOT_EXIST","sub_msg":"交易不存在"}`
	})
	trade, err := f.client.Query(context.Background(), "USR1NOabc")
	require.NoError(t, err, "an order the buyer has not scanned yet is simply unpaid")
	assert.Equal(t, "", trade.TradeStatus)
}

func TestAlipayVerifyNotify(t *testing.T) {
	f := newAlipayFixture(t, func(*alipayFixture, string) string { return `{}` })
	form := url.Values{
		"app_id":       {"2021000000000001"},
		"out_trade_no": {"USR1NOabc"},
		"trade_no":     {"2026121922001"},
		"trade_status": {"TRADE_SUCCESS"},
		"total_amount": {"12.34"},
		"notify_time":  {"2026-12-19 12:00:00"},
		"charset":      {"utf-8"},
		"sign_type":    {"RSA2"},
	}
	form.Set("sign", signSHA256(t, f.alipay.private, alipaySignContent(form)))

	n, err := f.client.VerifyNotify(form)
	require.NoError(t, err)
	assert.Equal(t, "USR1NOabc", n.OutTradeNo)
	assert.Equal(t, "TRADE_SUCCESS", n.TradeStatus)
	assert.Equal(t, "12.34", n.TotalAmount)

	tampered := url.Values{}
	for k, v := range form {
		tampered[k] = v
	}
	tampered.Set("total_amount", "0.01")
	_, err = f.client.VerifyNotify(tampered)
	assert.Error(t, err)

	other := url.Values{}
	for k, v := range form {
		other[k] = v
	}
	other.Set("app_id", "2021999999999999")
	other.Set("sign", signSHA256(t, f.alipay.private, alipaySignContent(other)))
	_, err = f.client.VerifyNotify(other)
	assert.Error(t, err, "notifications for another app are rejected")
}

func TestParseRSAKeysAcceptCommonFormats(t *testing.T) {
	kp := newKeyPair(t)
	pkcs1 := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(kp.private))
	pkcs1PEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(kp.private)}))
	for name, value := range map[string]string{"pkcs8 pem": kp.privatePEM, "pkcs8 base64": kp.privateB64, "pkcs1 base64": pkcs1, "pkcs1 pem": pkcs1PEM, "pem with spaces": "  " + kp.privatePEM + "\n"} {
		key, err := ParseRSAPrivateKey(value)
		require.NoError(t, err, name)
		assert.True(t, key.Equal(kp.private), name)
	}
	for name, value := range map[string]string{"pem": kp.publicPEM, "base64": kp.publicB64} {
		key, err := ParseRSAPublicKey(value)
		require.NoError(t, err, name)
		assert.True(t, key.Equal(&kp.private.PublicKey), name)
	}
	_, err := ParseRSAPrivateKey("garbage")
	assert.Error(t, err)
}

func TestFenFromYuan(t *testing.T) {
	cases := map[float64]int64{12.34: 1234, 0.01: 1, 1: 100, 19.995: 2000, 0.1 + 0.2: 30}
	for yuan, fen := range cases {
		assert.Equal(t, fen, FenFromYuan(yuan), "%v", yuan)
	}
	assert.Equal(t, "12.34", YuanString(1234))
	assert.Equal(t, "0.01", YuanString(1))
	assert.Equal(t, int64(1234), mustFen(t, "12.34"))
	_, err := FenFromYuanString("12.345")
	assert.Error(t, err)
	_, err = FenFromYuanString("-1.00")
	assert.Error(t, err)
}

func mustFen(t *testing.T, s string) int64 {
	t.Helper()
	fen, err := FenFromYuanString(s)
	require.NoError(t, err)
	return fen
}

func TestWeChatH5PrepayReturnsH5URLWithSceneInfo(t *testing.T) {
	f := newWeChatFixture(t, func(f *wechatFixture, w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v3/pay/transactions/h5", r.URL.Path)
		require.True(t, merchantSignatureValid(t, f, http.MethodPost, "/v3/pay/transactions/h5"))
		var req map[string]any
		require.NoError(t, common.Unmarshal([]byte(f.lastBody), &req))
		scene := req["scene_info"].(map[string]any)
		assert.Equal(t, "203.0.113.9", scene["payer_client_ip"])
		assert.Equal(t, "Wap", scene["h5_info"].(map[string]any)["type"])
		assert.Equal(t, "uid=1;user=juaoroot", req["attach"])
		// 微信限 127 字节：超长时截断且不切坏多字节字符
		desc := req["description"].(string)
		assert.LessOrEqual(t, len(desc), 127)
		assert.True(t, utf8.ValidString(desc))
		assert.True(t, strings.HasPrefix(desc, "钜敖账户充值-"))
		body := `{"h5_url":"https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?prepay_id=wx1&package=2"}`
		signWeChatResponse(t, w, f.platform, "PUB_KEY_ID_0001", body)
		_, _ = w.Write([]byte(body))
	})
	h5URL, err := f.client.H5Prepay(context.Background(), NativeOrder{
		OutTradeNo: "USR1NOh5", Description: "钜敖账户充值-" + strings.Repeat("用户", 60), Attach: "uid=1;user=juaoroot", AmountFen: 100,
		NotifyURL: "https://e/n", ExpireAt: time.Now().Add(time.Minute),
	}, "203.0.113.9")
	require.NoError(t, err)
	assert.Equal(t, "https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?prepay_id=wx1&package=2", h5URL)
}

func TestAlipayWapPayURLIsSignedPageRedirect(t *testing.T) {
	f := newAlipayFixture(t, func(*alipayFixture, string) string { return `{}` })
	payURL, err := f.client.WapPayURL(AlipayOrder{
		OutTradeNo: "USR1NOwap", Subject: "钜敖充值", TotalAmount: "12.34",
		NotifyURL: "https://example.com/api/payment/alipay/notify", Timeout: 15 * time.Minute,
	}, "https://example.com/wallet?direct_trade_no=USR1NOwap", "https://example.com/wallet")
	require.NoError(t, err)

	parsed, err := url.Parse(payURL)
	require.NoError(t, err)
	assert.Equal(t, f.server.URL+"/gateway.do", parsed.Scheme+"://"+parsed.Host+parsed.Path)
	q := parsed.Query()
	assert.Equal(t, "alipay.trade.wap.pay", q.Get("method"))
	assert.Equal(t, "https://example.com/wallet?direct_trade_no=USR1NOwap", q.Get("return_url"))
	assert.Equal(t, "https://example.com/api/payment/alipay/notify", q.Get("notify_url"))
	var biz map[string]any
	require.NoError(t, common.Unmarshal([]byte(q.Get("biz_content")), &biz))
	assert.Equal(t, "QUICK_WAP_WAY", biz["product_code"])
	assert.Equal(t, "12.34", biz["total_amount"])
	assert.Equal(t, "https://example.com/wallet", biz["quit_url"])

	// Alipay verifies the app signature over every parameter except sign.
	values := url.Values{}
	for k, v := range q {
		if k != "sign" {
			values[k] = v
		}
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, k+"="+values.Get(k))
	}
	require.NoError(t, verifySHA256(&f.app.private.PublicKey, strings.Join(parts, "&"), q.Get("sign")))
}
