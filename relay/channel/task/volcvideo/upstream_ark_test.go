package volcvideo

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tp-api.chinadatapay.com answers GET /api/v3/contents/generations/tasks/{id}
// with the Ark task object plus its own task_id / upstream_id (captured
// 2026-12-20 from a real Seedance 2.6 task, signed query trimmed).
const arkSucceededPoll = `{"id":"task_NyW50YFb3RpuMLGfTU53sg4npC5lQFmN","task_id":"task_NyW50YFb3RpuMLGfTU53sg4npC5lQFmN",
	"upstream_id":"cgt-20261220155631-pc1l7","model":"doubao-seedance-2-6-261215","status":"succeeded",
	"created_at":1797753396,"updated_at":1797753605,
	"content":{"video_url":"https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/doubao-seedance-2-6/v.mp4?X-Tos-Signature=x"},
	"seed":80233,"resolution":"720p","ratio":"16:9","duration":5,"framespersecond":24,"generate_audio":true,
	"output_format":"mp4","safety_identifier":"2000011036-1566","draft":false,"service_tier":"default",
	"execution_expires_after":172800,"priority":0,"usage":{"completion_tokens":108900,"total_tokens":108900}}`

func arkTask() *model.Task {
	task := &model.Task{TaskID: "task_public26"}
	task.Properties.OriginModelName = "doubao-seedance-2-6"
	task.Properties.UpstreamModelName = "doubao-seedance-2-6-261215"
	task.PrivateData.PluginState = []byte(`{"format":"ark"}`)
	return task
}

func arkRelayInfo() *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		OriginModelName: "doubao-seedance-2-6",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl:    "https://tp-api.chinadatapay.com:8000",
			UpstreamModelName: "doubao-seedance-2-6-261215",
			ApiVersion:        "ark",
		},
		TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public26"},
	}
}

func TestUpstreamFormatArk(t *testing.T) {
	assert.Equal(t, FormatArk, upstreamFormat("ark"))
	assert.Equal(t, FormatArk, upstreamFormat(" ark "))
	a := &Adaptor{}
	a.Init(arkRelayInfo())
	assert.Equal(t, FormatArk, a.format)
}

func TestArkSubmitUsesTheArkTaskPath(t *testing.T) {
	a := &Adaptor{}
	info := arkRelayInfo()
	a.Init(info)

	url, err := a.BuildRequestURL(info)

	require.NoError(t, err)
	assert.Equal(t, "https://tp-api.chinadatapay.com:8000/api/v3/contents/generations/tasks", url)
}

func TestArkSubmitForwardsTheBodyWithoutCallbackURL(t *testing.T) {
	a := &Adaptor{format: FormatArk, requestBody: map[string]any{
		"model":                    "doubao-seedance-2-6",
		"content":                  []any{map[string]any{"type": "text", "text": "湖面"}},
		"omni_reference_task_type": "reference",
		"resolution":               "4k",
		"duration":                 float64(-1),
		"output_format":            "mov",
		"callback_url":             "https://hooks.example.com/order-1",
	}}

	reader, err := a.BuildRequestBody(nil, arkRelayInfo())
	require.NoError(t, err)
	raw, err := io.ReadAll(reader)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, common.Unmarshal(raw, &body))

	assert.NotContains(t, body, "callback_url", "the vendor must not call clients back directly")
	assert.Equal(t, "doubao-seedance-2-6-261215", body["model"], "mapped upstream model")
	assert.Equal(t, "reference", body["omni_reference_task_type"])
	assert.Equal(t, "4k", body["resolution"])
	assert.Equal(t, float64(-1), body["duration"])
	assert.Equal(t, "mov", body["output_format"])
	assert.Equal(t, "https://hooks.example.com/order-1", a.requestBody["callback_url"], "the client's request is not mutated")
}

func TestEveryUpstreamFormatSubmitsWithoutCallbackURL(t *testing.T) {
	for _, format := range []string{FormatSLS, FormatOpenAIVideo, FormatArk} {
		a := &Adaptor{format: format, requestBody: map[string]any{"model": "m", "callback_url": "https://hooks.example.com/x"}}
		reader, err := a.BuildRequestBody(nil, &relaycommon.RelayInfo{OriginModelName: "m", ChannelMeta: &relaycommon.ChannelMeta{}})
		require.NoError(t, err)
		raw, _ := io.ReadAll(reader)
		assert.NotContains(t, string(raw), "callback_url", format)
	}
}

func TestArkParseResponseStoresAnOfficialSnapshotWithThePlatformID(t *testing.T) {
	a := &Adaptor{format: FormatArk}
	body := `{"id":"task_NyW50YFb3RpuMLGfTU53sg4npC5lQFmN","task_id":"task_NyW50YFb3RpuMLGfTU53sg4npC5lQFmN","upstream_id":"cgt-20261220155631-pc1l7"}`
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(body))}

	out, taskErr := a.ParseResponse(nil, resp, arkRelayInfo())

	require.Nil(t, taskErr)
	assert.Equal(t, "task_NyW50YFb3RpuMLGfTU53sg4npC5lQFmN", out.UpstreamTaskID, "polling uses the vendor id")
	assert.JSONEq(t, `{"format":"ark"}`, string(out.PluginState))
	assert.JSONEq(t, `{"id":"task_public26","model":"doubao-seedance-2-6-261215","status":"queued"}`, string(out.TaskData))
}

