package volcvideo

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokease.cn answers GET /v1/video/generations/{id} in the OpenAI video shape
// (captured 2026-12-17, signed query trimmed).
const tokeaseCompletedPoll = `{"completed_at":1797480138,
	"content":{"video_url":"https://ark.example/flash.mp4?sig=1","last_frame_url":"https://ark.example/last.png"},
	"created_at":1797480089,"duration":4,"error":null,"id":"cgt-20261217120122-3xsza",
	"model":"seedance-2-5-flash","object":"video.generation",
	"output":{"video_url":"https://ark.example/flash.mp4?sig=1"},
	"progress":100,"ratio":"16:9","resolution":"480p","status":"completed",
	"usage":{"completion_tokens":38830,"total_tokens":38830}}`

func openAIVideoTask() *model.Task {
	task := &model.Task{}
	task.Properties.OriginModelName = "doubao-seedance-2-5-flash"
	task.Properties.UpstreamModelName = "seedance-2-5-flash"
	task.PrivateData.PluginState = []byte(`{"format":"tokease-openai-video"}`)
	return task
}

func slsTask() *model.Task {
	task := &model.Task{}
	task.PrivateData.PluginState = []byte(`{"format":"sls"}`)
	return task
}

func TestUpstreamFormat(t *testing.T) {
	assert.Equal(t, FormatSLS, upstreamFormat(""))
	assert.Equal(t, FormatSLS, upstreamFormat("sls"))
	assert.Equal(t, FormatSLS, upstreamFormat("unknown"))
	// 改名前保存的旧值按 tokease 协议处理
	assert.Equal(t, FormatOpenAIVideo, upstreamFormat("openai-video"))
	assert.Equal(t, FormatOpenAIVideo, upstreamFormat("tokease-openai-video"))
	assert.Equal(t, FormatOpenAIVideo, upstreamFormat(" tokease-openai-video "))
}

func TestInitReadsUpstreamFormat(t *testing.T) {
	a := &Adaptor{}
	a.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiVersion: "tokease-openai-video"}})
	assert.Equal(t, FormatOpenAIVideo, a.format)

	a = &Adaptor{}
	a.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
	assert.Equal(t, FormatSLS, a.format)

	a = &Adaptor{}
	a.Init(nil)
	assert.Equal(t, FormatSLS, a.format)
}

func TestParseResponseOpenAIVideoHidesUpstream(t *testing.T) {
	a := &Adaptor{format: FormatOpenAIVideo}
	info := &relaycommon.RelayInfo{
		OriginModelName: "doubao-seedance-2-5",
		ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: "seedance2.5"},
	}
	body := `{"id":"cgt-20261217120129-6eniq","object":"video.generation","model":"seedance2.5","status":"queued","progress":0,"created_at":1797480095}`
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))}

	out, taskErr := a.ParseResponse(nil, resp, info)
	require.Nil(t, taskErr)
	assert.Equal(t, "cgt-20261217120129-6eniq", out.UpstreamTaskID)
	assert.JSONEq(t, `{"format":"tokease-openai-video"}`, string(out.PluginState))

	var data map[string]any
	require.NoError(t, common.Unmarshal(out.TaskData, &data))
	assert.Equal(t, "doubao-seedance-2-5", data["model"])
	assert.Equal(t, "QUEUED", data["status"], "same status vocabulary as polling")
	assert.NotContains(t, data, "id", "no platform task id in context: omit it")
	assert.NotContains(t, string(out.TaskData), "cgt-", "upstream task id must not reach users")
	assert.NotContains(t, string(out.TaskData), "seedance2.5")
	assert.NotContains(t, string(out.TaskData), "video.generation")

	// 有平台任务 ID 时用平台 ID
	info.TaskRelayInfo = &relaycommon.TaskRelayInfo{PublicTaskID: "task_abc"}
	resp = &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))}
	out, taskErr = a.ParseResponse(nil, resp, info)
	require.Nil(t, taskErr)
	require.NoError(t, common.Unmarshal(out.TaskData, &data))
	assert.Equal(t, "task_abc", data["id"])
	assert.Equal(t, "task_abc", data["task_id"])
	assert.NotContains(t, string(out.TaskData), "cgt-")
}

