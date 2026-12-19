package dashscopevideo

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
)

// Official Bailian (DashScope) error messages, quoted from
// https://help.aliyun.com/zh/model-studio/error-code.
const (
	msgInternalError    = "An internal error has occured, please try again later or contact service support."
	msgTaskTimeout      = "An internal timeout error has occured during execution, please try again later or contact service support."
	msgThrottling       = "Requests throttling triggered."
	msgInspection       = "Input or output data may contain inappropriate content."
	msgInputInspection  = "Input data may contain inappropriate content."
	msgOutputInspection = "Output data may contain inappropriate content."
	msgIPInfringement   = "Input data is suspected of being involved in IP infringement."
	msgDownloadFailed   = "Failed to download multimodal content."
	msgInvalidParameter = "Required parameter missing or invalid, please check the request parameters."
)

// officialError is an upstream failure restated in Bailian's official
// vocabulary. Upstream gateways (tokease.cn, lm.sls.cn) answer with their own
// codes, Chinese wording, plugin names and stack traces; none of that may
// reach users, who must see what Bailian itself would answer.
type officialError struct {
	Status  int
	Code    string
	Message string
}

var (
	durationRangePattern = regexp.MustCompile(`(\d+)\s*(?:and|-|~|到|至)\s*(\d+)`)
	durationMinPattern   = regexp.MustCompile(`(?:at least|至少|不少于|不能小于|最短)\s*(\d+)`)
)

// newOfficialError classifies an upstream failure. status is the upstream
// HTTP status, or 0 for an asynchronous task failure (a numeric code such as
// "400" then stands in for it). Only numbers are copied from the upstream
// message, never its text.
func newOfficialError(status int, code, message string) officialError {
	code = strings.TrimSpace(code)
	if status == 0 {
		if numeric, err := strconv.Atoi(code); err == nil {
			status = numeric
		}
	}
	text := strings.ToLower(code + " " + message)
	containsAny := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(text, word) {
				return true
			}
		}
		return false
	}

	// 关键词兜底只用于客户请求本身出错的情况：异步失败（0）或 400 / 422。
	// 上游 5xx 带 invalid、download 之类字样是上游自己的故障，不能说成客户参数错误。
	userStatus := status == 0 || status == http.StatusBadRequest || status == http.StatusUnprocessableEntity
	lowerCode := strings.ToLower(code)

	switch {
	case isAccountSideCode(lowerCode):
		// 欠费、key 失效、无权限：是我方渠道账号的问题，不是客户的错。
		return officialError{http.StatusInternalServerError, "InternalError", msgInternalError}
	case containsAny("datainspection", "data_inspection", "inappropriate", "敏感", "违规", "审核", "不合规", "安全检测"):
		switch {
		case containsAny("input or output", "输入或输出"):
		case containsAny("output", "输出", "生成结果"):
			return officialError{http.StatusBadRequest, "DataInspectionFailed", msgOutputInspection}
		case containsAny("input data", "输入", "上传"):
			return officialError{http.StatusBadRequest, "DataInspectionFailed", msgInputInspection}
		}
		return officialError{http.StatusBadRequest, "DataInspectionFailed", msgInspection}
	case containsAny("ipinfringement", "infringement", "侵权", "版权"):
		return officialError{http.StatusBadRequest, "IPInfringementSuspect", msgIPInfringement}
	case userStatus && containsAny("invalidurl", "invalid_image_url", "download", "下载", "无法访问", "image url error"):
		return officialError{http.StatusBadRequest, "InvalidURL", msgDownloadFailed}
	case status == http.StatusTooManyRequests || containsAny("throttl", "rate limit", "限流"):
		return officialError{http.StatusTooManyRequests, "Throttling", msgThrottling}
	case code == "InternalError.Timeout" || containsAny("timeout", "timed out", "超时"):
		return officialError{http.StatusInternalServerError, "InternalError.Timeout", msgTaskTimeout}
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden:
		// The upstream rejected our own account (key, balance, access): the
		// user's request is not at fault.
		return officialError{http.StatusInternalServerError, "InternalError", msgInternalError}
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || strings.HasPrefix(code, "InvalidParameter") ||
		(userStatus && containsAny("invalid", "missing", "required", "参数")):
		return officialError{http.StatusBadRequest, "InvalidParameter", invalidParameterMessage(text)}
	}
	return officialError{http.StatusInternalServerError, "InternalError", msgInternalError}
}