func TestArkParseResponseWithoutIDFails(t *testing.T) {
	a := &Adaptor{format: FormatArk}
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"error":{"code":"x"}}`))}
	_, taskErr := a.ParseResponse(nil, resp, arkRelayInfo())
	require.NotNil(t, taskErr)
}

func TestArkFetchTaskPollsTheArkTaskPath(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	task := arkTask()
	task.PrivateData.UpstreamTaskID = "task_vendor1"

	resp, err := (&Adaptor{}).FetchTask(server.URL, "vendor-key", task, "")

	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, "/api/v3/contents/generations/tasks/task_vendor1", gotPath)
	assert.Equal(t, "Bearer vendor-key", gotAuth)
}

func TestArkParseTaskResultSucceeded(t *testing.T) {
	info, err := (&Adaptor{}).ParseTaskResult(arkTask(), nil, []byte(arkSucceededPoll))

	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusSuccess), info.Status)
	assert.Equal(t, "100%", info.Progress)
	assert.Equal(t, "https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/doubao-seedance-2-6/v.mp4?X-Tos-Signature=x", info.Url)
	assert.Equal(t, 108900, info.TotalTokens)
	assert.Equal(t, map[string]any{"tokens": float64(108900), "resolution": "720p"}, info.UsageFacts)
}

func TestArkParseTaskResultStatuses(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status model.TaskStatus
		reason string
	}{
		{`{"id":"x","status":"queued"}`, model.TaskStatusQueued, ""},
		{`{"id":"x","status":"running"}`, model.TaskStatusInProgress, ""},
		{`{"id":"x","status":"failed","error":{"code":"InvalidParameter.TaskTypeConstraint","message":"The parameters do not match the task type."}}`,
			model.TaskStatusFailure, "InvalidParameter.TaskTypeConstraint: The parameters do not match the task type."},
		{`{"id":"x","status":"expired"}`, model.TaskStatusFailure, "expired"},
		{`{"id":"x","status":"cancelled"}`, model.TaskStatusFailure, "cancelled"},
	} {
		info, err := (&Adaptor{}).ParseTaskResult(arkTask(), nil, []byte(tc.body))
		require.NoError(t, err, tc.body)
		assert.Equal(t, string(tc.status), info.Status, tc.body)
		assert.Equal(t, tc.reason, info.Reason, tc.body)
	}
}

func TestArkParseTaskResultRejectsAnErrorBody(t *testing.T) {
	_, err := (&Adaptor{}).ParseTaskResult(arkTask(), nil,
		[]byte(`{"error":{"code":"ResourceNotFound","message":"The specified resource is not found.","type":"NotFound"}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ResourceNotFound")
}

func TestArkSnapshotReturnsTheOfficialFieldsAsIs(t *testing.T) {
	stored := (&Adaptor{}).SanitizeTaskDataForTask(arkTask(), []byte(arkSucceededPoll))

	require.NotNil(t, stored)
	var snapshot map[string]any
	require.NoError(t, common.Unmarshal(stored, &snapshot))
	assert.Equal(t, "task_public26", snapshot["id"], "the platform task id replaces the vendor's")
	assert.NotContains(t, snapshot, "task_id", "not an Ark field: the reseller's own id")
	assert.NotContains(t, snapshot, "upstream_id", "not an Ark field: the reseller's own id")
	assert.NotContains(t, string(stored), "task_NyW50YFb3RpuMLGfTU53sg4npC5lQFmN")
	var official map[string]any
	require.NoError(t, common.Unmarshal([]byte(arkSucceededPoll), &official))
	for key, value := range official {
		if key == "id" || key == "task_id" || key == "upstream_id" {
			continue
		}
		assert.Equal(t, value, snapshot[key], key)
	}
}

func TestArkSnapshotKeepsTheHostSnapshotForANonObjectBody(t *testing.T) {
	assert.Nil(t, (&Adaptor{}).SanitizeTaskDataForTask(arkTask(), []byte(`not json`)))
}

func TestSeedance26ResolutionTiers(t *testing.T) {
	for _, tc := range []struct {
		model      string
		resolution string
		wantErr    bool
	}{
		{"doubao-seedance-2-6-261215", "4k", false},
		{"doubao-seedance-2-6-261215", "720p", false},
		{"doubao-seedance-2-6-261215", "480p", true},
		{"doubao-seedance-2-6", "480p", true},
		{"doubao-seedance-2-6-flash-261215", "1080p", false},
		{"doubao-seedance-2-6-flash-261215", "4k", true},
		{"doubao-seedance-2-6-flash", "4k", true},
	} {
		a := &Adaptor{format: FormatArk, requestBody: map[string]any{"resolution": tc.resolution, "duration": float64(5)}}
		info := &relaycommon.RelayInfo{OriginModelName: tc.model, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: tc.model}}
		_, err := a.ExtractUsageFactsValidated(&gin.Context{}, info)
		if tc.wantErr {
			assert.Error(t, err, "%s %s", tc.model, tc.resolution)
		} else {
			assert.NoError(t, err, "%s %s", tc.model, tc.resolution)
		}
	}
}

func TestModelChosenDurationReservesTheModelsLongestClip(t *testing.T) {
	for _, tc := range []struct {
		model   string
		seconds int
	}{
		{"doubao-seedance-2-6-261215", 30},
		{"doubao-seedance-2-6-flash", 30},
		{"doubao-seedance-2-5", 15},
	} {
		a := &Adaptor{requestBody: map[string]any{"resolution": "720p", "duration": float64(-1)}}
		info := &relaycommon.RelayInfo{OriginModelName: tc.model, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: tc.model}, TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
		facts, err := a.ExtractUsageFactsValidated(&gin.Context{}, info)
		require.NoError(t, err, tc.model)
		assert.Equal(t, estimateTokens(tc.seconds, "720p"), facts["tokens"], tc.model)
		assert.Equal(t, tc.seconds, info.TaskRelayInfo.LogUsage.Other["video_requested_seconds"], tc.model)
	}
}
