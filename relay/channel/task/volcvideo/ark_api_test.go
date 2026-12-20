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

// arkObject renders the task and round-trips it through JSON, as clients see it.
func arkObject(t *testing.T, task *model.Task) map[string]any {
	t.Helper()
	raw, err := common.Marshal(ArkTaskObject(task))
	require.NoError(t, err)
	var object map[string]any
	require.NoError(t, common.Unmarshal(raw, &object))
	return object
}

func slsSucceededTask() *model.Task {
	task := &model.Task{TaskID: "task_sls1", Status: model.TaskStatusSuccess, SubmitTime: 1797700000, UpdatedAt: 1797700100, FinishTime: 1797700120}
	task.Properties.OriginModelName = "doubao-seedance-2-5-260628"
	task.Properties.UpstreamModelName = "doubao-seedance-2-5"
	task.PrivateData.ResultURL = "https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/v.mp4"
	task.PrivateData.PluginState = []byte(`{"format":"sls","request":{"resolution":"1080p","ratio":"16:9","duration":6,"generate_audio":false,"seed":42}}`)
	task.Data = []byte(`{"status":"SUCCESS","progress":"100%","result_url":"https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/v.mp4","total_tokens":48437,"model":"doubao-seedance-2-5"}`)
	return task
}

func TestArkTaskObjectFromSLSFillsTheRequestThenArkDefaults(t *testing.T) {
	object := arkObject(t, slsSucceededTask())

	assert.Equal(t, map[string]any{
		"id":                      "task_sls1",
		"model":                   "doubao-seedance-2-5-260628",
		"status":                  "succeeded",
		"content":                 map[string]any{"video_url": "https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/v.mp4"},
		"usage":                   map[string]any{"completion_tokens": float64(48437), "total_tokens": float64(48437)},
		"created_at":              float64(1797700000),
		"updated_at":              float64(1797700120),
		"resolution":              "1080p",
		"ratio":                   "16:9",
		"duration":                float64(6),
		"framespersecond":         float64(24),
		"generate_audio":          false,
		"output_format":           "mp4",
		"seed":                    float64(42),
		"draft":                   false,
		"service_tier":            "default",
		"execution_expires_after": float64(172800),
		"priority":                float64(0),
	}, object)
}

func TestArkTaskObjectWithoutARecordedRequestUsesArkDefaults(t *testing.T) {
	task := &model.Task{TaskID: "task_old", Status: model.TaskStatusQueued, SubmitTime: 1797700000, UpdatedAt: 1797700000}
	task.Properties.OriginModelName = "doubao-seedance-2-0"

	object := arkObject(t, task)

	assert.Equal(t, "queued", object["status"])
	assert.Equal(t, map[string]any{}, object["usage"])
	assert.NotContains(t, object, "content")
	assert.NotContains(t, object, "error")
	assert.Equal(t, "720p", object["resolution"])
	assert.Equal(t, "adaptive", object["ratio"])
	assert.Equal(t, float64(5), object["duration"])
	assert.Equal(t, true, object["generate_audio"])
	assert.Equal(t, float64(-1), object["seed"])
}

func TestArkTaskObjectPrefersWhatTheUpstreamDelivered(t *testing.T) {
	// dengjia reports the delivered video parameters (flattened into the snapshot).
	task := slsSucceededTask()
	task.Data = []byte(`{"status":"SUCCESS","result_url":"https://x/v.mp4","resolution":"720P","ratio":"9:16","duration":8,"total_tokens":1}`)

	object := arkObject(t, task)

	assert.Equal(t, "720p", object["resolution"])
	assert.Equal(t, "9:16", object["ratio"])
	assert.Equal(t, float64(8), object["duration"])
}

func TestArkTaskObjectStatuses(t *testing.T) {
	for status, want := range map[model.TaskStatus]string{
		model.TaskStatusNotStart:   "queued",
		model.TaskStatusSubmitted:  "queued",
		model.TaskStatusQueued:     "queued",
		model.TaskStatusInProgress: "running",
		model.TaskStatusSuccess:    "succeeded",
		model.TaskStatusFailure:    "failed",
	} {
		task := &model.Task{TaskID: "t", Status: status}
		assert.Equal(t, want, arkObject(t, task)["status"], status)
	}
}

