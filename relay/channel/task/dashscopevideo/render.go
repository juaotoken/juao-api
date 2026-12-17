package dashscopevideo

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// dashScopeTimeLayout is the timestamp layout DashScope uses in task output.
const dashScopeTimeLayout = "2006-01-02 15:04:05.000"

var beijing = time.FixedZone("CST", 8*3600)

func formatTime(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).In(beijing).Format(dashScopeTimeLayout)
}

// SubmitResponse renders a successful submit in DashScope format.
func SubmitResponse(requestID, taskID string) map[string]any {
	return map[string]any{
		"request_id": requestID,
		"output": map[string]any{
			"task_id":     taskID,
			"task_status": "PENDING",
		},
	}
}

// taskStatus maps the host task status to the DashScope vocabulary.
func taskStatus(task *model.Task, snapshot taskSnapshot) string {
	switch task.Status {
	case model.TaskStatusNotStart, model.TaskStatusSubmitted, model.TaskStatusQueued:
		return "PENDING"
	case model.TaskStatusInProgress:
		return "RUNNING"
	case model.TaskStatusSuccess:
		return "SUCCEEDED"
	case model.TaskStatusFailure:
		if snapshot.TaskStatus == "CANCELED" {
			return "CANCELED"
		}
		return "FAILED"
	}
	return "UNKNOWN"
}

// TaskResponse renders GET /api/v1/tasks/{task_id} in DashScope format from
// the stored task. The task ID is the platform's public ID; upstream IDs and
// gateway fields never appear.
func TaskResponse(task *model.Task, requestID string) map[string]any {
	snapshot := snapshotOf(task)
	status := taskStatus(task, snapshot)
	output := map[string]any{
		"task_id":     task.TaskID,
		"task_status": status,
	}
	if value := formatTime(task.SubmitTime); value != "" {
		output["submit_time"] = value
	}
	if value := formatTime(task.StartTime); value != "" {
		output["scheduled_time"] = value
	}
	if status == "SUCCEEDED" || status == "FAILED" || status == "CANCELED" {
		if value := formatTime(task.FinishTime); value != "" {
			output["end_time"] = value
		}
	}
	if snapshot.OrigPrompt != "" {
		output["orig_prompt"] = snapshot.OrigPrompt
	}
	if snapshot.ActualPrompt != "" {
		output["actual_prompt"] = snapshot.ActualPrompt
	}
	response := map[string]any{"request_id": requestID, "output": output}
	switch status {
	case "SUCCEEDED":
		if videoURL := task.GetResultURL(); videoURL != "" {
			output["video_url"] = videoURL
		}
		if snapshot.LastFrameURL != "" {
			output["last_frame_url"] = snapshot.LastFrameURL
		}
		if snapshot.OutputFormat != "" {
			output["output_format"] = snapshot.OutputFormat
		}
		if len(snapshot.Usage) > 0 {
			response["usage"] = snapshot.Usage
		}
	case "FAILED", "CANCELED":
		// Only the official restatement stored at poll time is shown. A task
		// the host failed itself (poll limit, upstream 404) has no code, and
		// its host-side FailReason is not for users.
		code, message := snapshot.Code, snapshot.Message
		if code == "" {
			code, message = "InternalError", msgInternalError
		}
		output["code"] = code
		output["message"] = message
	}
	return response
}

// UnknownTaskResponse is DashScope's answer for a task ID it does not know.
func UnknownTaskResponse(taskID, requestID string) map[string]any {
	return map[string]any{
		"request_id": requestID,
		"output": map[string]any{
			"task_id":     taskID,
			"task_status": "UNKNOWN",
		},
	}
}

// ErrorResponse renders an error in DashScope format. An upstream error body
// in DashScope ({"code","message"}) or OpenAI ({"error":{...}}) shape keeps
// its code and message; local errors map the HTTP status to DashScope codes.
func ErrorResponse(status int, code, message, requestID string) map[string]any {
	if upstreamCode, upstreamMessage, ok := upstreamError(message); ok {
		if upstreamCode != "" {
			code = upstreamCode
		}
		message = upstreamMessage
	}
	if code == "" || strings.Contains(code, "_") {
		code = errorCode(status, code)
	}
	return map[string]any{
		"request_id": requestID,
		"code":       code,
		"message":    message,
	}
}

func upstreamError(message string) (string, string, bool) {
	trimmed := strings.TrimSpace(message)
	if !strings.HasPrefix(trimmed, "{") {
		return "", "", false
	}
	var body struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
		Error   *struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := common.Unmarshal([]byte(trimmed), &body); err != nil {
		return "", "", false
	}
	if body.Error != nil && body.Error.Message != "" {
		code, _ := body.Error.Code.(string)
		return code, body.Error.Message, true
	}
	if body.Message != "" {
		code, _ := body.Code.(string)
		return code, body.Message, true
	}
	return "", "", false
}

// errorCode maps a status to the DashScope error code family. Host error
// codes (snake_case) are replaced; DashScope codes are CamelCase.
func errorCode(status int, hostCode string) string {
	switch {
	case hostCode == "insufficient_user_quota" || hostCode == "pre_consume_token_quota_failed":
		return "Arrearage"
	case hostCode == "model_not_found":
		return "ModelNotFound"
	case status == http.StatusBadRequest:
		return "InvalidParameter"
	case status == http.StatusUnauthorized:
		return "InvalidApiKey"
	case status == http.StatusForbidden:
		return "AccessDenied"
	case status == http.StatusNotFound:
		return "ModelNotFound"
	case status == http.StatusTooManyRequests:
		return "Throttling"
	}
	return "InternalError"
}
