package dashscopevideo

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/taskusage"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decode(t *testing.T, raw string) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, common.Unmarshal([]byte(raw), &body))
	return body
}

func TestParseVideoRequestValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		err  string
	}{
		{"missing model", `{"input":{"prompt":"a"}}`, "model is required"},
		{"missing input", `{"model":"happywan"}`, "input must be an object"},
		{"missing prompt", `{"model":"happywan","input":{}}`, "input.prompt is required"},
		{"bad resolution", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"resolution":"4K"}}`, "parameters.resolution"},
		{"bad ratio", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"ratio":"2:1"}}`, "parameters.ratio"},
		{"duration too short", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"duration":1}}`, "parameters.duration"},
		{"duration too long", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"duration":46}}`, "parameters.duration"},
		{"duration fraction", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"duration":2.5}}`, "must be an integer"},
		{"audio not bool", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"audio":"yes"}}`, "parameters.audio"},
		{"bad media type", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"image","url":"https://x/a.png"}]}}`, "input.media[0].type"},
		{"missing media url", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"first_frame"}]}}`, "input.media[0].url"},
		{"two first frames", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"first_frame","url":"https://x/1"},{"type":"first_frame","url":"https://x/2"}]}}`, "at most 1 first_frame"},
		{"frames with references", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"first_frame","url":"https://x/1"},{"type":"reference_image","url":"https://x/2"}]}}`, "cannot mix"},
		{"base64 video", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"reference_video","url":"data:video/mp4;base64,AAA"}]}}`, "Base64"},
		{"edit without video", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"reference_task_type":"edit"}}`, "requires at least one reference_video"},
		{"edit with ratio", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"reference_video","url":"https://x/v.mp4"}]},"parameters":{"reference_task_type":"edit","ratio":"16:9"}}`, "requires ratio adaptive"},
		{"edit with duration", `{"model":"happywan","input":{"prompt":"a","media":[{"type":"reference_video","url":"https://x/v.mp4"}]},"parameters":{"reference_task_type":"edit","duration":5}}`, "requires duration -1"},
		{"bad task type", `{"model":"happywan","input":{"prompt":"a"},"parameters":{"reference_task_type":"remix"}}`, "reference_task_type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseVideoRequest(decode(t, tc.body))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.err)
		})
	}

	req, err := parseVideoRequest(decode(t, `{"model":"happywan-prime","input":{"prompt":"a","media":[{"type":"reference_video","url":"https://x/v.mp4"}]},"parameters":{"resolution":"720p","ratio":"ADAPTIVE","reference_task_type":"Extend","duration":10}}`))
	require.NoError(t, err)
	assert.Equal(t, "720P", req.resolution)
	assert.Equal(t, "720P", req.parameters["resolution"])
	assert.Equal(t, "adaptive", req.parameters["ratio"])
	assert.Equal(t, "extend", req.taskType)
	assert.Equal(t, 10, req.outputSecondsEstimate())
	assert.Equal(t, maxVideoSeconds, req.inputVideoSecondsEstimate())

	req, err = parseVideoRequest(decode(t, `{"model":"happywan","input":{"prompt":"a"}}`))
	require.NoError(t, err)
	assert.Equal(t, "1080P", req.resolution)
	assert.Equal(t, maxVideoSeconds, req.outputSecondsEstimate())
	assert.Equal(t, 0, req.inputVideoSecondsEstimate())
}

func TestRequestBodies(t *testing.T) {
	req, err := parseVideoRequest(decode(t, `{"model":"happywan","input":{"prompt":"cat","negative_prompt":"blur","media":[{"type":"first_frame","url":"https://x/1.png"}],"seed_hint":"keep"},"parameters":{"resolution":"480P","ratio":"16:9","duration":5,"audio":false,"watermark":false,"return_last_frame":true,"prompt_extend":true,"seed":7}}`))
	require.NoError(t, err)

	dash := req.dashScopeBody("happywan-upstream")
	assert.Equal(t, "happywan-upstream", dash["model"])
	assert.Equal(t, "happywan", req.body["model"], "client body must stay unchanged")

	sls := req.slsBody("happywan")
	assert.Equal(t, "happywan", sls["model"])
	assert.Equal(t, "cat", sls["prompt"])
	assert.Equal(t, "blur", sls["negative_prompt"])
	assert.Equal(t, "480P", sls["resolution"])
	assert.Equal(t, "16:9", sls["aspect_ratio"])
	assert.Equal(t, 5, sls["duration"])
	assert.Equal(t, false, sls["audio"])
	assert.Equal(t, true, sls["prompt_extend"])
	assert.Equal(t, []any{map[string]any{"type": "first_frame", "url": "https://x/1.png"}}, sls["media"])
	extra := sls["extra"].(map[string]any)
	assert.Equal(t, map[string]any{"seed_hint": "keep"}, extra["input"])
	assert.Equal(t, map[string]any{"return_last_frame": true, "seed": float64(7)}, extra["parameters"])

	req, err = parseVideoRequest(decode(t, `{"model":"happywan","input":{"prompt":"cat"},"parameters":{"duration":-1}}`))
	require.NoError(t, err)
	sls = req.slsBody("happywan")
	assert.NotContains(t, sls, "duration")
	assert.Equal(t, map[string]any{"parameters": map[string]any{"duration": -1}}, sls["extra"])
}

func TestAdaptorRequestFormats(t *testing.T) {
	dash := &Adaptor{}
	dash.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://up.example/", ApiVersion: ""}})
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://up.example/"}}
	submitURL, err := dash.BuildRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "https://up.example/api/v1/services/aigc/video-generation/video-synthesis", submitURL)
	httpReq, _ := http.NewRequest(http.MethodPost, submitURL, nil)
	require.NoError(t, dash.BuildRequestHeader(nil, httpReq, info))
	assert.Equal(t, "enable", httpReq.Header.Get("X-DashScope-Async"))

	sls := &Adaptor{}
	sls.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiVersion: FormatSLSV2}})
	submitURL, err = sls.BuildRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "https://up.example/v2/video/generations", submitURL)
	httpReq, _ = http.NewRequest(http.MethodPost, submitURL, nil)
	require.NoError(t, sls.BuildRequestHeader(nil, httpReq, info))
	assert.Empty(t, httpReq.Header.Get("X-DashScope-Async"))

	task := &model.Task{}
	task.PrivateData.PluginState = []byte(`{"format":"sls-v2"}`)
	assert.Equal(t, FormatSLSV2, taskFormat(task))
	assert.Equal(t, FormatDashScope, taskFormat(&model.Task{}))
}

func TestModelRouterFormat(t *testing.T) {
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://mr.example/", ApiVersion: FormatModelRouter}}
	a := &Adaptor{}
	a.Init(info)
	submitURL, err := a.BuildRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "https://mr.example/v1/videos/generations", submitURL)
	httpReq, _ := http.NewRequest(http.MethodPost, submitURL, nil)
	require.NoError(t, a.BuildRequestHeader(nil, httpReq, info))
	assert.Equal(t, "true", httpReq.Header.Get("X-MR-Async"))
	assert.Empty(t, httpReq.Header.Get("X-DashScope-Async"))

	req, err := parseVideoRequest(decode(t, `{"model":"happywan","input":{"prompt":"cat"},"parameters":{"resolution":"480P","duration":4}}`))
	require.NoError(t, err)
	a.request = req
	info.UpstreamModelName = "qwen/happywan"
	reader, err := a.BuildRequestBody(nil, info)
	require.NoError(t, err)
	raw, _ := io.ReadAll(reader)
	body := decode(t, string(raw))
	assert.Equal(t, "qwen/happywan", body["model"])
	assert.Equal(t, map[string]any{"prompt": "cat"}, body["input"])

	resp := &http.Response{Body: readCloser(`{"mr_req_id":"R1","output":{"task_id":"qwen_b646","task_status":"PENDING"},"request_id":"r1"}`)}
	parsed, taskErr := a.ParseResponse(nil, resp, info)
	require.Nil(t, taskErr)
	assert.Equal(t, "qwen_b646", parsed.UpstreamTaskID)
	assert.JSONEq(t, `{"format":"model-router"}`, string(parsed.PluginState))

	var polledPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		polledPath = r.URL.Path
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	task := &model.Task{}
	task.PrivateData.UpstreamTaskID = "qwen_b646"
	task.PrivateData.PluginState = parsed.PluginState
	assert.Equal(t, FormatModelRouter, taskFormat(task))
	pollResp, err := a.FetchTask(server.URL+"/", "k", task, "")
	require.NoError(t, err)
	_ = pollResp.Body.Close()
	assert.Equal(t, "/v1/tasks/qwen_b646", polledPath)

	// Model Router returns the raw DashScope poll body plus mr_req_id and model.
	info2, err := a.ParseTaskResult(task, nil, []byte(`{"model":"happywan","mr_req_id":"RN9","output":{"task_id":"qwen_b646","task_status":"SUCCEEDED","video_url":"https://oss/v.mp4","output_format":"mp4"},"request_id":"r","usage":{"SR":480,"duration":4,"fps":24,"input_video_duration":0,"output_video_duration":4,"ratio":"16:9","video_count":1}}`))
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusSuccess), info2.Status)
	assert.Equal(t, "https://oss/v.mp4", info2.Url)
	assert.Equal(t, map[string]any{"output_seconds": float64(4), "input_video_seconds": float64(0), "resolution": "480P"}, info2.UsageFacts)
}

func TestParseResponse(t *testing.T) {
	a := &Adaptor{format: FormatDashScope}
	resp := &http.Response{Body: http.NoBody}
	resp.Body = readCloser(`{"output":{"task_id":"task_abc","task_status":"PENDING"},"request_id":"r1"}`)
	parsed, taskErr := a.ParseResponse(nil, resp, &relaycommon.RelayInfo{})
	require.Nil(t, taskErr)
	assert.Equal(t, "task_abc", parsed.UpstreamTaskID)
	assert.JSONEq(t, `{"format":"dashscope"}`, string(parsed.PluginState))
	assert.JSONEq(t, `{"format":"dashscope","task_status":"PENDING"}`, string(parsed.TaskData))

	a = &Adaptor{format: FormatSLSV2}
	resp.Body = readCloser(`{"id":"task_sls","task_id":"task_sls","upstream_task_id":"vendor","object":"video","status":"queued","metadata":{"user":1}}`)
	parsed, taskErr = a.ParseResponse(nil, resp, &relaycommon.RelayInfo{})
	require.Nil(t, taskErr)
	assert.Equal(t, "task_sls", parsed.UpstreamTaskID)
	assert.JSONEq(t, `{"format":"sls-v2"}`, string(parsed.PluginState))

	a = &Adaptor{format: FormatDashScope}
	resp.Body = readCloser(`{"code":"InvalidParameter","message":"bad","request_id":"r"}`)
	_, taskErr = a.ParseResponse(nil, resp, &relaycommon.RelayInfo{})
	require.NotNil(t, taskErr)
	assert.Equal(t, "InvalidParameter", taskErr.Code)
}

func TestParseTaskResultDashScope(t *testing.T) {
	a := &Adaptor{}
	body := []byte(`{"request_id":"r","output":{"task_id":"task_1","task_status":"SUCCEEDED","video_url":"https://oss/v.mp4","orig_prompt":"cat","output_format":"mp4","vendor_task_id":"secret","submit_time":"2026-12-15 10:00:00.000"},"usage":{"SR":720,"duration":8,"fps":24,"input_video_duration":3,"output_video_duration":5,"ratio":"16:9","video_count":1},"user_id":495,"quota":1000}`)
	info, err := a.ParseTaskResult(nil, nil, body)
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusSuccess), info.Status)
	assert.Equal(t, "https://oss/v.mp4", info.Url)
	assert.Equal(t, map[string]any{"output_seconds": float64(5), "input_video_seconds": float64(3), "resolution": "720P"}, info.UsageFacts)

	sanitized := a.SanitizeTaskData(body)
	assert.JSONEq(t, `{"format":"dashscope","task_status":"SUCCEEDED","video_url":"https://oss/v.mp4","orig_prompt":"cat","output_format":"mp4","usage":{"SR":720,"duration":8,"fps":24,"input_video_duration":3,"output_video_duration":5,"ratio":"16:9","video_count":1}}`, string(sanitized))

	// String durations and a missing output duration fall back to duration - input.
	info, err = a.ParseTaskResult(nil, nil, []byte(`{"output":{"task_status":"SUCCEEDED","video_url":"u"},"usage":{"SR":"480","duration":"6"}}`))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"output_seconds": float64(6), "input_video_seconds": float64(0), "resolution": "480P"}, info.UsageFacts)

	info, err = a.ParseTaskResult(nil, nil, []byte(`{"output":{"task_status":"FAILED","code":"DataInspectionFailed","message":"unsafe"}}`))
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusFailure), info.Status)
	assert.Equal(t, "DataInspectionFailed: Input or output data may contain inappropriate content.", info.Reason)

	for status, want := range map[string]model.TaskStatus{"PENDING": model.TaskStatusQueued, "RUNNING": model.TaskStatusInProgress, "CANCELED": model.TaskStatusFailure, "UNKNOWN": model.TaskStatusUnknown} {
		info, err = a.ParseTaskResult(nil, nil, []byte(`{"output":{"task_status":"`+status+`"}}`))
		require.NoError(t, err)
		assert.Equal(t, string(want), info.Status, status)
	}

	_, err = a.ParseTaskResult(nil, nil, []byte(`{"code":"InvalidApiKey","message":"bad key"}`))
	require.Error(t, err)
}

func TestParseTaskResultSLS(t *testing.T) {
	a := &Adaptor{}
	body := []byte(`{"code":"success","message":"","data":{"task_id":"task_s","status":"SUCCESS","progress":"100%","result_url":"https://oss/s.mp4","duration":2,"resolution":"480P","ratio":"16:9","quota":210000,"user_id":495,"group":"钜敖"}}`)
	info, err := a.ParseTaskResult(nil, nil, body)
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusSuccess), info.Status)
	assert.Equal(t, "https://oss/s.mp4", info.Url)
	assert.Equal(t, map[string]any{"output_seconds": float64(2), "input_video_seconds": float64(0), "resolution": "480P"}, info.UsageFacts)
	assert.JSONEq(t, `{"format":"sls-v2","task_status":"SUCCEEDED","video_url":"https://oss/s.mp4","usage":{"SR":480,"duration":2,"output_video_duration":2,"ratio":"16:9","video_count":1}}`, string(a.SanitizeTaskData(body)))

	info, err = a.ParseTaskResult(nil, nil, []byte(`{"code":"success","data":{"status":"IN_PROGRESS","progress":"40%"}}`))
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusInProgress), info.Status)
	assert.Equal(t, "40%", info.Progress)

	info, err = a.ParseTaskResult(nil, nil, []byte(`{"code":"success","data":{"status":"FAILURE","fail_reason":"upstream rejected"}}`))
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusFailure), info.Status)
	assert.Equal(t, "InternalError: "+msgInternalError, info.Reason)

	_, err = a.ParseTaskResult(nil, nil, []byte(`{"code":"task_not_exist","message":"not found"}`))
	require.Error(t, err)
}

func TestUsageFactsAndSchema(t *testing.T) {
	schema, _, ok := taskusage.ForModel("happywan-prime")
	require.True(t, ok)
	assert.Contains(t, schema, "output_seconds")
	assert.Contains(t, schema, "input_video_seconds")
	_, _, ok = taskusage.ForModel("happywan-pro-2")
	assert.True(t, ok, "prefix registration covers future happywan models")

	req, err := parseVideoRequest(decode(t, `{"model":"happywan","input":{"prompt":"a"},"parameters":{"resolution":"480P","duration":2}}`))
	require.NoError(t, err)
	a := &Adaptor{request: req}
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	facts, err := a.ExtractUsageFactsValidated(nil, info)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"output_seconds": float64(2), "input_video_seconds": float64(0), "resolution": "480P"}, facts)
	require.NotNil(t, info.TaskRelayInfo.LogUsage)
	assert.Equal(t, "480P", info.TaskRelayInfo.LogUsage.Other["video_resolution"])
	assert.Equal(t, map[string]float64{"seconds": 2}, a.EstimateBilling(nil, info))
}

func TestRender(t *testing.T) {
	task := &model.Task{TaskID: "task_public", Status: model.TaskStatusSuccess, SubmitTime: 1765850400, StartTime: 1765850410, FinishTime: 1765850460}
	task.PrivateData.ResultURL = "https://oss/v.mp4"
	task.Data = []byte(`{"format":"dashscope","task_status":"SUCCEEDED","video_url":"https://oss/v.mp4","orig_prompt":"cat","output_format":"mp4","usage":{"SR":480,"output_video_duration":2}}`)
	out := TaskResponse(task, "req-1")
	assert.Equal(t, "req-1", out["request_id"])
	output := out["output"].(map[string]any)
	assert.Equal(t, "task_public", output["task_id"])
	assert.Equal(t, "SUCCEEDED", output["task_status"])
	assert.Equal(t, "https://oss/v.mp4", output["video_url"])
	assert.Equal(t, "2025-12-16 10:00:00.000", output["submit_time"])
	assert.Equal(t, "cat", output["orig_prompt"])
	assert.Equal(t, map[string]any{"SR": float64(480), "output_video_duration": float64(2)}, out["usage"])

	task = &model.Task{TaskID: "t2", Status: model.TaskStatusFailure, FailReason: "boom", Data: []byte(`{"task_status":"FAILED","code":"DataInspectionFailed","message":"unsafe"}`)}
	output = TaskResponse(task, "r")["output"].(map[string]any)
	assert.Equal(t, "FAILED", output["task_status"])
	assert.Equal(t, "DataInspectionFailed", output["code"])
	assert.Equal(t, "unsafe", output["message"])

	task = &model.Task{TaskID: "t3", Status: model.TaskStatusInProgress}
	output = TaskResponse(task, "r")["output"].(map[string]any)
	assert.Equal(t, "RUNNING", output["task_status"])
	assert.NotContains(t, output, "video_url")

	assert.Equal(t, map[string]any{"request_id": "r", "output": map[string]any{"task_id": "x", "task_status": "UNKNOWN"}}, UnknownTaskResponse("x", "r"))
	assert.Equal(t, map[string]any{"request_id": "r", "output": map[string]any{"task_id": "x", "task_status": "PENDING"}}, SubmitResponse("r", "x"))

	assert.Equal(t, map[string]any{"request_id": "r", "code": "InvalidParameter", "message": "input.prompt is required"}, ErrorResponse(400, "InvalidParameter", "input.prompt is required", "r"))
	assert.Equal(t, map[string]any{"request_id": "r", "code": "InvalidParameter", "message": "bad"}, ErrorResponse(400, "fail_to_fetch_task", `{"code":"InvalidParameter","message":"bad","request_id":"up"}`, "r"))
	assert.Equal(t, "Throttling", ErrorResponse(429, "fail_to_fetch_task", `{"error":{"message":"busy","type":"x"}}`, "r")["code"])
	assert.Equal(t, "Arrearage", ErrorResponse(403, "insufficient_user_quota", "no quota", "r")["code"])
	assert.Equal(t, "InternalError", ErrorResponse(502, "do_request_failed", "dial", "r")["code"])
}

func readCloser(body string) io.ReadCloser {
	return io.NopCloser(strings.NewReader(body))
}

// 轮询快照里的 format 要反映任务实际使用的上游协议，而不是一律写 dashscope；
// Model Router 若把百炼响应包在 {"data":{...}} 里也要能解析。
func TestModelRouterPollSnapshotFormatAndDataWrapper(t *testing.T) {
	a := &Adaptor{}
	task := &model.Task{}
	state, err := common.Marshal(pluginState{Format: FormatModelRouter})
	require.NoError(t, err)
	task.PrivateData.PluginState = state

	body := `{"model":"happywan","mr_req_id":"RN9","request_id":"r","output":{"task_id":"qwen_b646","task_status":"SUCCEEDED","video_url":"https://oss/v.mp4","output_format":"mp4"},"usage":{"SR":480,"duration":4,"input_video_duration":0,"output_video_duration":4,"ratio":"16:9","video_count":1}}`
	snapshot := decode(t, string(a.SanitizeTaskDataForTask(task, []byte(body))))
	assert.Equal(t, FormatModelRouter, snapshot["format"])
	assert.Equal(t, "SUCCEEDED", snapshot["task_status"])

	// 未知任务（无插件状态）保持 dashscope
	snapshot = decode(t, string(a.SanitizeTaskDataForTask(nil, []byte(body))))
	assert.Equal(t, FormatDashScope, snapshot["format"])

	wrapped := `{"code":"","data":` + body + `}`
	info, err := a.ParseTaskResult(task, nil, []byte(wrapped))
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusSuccess), info.Status)
	assert.Equal(t, "https://oss/v.mp4", info.Url)
	assert.Equal(t, float64(4), info.UsageFacts["output_seconds"])

	// SLS 的 data 包络（没有 output）仍按 SLS 解析
	sls := `{"code":"success","data":{"status":"SUCCESS","result_url":"https://oss/s.mp4","duration":5,"resolution":"720p"}}`
	parsed, ok := parsePollBody([]byte(sls))
	require.True(t, ok)
	assert.Equal(t, FormatSLSV2, parsed.snapshot.Format)
}
