package volcvideo

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// arkTasksPath is Ark's video task endpoint: POST to submit, GET /{id} to poll.
const arkTasksPath = "/api/v3/contents/generations/tasks"

// arkResellerFields are what a reseller gateway adds next to the Ark task
// object (its own task id and the Ark id it wraps). They are not Ark fields
// and are never stored or shown to users.
var arkResellerFields = []string{"task_id", "upstream_id"}

// arkTaskPoll is the Ark task object returned by GET {base}/api/v3/contents/generations/tasks/{id}.
type arkTaskPoll struct {
	Status  string `json:"status"`
	Content struct {
		VideoURL     string `json:"video_url"`
		LastFrameURL string `json:"last_frame_url"`
	} `json:"content"`
	Usage struct {
		CompletionTokens tokenCount `json:"completion_tokens"`
		TotalTokens      tokenCount `json:"total_tokens"`
	} `json:"usage"`
	Resolution string          `json:"resolution"`
	Error      json.RawMessage `json:"error"`
}

// isArkTask reports whether the task was submitted with the Ark protocol.
// Tasks without a recorded protocol predate it and are never Ark.
func isArkTask(task *model.Task) bool {
	format, known := taskFormat(task)
	return known && format == FormatArk
}

// decodeArkPoll reads an Ark poll body. A body without a string status is an
// error envelope ({"error":{"code":"ResourceNotFound",...}}); it is returned as
// a poll error so the host's retry and failure accounting applies.
func decodeArkPoll(body []byte) (arkTaskPoll, error) {
	var poll arkTaskPoll
	if err := common.Unmarshal(body, &poll); err != nil {
		return arkTaskPoll{}, fmt.Errorf("invalid poll response: %w", err)
	}
	if strings.TrimSpace(poll.Status) == "" {
		if detail := poll.errorText(); detail != "" {
			return arkTaskPoll{}, fmt.Errorf("upstream poll error: %s", detail)
		}
		return arkTaskPoll{}, fmt.Errorf("upstream poll error: missing status")
	}
	return poll, nil
}

// errorText is the Ark error as "code: message".
func (p arkTaskPoll) errorText() string {
	if common.GetJsonType(p.Error) != "object" {
		return ""
	}
	var detail struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if common.Unmarshal(p.Error, &detail) != nil {
		return ""
	}
	code, message := strings.TrimSpace(detail.Code), strings.TrimSpace(detail.Message)
	switch {
	case code != "" && message != "":
		return code + ": " + message
	case code != "":
		return code
	default:
		return message
	}
}

// volcData maps the Ark task onto the Volcengine-native data object, so status
// mapping and billing facts are shared with the other upstream formats.
func (p arkTaskPoll) volcData() pollData {
	data := pollData{
		ResultURL:   p.Content.VideoURL,
		TotalTokens: p.Usage.TotalTokens,
		Resolution:  p.Resolution,
	}
	if data.TotalTokens == 0 {
		data.TotalTokens = p.Usage.CompletionTokens
	}
	status := strings.ToLower(strings.TrimSpace(p.Status))
	switch status {
	case "queued":
		data.Status, data.Progress = "QUEUED", "10%"
	case "running":
		data.Status, data.Progress = "IN_PROGRESS", "50%"
	case "succeeded":
		data.Status, data.Progress = "SUCCESS", "100%"
	case "failed", "expired", "cancelled":
		data.Status, data.Progress = "FAILURE", "100%"
		// Ark's own error wording is what the official API shows; without
		// one the terminal status itself is the reason.
		data.FailReason = p.errorText()
		if data.FailReason == "" {
			data.FailReason = status
		}
	default:
		data.Status = p.Status
	}
	return data
}

// arkSnapshot is the stored task data: the Ark task object as returned, with
// the platform task id in "id" and the reseller's own identifiers removed.
// nil keeps the host snapshot when the body is not a JSON object.
func arkSnapshot(task *model.Task, body []byte) []byte {
	var object map[string]any
	if common.Unmarshal(body, &object) != nil || object == nil {
		return nil
	}
	for _, field := range arkResellerFields {
		delete(object, field)
	}
	delete(object, "id")
	if task != nil && task.TaskID != "" {
		object["id"] = task.TaskID
	}
	out, err := common.Marshal(object)
	if err != nil {
		return nil
	}
	return out
}