func TestParseResponseSLSKeepsRawBody(t *testing.T) {
	a := &Adaptor{}
	body := `{"id":"vid_1","task_id":"vid_1","object":"video","model":"doubao-seedance-2-5","status":"queued"}`
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))}
	out, taskErr := a.ParseResponse(nil, resp, &relaycommon.RelayInfo{})
	require.Nil(t, taskErr)
	assert.Equal(t, "vid_1", out.UpstreamTaskID)
	assert.JSONEq(t, body, string(out.TaskData))
	assert.JSONEq(t, `{"format":"sls"}`, string(out.PluginState))
}

func TestParseTaskResultOpenAIVideo(t *testing.T) {
	a := &Adaptor{}

	t.Run("completed carries url, tokens and resolution", func(t *testing.T) {
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, []byte(tokeaseCompletedPoll))
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusSuccess), info.Status)
		assert.Equal(t, "100%", info.Progress)
		assert.Equal(t, "https://ark.example/flash.mp4?sig=1", info.Url)
		assert.Equal(t, 38830, info.TotalTokens)
		assert.Equal(t, map[string]any{"tokens": float64(38830), "resolution": "480p"}, info.UsageFacts)
	})

	t.Run("content url is the fallback", func(t *testing.T) {
		body := []byte(`{"object":"video.generation","status":"completed","content":{"video_url":"https://x/c.mp4"},"usage":{"completion_tokens":100}}`)
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, body)
		require.NoError(t, err)
		assert.Equal(t, "https://x/c.mp4", info.Url)
		assert.Equal(t, 100, info.TotalTokens)
	})

	t.Run("in progress keeps percentage", func(t *testing.T) {
		body := []byte(`{"object":"video.generation","status":"in_progress","progress":50}`)
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, body)
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusInProgress), info.Status)
		assert.Equal(t, "50%", info.Progress)
	})

	t.Run("queued", func(t *testing.T) {
		body := []byte(`{"object":"video.generation","status":"queued","progress":0}`)
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, body)
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusQueued), info.Status)
	})

	t.Run("failed reads error object", func(t *testing.T) {
		body := []byte(`{"object":"video.generation","status":"failed","error":{"code":"OutputVideoSensitiveContentDetected","message":"content rejected"}}`)
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, body)
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusFailure), info.Status)
		assert.Equal(t, msgFailedSensitive, info.Reason)
		assert.NotContains(t, info.Reason, "content rejected")
	})

	t.Run("failed reads error string and defaults", func(t *testing.T) {
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, []byte(`{"status":"failed","error":"tokease plugin boom at x.js:1"}`))
		require.NoError(t, err)
		assert.Equal(t, msgFailedGeneric, info.Reason)

		info, err = a.ParseTaskResult(openAIVideoTask(), &http.Response{}, []byte(`{"status":"cancelled"}`))
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusFailure), info.Status)
		assert.Equal(t, "task failed", info.Reason)
	})

	t.Run("unknown status", func(t *testing.T) {
		info, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, []byte(`{"status":"weird"}`))
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusUnknown), info.Status)
	})

	t.Run("gateway error envelope is a poll error", func(t *testing.T) {
		_, err := a.ParseTaskResult(openAIVideoTask(), &http.Response{}, []byte(`{"code":"task_not_exist","message":"task_not_exist","data":null}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "task_not_exist")
	})

	// The poll shape, not the channel setting, decides the parser: a task
	// keeps polling correctly after an administrator changes the protocol.
	t.Run("plain task is detected by shape", func(t *testing.T) {
		info, err := a.ParseTaskResult(&model.Task{}, &http.Response{}, []byte(tokeaseCompletedPoll))
		require.NoError(t, err)
		assert.Equal(t, string(model.TaskStatusSuccess), info.Status)
		assert.Equal(t, 38830, info.TotalTokens)
	})
}

func TestSanitizeTaskDataForTaskOpenAIVideo(t *testing.T) {
	a := &Adaptor{}
	out := a.SanitizeTaskDataForTask(openAIVideoTask(), []byte(tokeaseCompletedPoll))
	require.NotNil(t, out)
	assert.JSONEq(t, `{
		"status":"SUCCESS","progress":"100%",
		"result_url":"https://ark.example/flash.mp4?sig=1",
		"last_frame_url":"https://ark.example/last.png",
		"duration":4,"resolution":"480p","ratio":"16:9",
		"model":"doubao-seedance-2-5-flash","total_tokens":38830
	}`, string(out))
	assert.NotContains(t, string(out), `"seedance-2-5-flash"`)
	assert.NotContains(t, string(out), "cgt-")

	failed := a.SanitizeTaskDataForTask(openAIVideoTask(), []byte(`{"object":"video.generation","status":"failed","error":{"message":"上游 tokease 渠道余额不足"}}`))
	assert.JSONEq(t, `{"status":"FAILURE","progress":"0%","fail_reason":"`+msgFailedGeneric+`","model":"doubao-seedance-2-5-flash"}`, string(failed))
	assert.NotContains(t, string(failed), "tokease")
}

// 已知协议时按任务记录的协议解析：SLS 渠道返回 {"status":"error"} 这类异常体时
// 不能被当成 OpenAI 格式；未知协议（旧任务）时只认 object=video.generation 的形状。
func TestPollProtocolFollowsTaskState(t *testing.T) {
	a := &Adaptor{}
	slsError := []byte(`{"status":"error","message":"internal"}`)
	_, err := a.ParseTaskResult(slsTask(), &http.Response{}, slsError)
	require.Error(t, err, "an SLS task never parses as the OpenAI shape")
	assert.Nil(t, a.SanitizeTaskDataForTask(slsTask(), slsError))

	// 旧任务（无协议记录）：没有 object 的异常体也不按 OpenAI 解析
	_, err = a.ParseTaskResult(&model.Task{}, &http.Response{}, slsError)
	require.Error(t, err)

	// SLS 任务收到 OpenAI 形状的体也按 SLS 处理（不会误判）
	_, err = a.ParseTaskResult(slsTask(), &http.Response{}, []byte(tokeaseCompletedPoll))
	require.Error(t, err)
}

func TestSanitizeTaskDataForTaskSLSUnchanged(t *testing.T) {
	a := &Adaptor{}
	body := []byte(`{"code":"success","data":{"status":"SUCCESS","result_url":"https://x/y.mp4","total_tokens":5,"quota":9,"user_id":1,"model":"doubao-seedance-2-5"}}`)
	assert.JSONEq(t, string(a.SanitizeTaskData(body)), string(a.SanitizeTaskDataForTask(&model.Task{}, body)))
}

// The settlement log and the OpenAI /v1/videos view read the normalized
// snapshot, so tokease tasks report the same fields as SLS tasks.
func TestOpenAIVideoSnapshotFeedsLogAndOpenAIView(t *testing.T) {
	a := &Adaptor{}
	task := openAIVideoTask()
	task.TaskID = "task_x"
	task.Status = model.TaskStatusSuccess
	task.PrivateData.ResultURL = "https://ark.example/flash.mp4?sig=1"
	task.Data = a.SanitizeTaskDataForTask(task, []byte(tokeaseCompletedPoll))

	usage := a.TaskSettlementLog(task, &relaycommon.TaskInfo{TotalTokens: 38830})
	assert.Equal(t, 4, usage.Other["video_seconds"])
	assert.Equal(t, "480p", usage.Other["video_resolution"])
	assert.Equal(t, "16:9", usage.Other["video_ratio"])

	raw, err := a.ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	var view map[string]any
	require.NoError(t, common.Unmarshal(raw, &view))
	assert.Equal(t, "completed", view["status"])
	assert.Equal(t, "4", view["seconds"])
	assert.Equal(t, "doubao-seedance-2-5-flash", view["model"])
}
