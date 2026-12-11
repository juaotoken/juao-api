package middleware

import (
	"errors"
	"strings"
)

// bearerTokenHeaderError 表示 Authorization 头存在但不是严格 `Bearer <token>`。
//
// 2026-12-11 对 DeepSeek 官方实测（api.deepseek.com）：裸 Key、小写 bearer、
// `Bearer` 后双空格一律 401（"auth header format should be Bearer sk-..."），
// 只有首字母大写 + 单个空格 + 非空 token 才放行。江苏移动入库 V6.0
// SEC-014/SEC-201 要求同一口径，故 /v1 中继入口按此收紧。
var bearerTokenHeaderError = errors.New("authorization header must be in the form 'Bearer <token>'")

// strictBearerToken 从 Authorization 头中取出严格 Bearer 形式的 token。
//
// 与控制台会话用的 authorizationToken（允许裸 token）不同：这里任何偏离
// 严格格式的写法都判为格式错误，调用方应回 401，而不是把裸 Key 当凭证用。
// 头为空时返回空串且无错误，由调用方决定是否退回协议自带凭证。
func strictBearerToken(header string) (string, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", nil
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", bearerTokenHeaderError
	}
	token := header[len(prefix):]
	// 双空格、制表符、空 token 都不符合官方口径：token 必须是单个非空白串。
	if token == "" || strings.TrimSpace(token) != token || strings.ContainsAny(token, " \t") {
		return "", bearerTokenHeaderError
	}
	return token, nil
}
