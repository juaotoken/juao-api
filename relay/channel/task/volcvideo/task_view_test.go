package volcvideo

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	slsPollBody = `{"code":"success","data":{"status":"SUCCESS","progress":"100%","result_url":"https://x/v.mp4","fail_reason":"",
		"description":"a cat","duration":5,"model":"doubao-seedance-2-5","ratio":"16:9","resolution":"480p","total_tokens":48437,
		"last_frame_url":"https://x/f.png","video_created_at":1000,"video_updated_at":1100,"quota":1,"user_id":495,"task_id":"task_up"}}`
	dengjiaPollBody = `{"code":"success","data":{"status":"SUCCESS","progress":"100%","result_url":"https://x/v.mp4","fail_reason":"",
		"quota":7298086,"user_id":51,"channel_id":69,"task_id":"task_up","data":{"task":{"id":"mvt-1","metadata":{
		"content":{"video_url":"https://x/v.mp4","last_frame_url":"https://x/f.png"},"created_at":1000,"updated_at":1100,"duration":5,
		"id":"cgt-1","ratio":"16:9","resolution":"480p","safety_identifier":"s","usage":{"total_tokens":48437}},
		"usage":{"completion_tokens":48437,"total_tokens":48437}}}}}`
	tokeasePollBody = `{"object":"video.generation","status":"completed","progress":100,"output":{"video_url":"https://x/v.mp4"},
		"metadata":{"last_frame_url":"https://x/f.png"},"usage":{"total_tokens":48437},"duration":5,"resolution":"480p","ratio":"16:9"}`
	arkPollBody = `{"id":"cgt-1","status":"succeeded","model":"doubao-seedance-2-5-260628","content":{"video_url":"https://x/v.mp4","last_frame_url":"https://x/f.png"},
		"usage":{"completion_tokens":48437,"total_tokens":48437},"duration":5,"resolution":"480p","ratio":"16:9","created_at":1000,"updated_at":1100}`
)

// polledTask is a finished task whose stored data went through the same
// sanitizing as a real poll.
func polledTask(t *testing.T, format, modelName, body string) *model.Task {
	t.Helper()
	task := &model.Task{TaskID: "task_public", Platform: "500", Status: model.TaskStatusSuccess, Progress: "100%",
		SubmitTime: 990, FinishTime: 1190, UpdatedAt: 1200}
	task.Properties.OriginModelName = modelName
	task.PrivateData.ResultURL = "https://x/v.mp4"
	state, err := common.Marshal(pluginState{Format: format, Request: arkRequestFrom(map[string]any{
		"content": []any{map[string]any{"type": "text", "text": "a cat"}, map[string]any{"type": "image_url"}},
	})})
	require.NoError(t, err)
	task.PrivateData.PluginState = state
	task.Data = (&Adaptor{}).SanitizeTaskDataForTask(task, []byte(body))
	require.NotEmpty(t, task.Data)
	return task
}

func taskDataView(t *testing.T, task *model.Task) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, common.Unmarshal(TaskDataView(task), &out))
	return out
}

// Clients read one shape whichever upstream served the task.
func TestTaskDataViewIsTheSameForEveryUpstream(t *testing.T) {
	want := map[string]any{
		"status": "succeeded", "progress": "100%", "result_url": "https://x/v.mp4", "last_frame_url": "https://x/f.png",
		"fail_reason": "", "description": "a cat", "duration": float64(5), "resolution": "480p", "ratio": "16:9",
		"total_tokens": float64(48437), "video_created_at": float64(1000), "video_updated_at": float64(1100),
	}
	for _, tc := range []struct{ name, format, modelName, body string }{
		{"doubao on SLS", FormatSLS, "doubao-seedance-2-5", slsPollBody},
		{"dreamina on dengjia", FormatSLS, "dreamina-seedance-2-5-260628-max", dengjiaPollBody},
		{"doubao on tokease", FormatOpenAIVideo, "doubao-seedance-2-5", tokeasePollBody},
		{"doubao on ark", FormatArk, "doubao-seedance-2-5-260628", arkPollBody},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := polledTask(t, tc.format, tc.modelName, tc.body)
			got := taskDataView(t, task)
			assert.Equal(t, tc.modelName, got["model"])
			if tc.format == FormatArk {
				// Clients already read the official fields of these tasks.
				assert.Equal(t, map[string]any{"completion_tokens": float64(48437), "total_tokens": float64(48437)}, got["usage"])
				assert.Contains(t, got, "content")
				for key, value := range want {
					assert.Equal(t, value, got[key], key)
				}
				return
			}
			delete(got, "model")
			if tc.format == FormatOpenAIVideo {
				// tokease reports no times; the gateway's own stand in.
				assert.EqualValues(t, 990, got["video_created_at"])
				assert.EqualValues(t, 1190, got["video_updated_at"])
				got["video_created_at"], got["video_updated_at"] = want["video_created_at"], want["video_updated_at"]
			}
			assert.Equal(t, want, got)
		})
	}
}