// isAccountSideCode reports upstream codes that blame our own channel account
// (arrears, bad key, access denied) rather than the user's request.
func isAccountSideCode(lowerCode string) bool {
	switch {
	case lowerCode == "arrearage", lowerCode == "invalidapikey", lowerCode == "invalid_api_key",
		strings.HasPrefix(lowerCode, "accessdenied"), lowerCode == "insufficient_user_quota", lowerCode == "insufficient_quota":
		return true
	}
	return false
}

// invalidParameterMessage names the offending parameter in the official
// "Required parameter(xxx) missing or invalid" wording.
func invalidParameterMessage(text string) string {
	switch {
	case strings.Contains(text, "duration") || strings.Contains(text, "时长"):
		if match := durationRangePattern.FindStringSubmatch(text); match != nil {
			return "Required parameter(parameters.duration) missing or invalid, it must be an integer between " + match[1] + " and " + match[2] + "."
		}
		if match := durationMinPattern.FindStringSubmatch(text); match != nil {
			return "Required parameter(parameters.duration) missing or invalid, it must be at least " + match[1] + " seconds."
		}
		return "Required parameter(parameters.duration) missing or invalid, please check the request parameters."
	case strings.Contains(text, "resolution") || strings.Contains(text, "分辨率"):
		return "Required parameter(parameters.resolution) missing or invalid, supported values: " + strings.Join(resolutions, ", ") + "."
	case strings.Contains(text, "prompt") || strings.Contains(text, "提示词"):
		return "Required parameter(input.prompt) missing or invalid, please check the request parameters."
	}
	return msgInvalidParameter
}

// PublicStatus is the HTTP status Bailian answers with for an official code;
// other codes keep fallback.
func PublicStatus(code string, fallback int) int {
	switch {
	case strings.HasPrefix(code, "InvalidParameter"), code == "InvalidURL", code == "DataInspectionFailed", code == "IPInfringementSuspect":
		return http.StatusBadRequest
	case strings.HasPrefix(code, "Throttling"):
		return http.StatusTooManyRequests
	case strings.HasPrefix(code, "InternalError"):
		return http.StatusInternalServerError
	}
	return fallback
}

// officialErrorResponse replaces a failed upstream submit response with an
// official {"code","message"} body before the host reads it into the client
// error and the user's error log. The upstream status is kept so retries and
// channel auto-ban still act on it; the original body goes to the server log
// only, under the request ID.
func officialErrorResponse(ctx context.Context, resp *http.Response) *http.Response {
	if resp == nil || resp.StatusCode/100 == 2 {
		return resp
	}
	raw, _ := readLimited(resp.Body, maxSubmitResponseBytes)
	_ = resp.Body.Close()
	logRawUpstreamError(ctx, "submit", resp.StatusCode, string(raw))

	var upstream struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
		Error   *struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = common.Unmarshal(raw, &upstream)
	code, message := upstream.Code, upstream.Message
	if upstream.Error != nil {
		code, message = upstream.Error.Code, upstream.Error.Message
	}
	codeText, _ := code.(string)
	if message == "" {
		message = string(raw)
	}
	official := newOfficialError(resp.StatusCode, codeText, message)
	body, _ := common.Marshal(map[string]string{"code": official.Code, "message": official.Message})
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Del("Content-Length")
	return resp
}

func logRawUpstreamError(ctx context.Context, stage string, status int, raw string) {
	if ctx == nil {
		ctx = context.Background()
	}
	logger.LogWarn(ctx, "dashscope video upstream "+stage+" error (status "+strconv.Itoa(status)+"), shown to user as an official error: "+common.LocalLogPreview(raw))
}
