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
)

// DirectPayOrderMinutes 是直连支付订单的有效期（分钟）。
const DirectPayOrderMinutes = 15

type labeledValue struct {
	label string
	value string
}

func missingLabels(fields []labeledValue) []string {
	missing := []string{}
	for _, f := range fields {
		if strings.TrimSpace(f.value) == "" {
			missing = append(missing, f.label)
		}
	}
	return missing
}

// WeChatPayMissingFields lists the WeChat Pay settings that are still empty,
// using the labels shown on the settings page.
func WeChatPayMissingFields() []string {
	return missingLabels([]labeledValue{
		{"商户号", WeChatPayMchID},
		{"AppID", WeChatPayAppID},
		{"商户 API 证书序列号", WeChatPayCertSerialNo},
		{"商户 API 证书私钥", WeChatPayMerchantPrivateKey},
		{"微信支付公钥 ID", WeChatPayPublicKeyID},
		{"微信支付公钥", WeChatPayPublicKey},
		{"APIv3 密钥", WeChatPayAPIv3Key},
	})
}

// AlipayMissingFields lists the Alipay settings that are still empty.
func AlipayMissingFields() []string {
	return missingLabels([]labeledValue{
		{"应用 AppID", AlipayAppID},
		{"应用私钥", AlipayAppPrivateKey},
		{"支付宝公钥", AlipayPublicKey},
	})
}

// WeChatPayConfigured reports whether every WeChat Pay credential is present.
func WeChatPayConfigured() bool { return len(WeChatPayMissingFields()) == 0 }

// AlipayConfigured reports whether every Alipay credential is present.
func AlipayConfigured() bool { return len(AlipayMissingFields()) == 0 }