// The Ark API reports dreamina tasks exactly like doubao ones.
func TestArkObjectMatchesAcrossFamilies(t *testing.T) {
	doubao := ArkTaskObject(polledTask(t, FormatSLS, "doubao-seedance-2-5", slsPollBody))
	dreamina := ArkTaskObject(polledTask(t, FormatSLS, "dreamina-seedance-2-5-260628-max", dengjiaPollBody))
	assert.Equal(t, map[string]any{"completion_tokens": 48437, "total_tokens": 48437}, dreamina["usage"])
	assert.Equal(t, map[string]any{"video_url": "https://x/v.mp4", "last_frame_url": "https://x/f.png"}, dreamina["content"])
	doubao["model"] = dreamina["model"]
	assert.Equal(t, doubao, dreamina)
}

// dengjia generates without sound unless asked and reports the seed it used;
// Ark's defaults must not hide that.
func TestArkObjectReportsWhatDengjiaGenerated(t *testing.T) {
	body := strings.Replace(dengjiaPollBody, `"ratio":"16:9"`, `"ratio":"16:9","generate_audio":false,"seed":53157`, 1)
	task := polledTask(t, FormatSLS, "dreamina-seedance-2-5-260628-max", body)
	object := ArkTaskObject(task)
	assert.Equal(t, false, object["generate_audio"])
	assert.Equal(t, int64(53157), object["seed"])
	assert.NotContains(t, taskDataView(t, task), "seed", "the /v1 shape stays the same")
}

// Tasks stored before these fields were kept are completed from what the
// settlement froze, and unknown values stay empty instead of being invented.
func TestTaskDataViewOfAnEarlierDreaminaTask(t *testing.T) {
	task := &model.Task{TaskID: "task_old", Platform: "500", Status: model.TaskStatusSuccess, Progress: "100%", SubmitTime: 1000, FinishTime: 1100}
	task.Properties.OriginModelName = "dreamina-seedance-2-5-260628-max"
	task.Data = []byte(`{"ratio":"9:16","status":"SUCCESS","duration":25,"progress":"100%","resolution":"480p","result_url":"https://oss/v.mp4","fail_reason":""}`)
	task.PrivateData.BillingContext = &model.TaskBillingContext{TieredSnapshot: &billingexpr.BillingSnapshot{
		UsageFacts: map[string]any{"tokens": float64(240587), "resolution": "480p"}}}

	got := taskDataView(t, task)
	assert.EqualValues(t, 240587, got["total_tokens"])
	assert.Equal(t, "dreamina-seedance-2-5-260628-max", got["model"])
	assert.Equal(t, "", got["description"])
	assert.EqualValues(t, 1000, got["video_created_at"])
	assert.EqualValues(t, 1100, got["video_updated_at"])
	assert.Equal(t, map[string]any{"completion_tokens": 240587, "total_tokens": 240587}, ArkTaskObject(task)["usage"])
}

// An outer field that is present but empty is as missing as an absent one.
func TestTaskDataViewReadsNestedValuesBehindEmptyOuterOnes(t *testing.T) {
	body := strings.Replace(dengjiaPollBody, `"quota":7298086`, `"total_tokens":0,"last_frame_url":"","resolution":"","duration":0,"ratio":""`, 1)
	got := taskDataView(t, polledTask(t, FormatSLS, "dreamina-seedance-2-5-260628-max", body))
	assert.EqualValues(t, 48437, got["total_tokens"])
	assert.Equal(t, "https://x/f.png", got["last_frame_url"])
	assert.Equal(t, "480p", got["resolution"])
	assert.EqualValues(t, 5, got["duration"])
	assert.Equal(t, "16:9", got["ratio"])
}