func TestArkTaskObjectFailureCarriesAnArkError(t *testing.T) {
	for reason, code := range map[string]string{
		"The request or the generated video may contain sensitive information.": "OutputVideoSensitiveContentDetected",
		"Video generation failed. Please try again later or contact support.":   "InternalServiceError",
		"": "InternalServiceError",
	} {
		task := &model.Task{TaskID: "t", Status: model.TaskStatusFailure, FailReason: reason}
		object := arkObject(t, task)
		assert.Equal(t, "failed", object["status"])
		errorObject, _ := object["error"].(map[string]any)
		require.NotNil(t, errorObject, reason)
		assert.Equal(t, code, errorObject["code"], reason)
		assert.NotEmpty(t, errorObject["message"])
		assert.NotContains(t, object, "content")
	}
}

func TestArkTaskObjectKeepsTheOfficialObjectOfAnArkTask(t *testing.T) {
	task := arkTask()
	task.Status = model.TaskStatusSuccess
	task.PrivateData.ResultURL = "https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/doubao-seedance-2-6/v.mp4?X-Tos-Signature=x"
	task.Data = arkSnapshot(task, []byte(arkSucceededPoll))

	object := arkObject(t, task)

	var official map[string]any
	require.NoError(t, common.Unmarshal([]byte(arkSucceededPoll), &official))
	delete(official, "task_id")
	delete(official, "upstream_id")
	official["id"] = "task_public26"
	assert.Equal(t, official, object)
}

func TestArkTaskObjectKeepsAnArkTerminalStatus(t *testing.T) {
	task := arkTask()
	task.Status = model.TaskStatusFailure
	task.Data = arkSnapshot(task, []byte(`{"id":"x","status":"expired","model":"doubao-seedance-2-6-261215"}`))

	object := arkObject(t, task)

	assert.Equal(t, "expired", object["status"])
	assert.Contains(t, object, "error")
}

func TestArkTaskObjectUsesTheArchivedVideoURL(t *testing.T) {
	task := slsSucceededTask()
	task.PrivateData.ResultURL = "https://oss.juao.example/archived.mp4"

	content, _ := arkObject(t, task)["content"].(map[string]any)

	assert.Equal(t, "https://oss.juao.example/archived.mp4", content["video_url"])
}

func TestParseResponseRecordsTheArkRequest(t *testing.T) {
	a := &Adaptor{requestBody: map[string]any{
		"model": "doubao-seedance-2-5", "resolution": "1080P", "ratio": "16:9", "duration": float64(6),
		"generate_audio": false, "seed": float64(42), "output_format": "mov", "priority": float64(3),
		"execution_expires_after": float64(7200), "service_tier": "flex", "draft": true,
	}}
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(`{"id":"vid_1","task_id":"vid_1"}`))}

	out, taskErr := a.ParseResponse(nil, resp, &relaycommon.RelayInfo{})

	require.Nil(t, taskErr)
	assert.JSONEq(t, `{"format":"sls","request":{"resolution":"1080p","ratio":"16:9","duration":6,"generate_audio":false,
		"seed":42,"output_format":"mov","priority":3,"execution_expires_after":7200,"service_tier":"flex","draft":true}}`, string(out.PluginState))
}

func TestArkStatusFilter(t *testing.T) {
	statuses, ok := ArkStatusFilter("queued")
	assert.True(t, ok)
	assert.Contains(t, statuses, model.TaskStatus(model.TaskStatusQueued))
	statuses, ok = ArkStatusFilter("cancelled")
	assert.True(t, ok)
	assert.Empty(t, statuses, "the gateway never cancels")
	_, ok = ArkStatusFilter("done")
	assert.False(t, ok)
}

func TestArkErrorMapsGatewayErrors(t *testing.T) {
	for _, tc := range []struct {
		name, code, message string
		status              int
		wantStatus          int
		wantCode, wantType  string
		wantParam           string
	}{
		{"auth", "", "无效的令牌", 401, 401, "AuthenticationError", "Unauthorized", ""},
		{"balance", "", "user quota is not enough", 403, 403, "AccountOverdueError", "Forbidden", ""},
		{"forbidden", "", "该令牌无权访问模型", 403, 403, "AccessDenied", "Forbidden", ""},
		{"no channel", "model_not_found", "no available channel for model x", 503, 404, "InvalidEndpointOrModel.NotFound", "NotFound", ""},
		{"rate", "", "too many requests", 429, 429, "RateLimitExceeded", "TooManyRequests", ""},
		{"resolution", "invalid_resolution", "doubao-seedance-2-6 resolution must be one of 720p, 1080p, 4k", 400, 400, "InvalidParameter", "BadRequest", "resolution"},
		{"duration", "invalid_duration", "duration must be an integer", 400, 400, "InvalidParameter", "BadRequest", "duration"},
		{"internal", "get_task_failed", "db down", 500, 500, "InternalServiceError", "InternalServerError", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := ArkError(tc.status, tc.code, tc.message, "req-1")
			assert.Equal(t, tc.wantStatus, status)
			errorObject := body["error"].(map[string]any)
			assert.Equal(t, tc.wantCode, errorObject["code"])
			assert.Equal(t, tc.wantType, errorObject["type"])
			assert.Equal(t, tc.wantParam, errorObject["param"])
			assert.Contains(t, errorObject["message"], "Request id: req-1")
		})
	}
}

