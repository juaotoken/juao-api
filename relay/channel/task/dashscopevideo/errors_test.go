package dashscopevideo

import (
	"io"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Upstream failures are rewritten into Bailian's official codes and messages:
// a gateway's own codes, plugin names, stack traces and Chinese wording never
// reach users. The inputs are real tokease.cn answers (2026-12-16/17).
func TestOfficialError(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		code    string
		message string
		want    officialError
	}{
		{"tokease plugin duration range", 400, "plugin_request_invalid",
			"plugin mai-token-happywan@1.0.4 hook buildSubmitRequest failed: Error: duration must be -1 (with reference_video) or an integer between 4 and 45 at requestBody (mai-token-happywan.js:380:11)",
			officialError{400, "InvalidParameter", "Required parameter(parameters.duration) missing or invalid, it must be an integer between 4 and 45."}},
		{"tokease async minimum duration", 0, "400", "视频时长至少 4 秒，当前传入 2 秒",
			officialError{400, "InvalidParameter", "Required parameter(parameters.duration) missing or invalid, it must be at least 4 seconds."}},
		{"tokease resolution", 400, "model_price_error", "视频模型 happywan不支持9K文生视频，仅支持文生视频、图生视频、视频生视频，可用分辨率：1080p、480p、720p",
			officialError{400, "InvalidParameter", "Required parameter(parameters.resolution) missing or invalid, supported values: 480P, 720P, 1080P."}},
		{"tokease missing prompt", 400, "missing_prompt", "input.prompt or input.media is required",
			officialError{400, "InvalidParameter", "Required parameter(input.prompt) missing or invalid, please check the request parameters."}},
		{"bad request without a known parameter", 400, "invalid_request_error", "Invalid request: unexpected end of JSON input",
			officialError{400, "InvalidParameter", "Required parameter missing or invalid, please check the request parameters."}},
		{"official parameter code keeps its code", 0, "InvalidParameter", "The size is not match xxxxxx",
			officialError{400, "InvalidParameter", "Required parameter missing or invalid, please check the request parameters."}},
		{"upstream has no channel", 503, "model_not_found", "No available channel for model happywan-xxx under group default (distributor)",
			officialError{500, "InternalError", msgInternalError}},
		{"upstream key rejected", 401, "invalid_api_key", "无效的令牌",
			officialError{500, "InternalError", msgInternalError}},
		{"upstream balance", 403, "insufficient_user_quota", "用户额度不足",
			officialError{500, "InternalError", msgInternalError}},
		{"official moderation code", 0, "DataInspectionFailed", "unsafe",
			officialError{400, "DataInspectionFailed", "Input or output data may contain inappropriate content."}},
		{"output moderation wording", 0, "", "Output data may contain inappropriate content.",
			officialError{400, "DataInspectionFailed", "Output data may contain inappropriate content."}},
		{"input moderation in Chinese", 0, "", "输入内容涉及敏感信息，审核未通过",
			officialError{400, "DataInspectionFailed", "Input data may contain inappropriate content."}},
		{"ip infringement", 0, "IPInfringementSuspect", "whatever",
			officialError{400, "IPInfringementSuspect", "Input data is suspected of being involved in IP infringement."}},
		{"media download", 0, "", "下载图片失败: https://example.invalid/a.png",
			officialError{400, "InvalidURL", "Failed to download multimodal content."}},
		{"throttling", 429, "", "upstream busy",
			officialError{429, "Throttling", "Requests throttling triggered."}},
		{"task timeout", 0, "InternalError.Timeout", "vendor timed out",
			officialError{500, "InternalError.Timeout", msgTaskTimeout}},
		{"unclassified", 0, "", "upstream rejected",
			officialError{500, "InternalError", msgInternalError}},
		// 上游自身故障带 invalid / download 字样时不能说成客户参数错误
		{"upstream 5xx with invalid wording", 502, "", "invalid response from backend",
			officialError{500, "InternalError", msgInternalError}},
		{"upstream 5xx with missing wording", 500, "", "missing worker",
			officialError{500, "InternalError", msgInternalError}},
		{"upstream 5xx with download wording", 500, "", "failed to download weights",
			officialError{500, "InternalError", msgInternalError}},
		{"422 with invalid wording is a user error", 422, "", "invalid size",
			officialError{400, "InvalidParameter", msgInvalidParameter}},
		// 我方渠道账号的问题（欠费、key 失效、无权限）都不是客户的错
		{"arrearage", 400, "Arrearage", "Access denied, please make sure your account is in good standing.",
			officialError{500, "InternalError", msgInternalError}},
		{"invalid api key in async body", 0, "InvalidApiKey", "Invalid API-key provided.",
			officialError{500, "InternalError", msgInternalError}},
		{"access denied", 400, "AccessDenied.Unpurchased", "Access to model denied.",
			officialError{500, "InternalError", msgInternalError}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, newOfficialError(tc.status, tc.code, tc.message))
		})
	}
}