func TestTaskDataViewPrefersTheArchivedVideo(t *testing.T) {
	task := polledTask(t, FormatArk, "dreamina-seedance-2-5-260628-max", arkPollBody)
	task.PrivateData.ResultURL = "https://oss/permanent.mp4"
	assert.Equal(t, "https://oss/permanent.mp4", taskDataView(t, task)["result_url"])
}

func TestPromptAndVideoURL(t *testing.T) {
	prompt, url := PromptAndVideoURL(polledTask(t, FormatSLS, "dreamina-seedance-2-5-260628-max", dengjiaPollBody))
	assert.Equal(t, "a cat", prompt)
	assert.Equal(t, "https://x/v.mp4", url)

	failed := &model.Task{Status: model.TaskStatusFailure, FailReason: "audio is too short", Data: []byte(`{"description":"a dog","result_url":"audio is too short"}`)}
	prompt, url = PromptAndVideoURL(failed)
	assert.Equal(t, "a dog", prompt)
	assert.Empty(t, url)
}

func TestTaskDataViewOfUnfinishedAndFailedTasks(t *testing.T) {
	keys := slices.Sorted(maps.Keys(taskDataView(t, polledTask(t, FormatSLS, "doubao-seedance-2-5", slsPollBody))))
	estimate := &model.TaskBillingContext{TieredSnapshot: &billingexpr.BillingSnapshot{UsageFacts: map[string]any{"tokens": 240187.5}}}

	t.Run("failed dreamina", func(t *testing.T) {
		task := polledTask(t, FormatSLS, "dreamina-seedance-2-5-260628-max",
			`{"code":"success","data":{"status":"FAILURE","progress":"100%","result_url":"audio is too short","fail_reason":"audio is too short"}}`)
		task.Status, task.FailReason, task.PrivateData.ResultURL = model.TaskStatusFailure, "audio is too short", ""
		task.PrivateData.BillingContext = estimate
		got := taskDataView(t, task)
		assert.Equal(t, keys, slices.Sorted(maps.Keys(got)))
		assert.Equal(t, "", got["result_url"], "the gateway puts the error text in result_url")
		assert.Equal(t, "failed", got["status"])
		assert.Equal(t, "audio is too short", got["fail_reason"])
		assert.EqualValues(t, 0, got["total_tokens"], "the submit-time estimate is not usage")
		assert.Equal(t, map[string]any{}, ArkTaskObject(task)["usage"])
	})

	t.Run("before the first poll", func(t *testing.T) {
		task := &model.Task{TaskID: "task_public", Platform: "500", Status: model.TaskStatusSubmitted, Progress: "0%", SubmitTime: 1000}
		task.Properties.OriginModelName = "dreamina-seedance-2-5-260628-max"
		task.PrivateData.BillingContext = estimate
		task.Data = []byte(`{"id":"task_upstream","task_id":"task_upstream","object":"video","model":"m","status":"queued","progress":0,"created_at":1}`)
		got := taskDataView(t, task)
		assert.Equal(t, keys, slices.Sorted(maps.Keys(got)))
		assert.Equal(t, "queued", got["status"])
		assert.EqualValues(t, 0, got["total_tokens"])
		assert.NotContains(t, string(TaskDataView(task)), "task_upstream", "the upstream task id is private")
	})

	t.Run("an official terminal status is kept", func(t *testing.T) {
		task := polledTask(t, FormatArk, "doubao-seedance-2-5-260628", `{"id":"cgt-1","status":"expired"}`)
		task.Status, task.PrivateData.ResultURL = model.TaskStatusFailure, ""
		assert.Equal(t, "expired", taskDataView(t, task)["status"])
		assert.Equal(t, "expired", ArkTaskObject(task)["status"])
	})

	t.Run("unreadable data still renders", func(t *testing.T) {
		task := &model.Task{TaskID: "task_public", Status: model.TaskStatusQueued}
		assert.Equal(t, keys, slices.Sorted(maps.Keys(taskDataView(t, task))))
	})
}
