package setting

import "strings"

// 官方微信支付与支付宝直连配置。开关默认全部关闭：关闭时钱包仍走易支付。
//   - WeChatPayEnabled / AlipayEnabled：电脑端扫码（微信 Native / 支付宝当面付）
//   - WeChatPayH5Enabled / AlipayWapEnabled：手机浏览器支付（微信 H5 / 支付宝手机网站支付），
//     需同时打开对应的总开关
//
// 选项键以 Key 结尾的（私钥、公钥、APIv3 密钥）不会出现在 GET /api/option/ 的返回里。
var (
	WeChatPayEnabled            bool
	WeChatPayH5Enabled          bool
	WeChatPayMchID              string
	WeChatPayAppID              string
	WeChatPayCertSerialNo       string
	WeChatPayMerchantPrivateKey string
	WeChatPayPublicKeyID        string
	WeChatPayPublicKey          string
	WeChatPayAPIv3Key           string

	AlipayEnabled       bool
	AlipayWapEnabled    bool
	AlipayAppID         string
	AlipayAppPrivateKey string
	AlipayPublicKey     string
	AlipaySandbox       bool
)

// DirectPayOrderMinutes 是直连支付订单的有效期（分钟）。
const DirectPayOrderMinutes = 15

// WeChatPayConfigured reports whether every WeChat Pay credential is present.
func WeChatPayConfigured() bool {
	return strings.TrimSpace(WeChatPayMchID) != "" &&
		strings.TrimSpace(WeChatPayAppID) != "" &&
		strings.TrimSpace(WeChatPayCertSerialNo) != "" &&
		strings.TrimSpace(WeChatPayMerchantPrivateKey) != "" &&
		strings.TrimSpace(WeChatPayPublicKeyID) != "" &&
		strings.TrimSpace(WeChatPayPublicKey) != "" &&
		strings.TrimSpace(WeChatPayAPIv3Key) != ""
}

// AlipayConfigured reports whether every Alipay credential is present.
func AlipayConfigured() bool {
	return strings.TrimSpace(AlipayAppID) != "" &&
		strings.TrimSpace(AlipayAppPrivateKey) != "" &&
		strings.TrimSpace(AlipayPublicKey) != ""
}
