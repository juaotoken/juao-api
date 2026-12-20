package setting

import (
	"errors"
	"net/url"
	"strings"
)

// DefaultCreativeCenterURL is the 钜敖创意中心 site linked from the sidebar and
// the header navigation until an administrator sets another address.
const DefaultCreativeCenterURL = "https://creative.juaotoken.com"

// CreativeCenterURL is the address the 「创意中心」 entries open in a new tab.
// Empty hides the entries. Option key: CreativeCenterURL (admin: 系统信息 →
// 「创意中心 URL」).
var CreativeCenterURL = DefaultCreativeCenterURL

const maxCreativeCenterURLLength = 2048

var ErrInvalidCreativeCenterURL = errors.New("创意中心 URL 格式不正确，请填写以 http:// 或 https:// 开头的完整地址，留空则不显示创意中心入口")

// NormalizeCreativeCenterURL trims the input and a trailing slash. Empty is
// allowed (the entries are hidden); otherwise it must be an absolute http(s)
// URL with a host and no credentials.
func NormalizeCreativeCenterURL(raw string) (string, error) {
	value := strings.TrimRight(strings.TrimSpace(raw), "/")
	if value == "" {
		return "", nil
	}
	if len(value) > maxCreativeCenterURLLength {
		return "", ErrInvalidCreativeCenterURL
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return "", ErrInvalidCreativeCenterURL
	}
	return value, nil
}