func TestOfficialErrorResponseRewritesUpstreamBody(t *testing.T) {
	raw := `{"code":"plugin_request_invalid","message":"plugin mai-token-happywan@1.0.4 hook buildSubmitRequest failed: Error: duration must be -1 (with reference_video) or an integer between 4 and 45 at requestBody (mai-token-happywan.js:380:11)","request_id":"202612170507182734026568268d9d6MwbPrbeb"}`
	resp := &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{}, Body: readCloser(raw)}

	out := officialErrorResponse(nil, resp)
	// The upstream status is kept so retries and channel auto-ban still see it.
	assert.Equal(t, http.StatusBadRequest, out.StatusCode)
	body, err := io.ReadAll(out.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"code":"InvalidParameter","message":"Required parameter(parameters.duration) missing or invalid, it must be an integer between 4 and 45."}`, string(body))

	// The host turns that body into the client error and the user's error log.
	response := ErrorResponse(out.StatusCode, "fail_to_fetch_task", string(body), "ours")
	assert.Equal(t, map[string]any{"request_id": "ours", "code": "InvalidParameter", "message": "Required parameter(parameters.duration) missing or invalid, it must be an integer between 4 and 45."}, response)

	ok := &http.Response{StatusCode: http.StatusOK, Body: readCloser(`{"output":{"task_id":"t"}}`)}
	assert.Same(t, ok, officialErrorResponse(nil, ok))
}

func TestParseResponseRewritesInlineUpstreamError(t *testing.T) {
	a := &Adaptor{format: FormatDashScope}
	resp := &http.Response{StatusCode: http.StatusOK, Body: readCloser(`{"code":"missing_prompt","message":"input.prompt or input.media is required","request_id":"up"}`)}
	_, taskErr := a.ParseResponse(nil, resp, &relaycommon.RelayInfo{})
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
	response := ErrorResponse(taskErr.StatusCode, taskErr.Code, taskErr.Message, "ours")
	assert.Equal(t, "InvalidParameter", response["code"])
	assert.Equal(t, "Required parameter(input.prompt) missing or invalid, please check the request parameters.", response["message"])
}

func TestAsyncFailureIsRewritten(t *testing.T) {
	a := &Adaptor{}
	body := []byte(`{"request_id":"up","output":{"task_id":"x","task_status":"FAILED","code":"400","message":"视频时长至少 4 秒，当前传入 2 秒"}}`)
	info, err := a.ParseTaskResult(nil, nil, body)
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusFailure), info.Status)
	assert.Equal(t, "InvalidParameter: Required parameter(parameters.duration) missing or invalid, it must be at least 4 seconds.", info.Reason)

	task := &model.Task{TaskID: "pub", Status: model.TaskStatusFailure, FailReason: info.Reason, Data: a.SanitizeTaskData(body)}
	output := TaskResponse(task, "r")["output"].(map[string]any)
	assert.Equal(t, "InvalidParameter", output["code"])
	assert.Equal(t, "Required parameter(parameters.duration) missing or invalid, it must be at least 4 seconds.", output["message"])

	// A task the host failed itself (poll limit, upstream 404) has no
	// upstream code; its host-side reason is not shown.
	task = &model.Task{TaskID: "pub2", Status: model.TaskStatusFailure, FailReason: "upstream task not found (HTTP 404)", Data: []byte(`{"format":"dashscope","task_status":"RUNNING"}`)}
	output = TaskResponse(task, "r")["output"].(map[string]any)
	assert.Equal(t, "InternalError", output["code"])
	assert.Equal(t, msgInternalError, output["message"])
}

func TestPublicStatus(t *testing.T) {
	assert.Equal(t, 400, PublicStatus("InvalidParameter", 503))
	assert.Equal(t, 400, PublicStatus("DataInspectionFailed", 200))
	assert.Equal(t, 429, PublicStatus("Throttling", 400))
	assert.Equal(t, 500, PublicStatus("InternalError", 401))
	assert.Equal(t, 500, PublicStatus("InternalError.Timeout", 504))
	assert.Equal(t, 401, PublicStatus("InvalidApiKey", 401))
}
