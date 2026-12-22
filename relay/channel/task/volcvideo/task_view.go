package volcvideo

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// taskSnapshot reads the stored task data of any upstream: the shared snapshot
// fields, or the official Ark task object (content, usage, created_at).
type taskSnapshot struct {
	Status         string     `json:"status"`
	Model          string     `json:"model"`
	Description    string     `json:"description"`
	ResultURL      string     `json:"result_url"`
	LastFrameURL   string     `json:"last_frame_url"`
	FailReason     string     `json:"fail_reason"`
	TotalTokens    tokenCount `json:"total_tokens"`
	Resolution     string     `json:"resolution"`
	Ratio          string     `json:"ratio"`
	Duration       tokenCount `json:"duration"`
	VideoCreatedAt tokenCount `json:"video_created_at"`
	VideoUpdatedAt tokenCount `json:"video_updated_at"`
	Seed           *int64     `json:"seed"`
	GenerateAudio  *bool      `json:"generate_audio"`

	Content struct {
		VideoURL     string `json:"video_url"`
		LastFrameURL string `json:"last_frame_url"`
	} `json:"content"`
	Usage struct {
		CompletionTokens tokenCount `json:"completion_tokens"`
		TotalTokens      tokenCount `json:"total_tokens"`
	} `json:"usage"`
}

func readTaskSnapshot(task *model.Task) taskSnapshot {
	var snapshot taskSnapshot
	if len(task.Data) > 0 {
		_ = common.Unmarshal(task.Data, &snapshot)
	}
	return snapshot
}

// taskTotalTokens is the billing token count of a succeeded task. Dreamina
// tasks stored before the snapshot kept it fall back to the tokens the
// settlement charged; an unfinished task only has an estimate there, so it
// reports none.
func taskTotalTokens(task *model.Task, snapshot taskSnapshot) int {
	for _, tokens := range []tokenCount{snapshot.TotalTokens, snapshot.Usage.TotalTokens, snapshot.Usage.CompletionTokens} {
		if tokens > 0 {
			return tokens.Int()
		}
	}
	if billing := task.PrivateData.BillingContext; task.Status == model.TaskStatusSuccess && billing != nil && billing.TieredSnapshot != nil {
		if tokens, ok := billing.TieredSnapshot.UsageFacts["tokens"].(float64); ok {
			return max(common.QuotaRound(tokens), 0)
		}
	}
	return 0
}

// TaskDataView is the "data" object clients read on GET
// /v1/video/generations/{id} and in its callback. Upstreams report different
// fields in different places; this renders one shape for all of them, with
// every field always present ("" or 0 when unknown). status uses Ark's official
// vocabulary (succeeded, failed, ...); the enclosing response keeps the
// gateway's own (SUCCESS, FAILURE, ...), which clients poll on. An Ark-protocol task
// additionally keeps the official Ark fields its clients already read.
func TaskDataView(task *model.Task) json.RawMessage {
	snapshot := readTaskSnapshot(task)
	request := taskArkRequest(task)

	resultURL := firstText(snapshot.ResultURL, snapshot.Content.VideoURL)
	if task.Status == model.TaskStatusSuccess {
		resultURL = firstText(resultURL, task.PrivateData.ResultURL)
	}
	if !strings.HasPrefix(resultURL, "http") {
		// dengjia repeats the error text here on failure.
		resultURL = ""
	}
	failReason := snapshot.FailReason
	if task.Status == model.TaskStatusFailure {
		failReason = firstText(failReason, task.FailReason)
	}
	duration := snapshot.Duration.Int()
	if duration == 0 && request.Duration != nil {
		duration = max(*request.Duration, 0)
	}
	createdAt := int64(snapshot.VideoCreatedAt)
	if createdAt == 0 {
		createdAt = task.SubmitTime
	}
	updatedAt := int64(snapshot.VideoUpdatedAt)
	if updatedAt == 0 {
		updatedAt = task.FinishTime
	}
	if updatedAt == 0 {
		updatedAt = max(task.UpdatedAt, createdAt)
	}

	view := map[string]any{}
	if isArkTask(task) {
		var official map[string]any
		if common.Unmarshal(task.Data, &official) == nil {
			maps.Copy(view, official)
		}
	}
	maps.Copy(view, map[string]any{
		"status":           officialTaskStatus(task, snapshot.Status),
		"progress":         task.Progress,
		"model":            firstText(snapshot.Model, task.Properties.OriginModelName),
		"description":      firstText(snapshot.Description, request.Prompt),
		"result_url":       resultURL,
		"last_frame_url":   firstText(snapshot.LastFrameURL, snapshot.Content.LastFrameURL),
		"fail_reason":      failReason,
		"total_tokens":     taskTotalTokens(task, snapshot),
		"resolution":       firstText(strings.ToLower(snapshot.Resolution), request.Resolution),
		"ratio":            firstText(snapshot.Ratio, request.Ratio),
		"duration":         duration,
		"video_created_at": createdAt,
		"video_updated_at": updatedAt,
	})
	data, err := common.Marshal(view)
	if err != nil {
		return task.Data
	}
	return data
}
