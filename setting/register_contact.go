package setting

import (
	"errors"
	"net/mail"
	"strings"
)

// RegisterContactEmail is shown on the sign-in page while self-service
// registration is closed, telling visitors where to apply for an account.
// Option key: RegisterContactEmail (admin: 基础认证 →「申请注册的邮箱地址」).
var RegisterContactEmail = "juao@juaosc.cn"

var ErrInvalidRegisterContactEmail = errors.New("申请注册的邮箱地址格式不正确，请填写形如 name@example.com 的邮箱")

// NormalizeRegisterContactEmail trims the input and accepts a single plain
// address (no display name, no list) whose domain has at least one dot.
func NormalizeRegisterContactEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	if email == "" || len(email) > 254 || strings.ContainsAny(email, " \t\r\n,;<>\"") {
		return "", ErrInvalidRegisterContactEmail
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" || addr.Address != email {
		return "", ErrInvalidRegisterContactEmail
	}
	at := strings.LastIndex(email, "@")
	local, domain := email[:at], email[at+1:]
	if local == "" || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") ||
		strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", ErrInvalidRegisterContactEmail
	}
	return email, nil
}