func TestArkErrorKeepsAnUpstreamArkErrorWithOurRequestID(t *testing.T) {
	message := `{"error":{"code":"InvalidParameter","message":"the parameter resolution specified in the request is not valid for model doubao-seedance-2-6 in t2v; received: \"480p\" Request id: 021797755071065db4d6a2f1750ad3bb73dfa989fdaac051574de","param":"resolution","type":"BadRequest"}}`

	status, body := ArkError(400, "fail_to_fetch_task", message, "req-ours")

	assert.Equal(t, 400, status)
	errorObject := body["error"].(map[string]any)
	assert.Equal(t, "InvalidParameter", errorObject["code"])
	assert.Equal(t, "resolution", errorObject["param"])
	assert.Equal(t, "BadRequest", errorObject["type"])
	assert.NotContains(t, errorObject["message"], "021797755071065db4d6a2f1750ad3bb73dfa989fdaac051574de")
	assert.Equal(t, `the parameter resolution specified in the request is not valid for model doubao-seedance-2-6 in t2v; received: "480p". Request id: req-ours`, errorObject["message"])
}

func TestArkNotFoundAndDeleteNotSupported(t *testing.T) {
	status, body := ArkNotFound("task_x", "req-1")
	assert.Equal(t, 404, status)
	assert.Equal(t, map[string]any{"code": "ResourceNotFound", "message": "The specified resource `task_x` is not found. Request id: req-1", "param": "", "type": "NotFound"}, body["error"])

	status, body = ArkDeleteNotSupported("req-2")
	assert.Equal(t, 400, status)
	errorObject := body["error"].(map[string]any)
	assert.Equal(t, "InvalidAction.NotSupported", errorObject["code"])
	assert.Equal(t, "BadRequest", errorObject["type"])
	assert.Contains(t, errorObject["message"], "暂不支持")
	assert.Contains(t, errorObject["message"], "Request id: req-2")
}

func TestArkTaskObjectOfAJustSubmittedArkTaskHasTheFullFieldSet(t *testing.T) {
	task := arkTask()
	task.Status = model.TaskStatusSubmitted
	task.SubmitTime, task.UpdatedAt = 1797757105, 1797757105
	task.PrivateData.PluginState = []byte(`{"format":"ark","request":{"resolution":"720p","ratio":"16:9","duration":4}}`)
	task.Data = []byte(`{"id":"task_public26","model":"doubao-seedance-2-6-flash-261215","status":"queued"}`)

	object := arkObject(t, task)

	assert.Equal(t, "queued", object["status"])
	assert.Equal(t, "doubao-seedance-2-6-flash-261215", object["model"], "the upstream's official model id wins")
	for _, field := range []string{"created_at", "updated_at", "usage", "resolution", "ratio", "duration", "framespersecond",
		"generate_audio", "output_format", "seed", "draft", "service_tier", "execution_expires_after", "priority"} {
		assert.Contains(t, object, field)
	}
	assert.Equal(t, float64(4), object["duration"])
	assert.Equal(t, map[string]any{}, object["usage"])
}

func TestArkErrorWordsAnUnavailableModelLikeArk(t *testing.T) {
	status, body := ArkError(503, "model_not_found", "Model doubao-seedance-9-9 is not available under group qwen (distributor)", "req-1")

	assert.Equal(t, 404, status)
	assert.Equal(t, map[string]any{
		"code":    "InvalidEndpointOrModel.NotFound",
		"message": "The model or endpoint doubao-seedance-9-9 does not exist or you do not have access to it. Request id: req-1",
		"param":   "", "type": "NotFound",
	}, body["error"])

	_, body = ArkError(404, "model_not_found", "no channel", "")
	assert.Equal(t, "The model or endpoint does not exist or you do not have access to it.", body["error"].(map[string]any)["message"])
}
