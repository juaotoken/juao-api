package volcvideo

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// ArkTasksPath is the Volcengine Ark video task API path. The gateway serves it
// to clients (POST to submit, GET /{id}, GET list) with Ark's own request and
// response shapes, and the Ark upstream protocol calls the same path upstream.
const ArkTasksPath = arkTasksPath

// Ark's defaults for the task fields an upstream that does not speak Ark
// (SLS, tokease, dengjia) never reports. They describe what Ark itself returns
// for a request that leaves the field unset.
const (
	arkDefaultResolution            = "720p"
	arkDefaultRatio                 = "adaptive"
	arkDefaultDuration              = 5
	arkDefaultFramesPerSecond       = 24
	arkDefaultOutputFormat          = "mp4"
	arkDefaultSeed                  = -1
	arkDefaultServiceTier           = "default"
	arkDefaultExecutionExpiresAfter = 172800
)

// arkRequest is what the client asked for, recorded at submit so the task views
// can report it when the upstream does not echo it back.
type arkRequest struct {
	Prompt                string `json:"prompt,omitempty"`
	Resolution            string `json:"resolution,omitempty"`
	Ratio                 string `json:"ratio,omitempty"`
	Duration              *int   `json:"duration,omitempty"`
	GenerateAudio         *bool  `json:"generate_audio,omitempty"`
	OutputFormat          string `json:"output_format,omitempty"`
	Seed                  *int64 `json:"seed,omitempty"`
	Draft                 *bool  `json:"draft,omitempty"`
	ServiceTier           string `json:"service_tier,omitempty"`
	ExecutionExpiresAfter *int64 `json:"execution_expires_after,omitempty"`
	Priority              *int64 `json:"priority,omitempty"`
}

// arkRequestFrom copies the Ark-visible parameters of a submit body. Values of
// the wrong JSON type are skipped, as Ark would reject them anyway.
func arkRequestFrom(body map[string]any) *arkRequest {
	if body == nil {
		return nil
	}
	request := &arkRequest{Prompt: requestPrompt(body)}
	text := func(key string) string {
		value, _ := body[key].(string)
		return strings.TrimSpace(value)
	}
	integer := func(key string) *int64 {
		number, ok := body[key].(float64)
		if !ok || number != float64(int64(number)) {
			return nil
		}
		value := int64(number)
		return &value
	}
	boolean := func(key string) *bool {
		value, ok := body[key].(bool)
		if !ok {
			return nil
		}
		return &value
	}
	if tier, recognized := normalizeResolution(text("resolution")); recognized {
		request.Resolution = tier
	}
	request.Ratio = text("ratio")
	if seconds := integer("duration"); seconds != nil {
		value := int(*seconds)
		request.Duration = &value
	}
	request.GenerateAudio = boolean("generate_audio")
	request.OutputFormat = text("output_format")
	request.Seed = integer("seed")
	request.Draft = boolean("draft")
	request.ServiceTier = text("service_tier")
	request.ExecutionExpiresAfter = integer("execution_expires_after")
	request.Priority = integer("priority")
	return request
}

// requestPrompt joins the text items of the content array.
func requestPrompt(body map[string]any) string {
	content, _ := body["content"].([]any)
	var texts []string
	for _, item := range content {
		part, _ := item.(map[string]any)
		if text, _ := part["text"].(string); strings.TrimSpace(text) != "" {
			texts = append(texts, strings.TrimSpace(text))
		}
	}
	return strings.Join(texts, "\n")
}

// taskArkRequest reads the request recorded at submit; tasks submitted before
// it was recorded have none and get Ark's defaults.
func taskArkRequest(task *model.Task) arkRequest {
	if task == nil || len(task.PrivateData.PluginState) == 0 {
		return arkRequest{}
	}
	var state pluginState
	if common.Unmarshal(task.PrivateData.PluginState, &state) != nil || state.Request == nil {
		return arkRequest{}
	}
	return *state.Request
}

// arkStatus maps the platform task status to Ark's vocabulary.
func arkStatus(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSuccess:
		return "succeeded"
	case model.TaskStatusFailure:
		return "failed"
	case model.TaskStatusInProgress:
		return "running"
	default:
		return "queued"
	}
}

// officialTaskStatus is the task's status in Ark's vocabulary. The platform
// only knows "failed", so an upstream "expired" or "cancelled" is kept.
func officialTaskStatus(task *model.Task, upstreamStatus string) string {
	status := arkStatus(task.Status)
	if status == "failed" && (upstreamStatus == "expired" || upstreamStatus == "cancelled") {
		return upstreamStatus
	}
	return status
}

// ArkStatusFilter maps an Ark list filter.status value to the platform
// statuses it selects. ok is false for a value Ark does not define. Ark's
// "cancelled" selects nothing: the gateway never cancels a task.
func ArkStatusFilter(value string) (statuses []model.TaskStatus, ok bool) {
	switch value {
	case "queued":
		return []model.TaskStatus{model.TaskStatusNotStart, model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusUnknown}, true
	case "running":
		return []model.TaskStatus{model.TaskStatusInProgress}, true
	case "succeeded":
		return []model.TaskStatus{model.TaskStatusSuccess}, true
	case "failed":
		return []model.TaskStatus{model.TaskStatusFailure}, true
	case "cancelled":
		return []model.TaskStatus{}, true
	}
	return nil, false
}

// ArkTaskObject renders a Volcengine Video task as the Ark task object
// (GET /api/v3/contents/generations/tasks/{id}). Every field is first derived
// from the stored snapshot, the client's request and Ark's defaults; an
// Ark-protocol task then overlays the official object the upstream returned,
// so its values win and the field set is complete even before the first poll.
// The platform task id, status and video URL are authoritative.
func ArkTaskObject(task *model.Task) map[string]any {
	object := derivedArkObject(task)
	if isArkTask(task) {
		var official map[string]any
		if common.Unmarshal(task.Data, &official) == nil {
			for key, value := range official {
				object[key] = value
			}
		}
	}

	object["id"] = task.TaskID
	upstreamStatus, _ := object["status"].(string)
	object["status"] = officialTaskStatus(task, upstreamStatus)
	switch arkStatus(task.Status) {
	case "succeeded":
		content, _ := object["content"].(map[string]any)
		if content == nil {
			content = map[string]any{}
		}
		if url := task.GetResultURL(); url != "" {
			content["video_url"] = url
		}
		object["content"] = content
		delete(object, "error")
	case "failed":
		if _, present := object["error"].(map[string]any); !present {
			object["error"] = arkTaskError(task.FailReason)
		}
		delete(object, "content")
	default:
		delete(object, "content")
		delete(object, "error")
	}
	return object
}

// derivedArkObject builds the Ark task object of a task whose upstream does
// not speak Ark, from the stored poll snapshot, the recorded request and
// Ark's defaults.
func derivedArkObject(task *model.Task) map[string]any {
	snapshot := readTaskSnapshot(task)
	request := taskArkRequest(task)
	if snapshot.Seed != nil {
		request.Seed = snapshot.Seed
	}
	if snapshot.GenerateAudio != nil {
		request.GenerateAudio = snapshot.GenerateAudio
	}

	createdAt := task.SubmitTime
	if createdAt == 0 {
		createdAt = task.CreatedAt
	}
	updatedAt := task.UpdatedAt
	if task.FinishTime > updatedAt {
		updatedAt = task.FinishTime
	}
	object := map[string]any{
		"model":      task.Properties.OriginModelName,
		"created_at": createdAt,
		"updated_at": max(updatedAt, createdAt),
		"usage":      map[string]any{},
	}
	if tokens := taskTotalTokens(task, snapshot); tokens > 0 {
		object["usage"] = map[string]any{"completion_tokens": tokens, "total_tokens": tokens}
	}
	if snapshot.LastFrameURL != "" {
		object["content"] = map[string]any{"last_frame_url": snapshot.LastFrameURL}
	}

	object["resolution"] = firstText(strings.ToLower(snapshot.Resolution), request.Resolution, arkDefaultResolution)
	object["ratio"] = firstText(snapshot.Ratio, request.Ratio, arkDefaultRatio)
	duration := arkDefaultDuration
	if request.Duration != nil && *request.Duration > 0 {
		duration = *request.Duration
	}
	if seconds := snapshot.Duration.Int(); seconds > 0 {
		duration = seconds
	}
	object["duration"] = duration
	object["framespersecond"] = arkDefaultFramesPerSecond
	object["generate_audio"] = boolOr(request.GenerateAudio, true)
	object["output_format"] = firstText(request.OutputFormat, arkDefaultOutputFormat)
	object["seed"] = intOr(request.Seed, arkDefaultSeed)
	object["draft"] = boolOr(request.Draft, false)
	object["service_tier"] = firstText(request.ServiceTier, arkDefaultServiceTier)
	object["execution_expires_after"] = intOr(request.ExecutionExpiresAfter, arkDefaultExecutionExpiresAfter)
	object["priority"] = intOr(request.Priority, 0)
	return object
}

// arkTaskError describes a failed task the upstream did not report in Ark's
// vocabulary.
func arkTaskError(reason string) map[string]any {
	message := strings.TrimSpace(reason)
	if message == "" {
		message = "The video generation task failed."
	}
	code := "InternalServiceError"
	if publicFailureReason(message) == msgFailedSensitive {
		code = "OutputVideoSensitiveContentDetected"
	}
	return map[string]any{"code": code, "message": message}
}

func firstText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func boolOr(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func intOr(value *int64, fallback int64) int64 {
	if value == nil {
		return fallback
	}
	return *value
}

// upstreamRequestIDSuffix matches the "Request id: ..." Ark and Ark resellers
// append to error messages; the gateway replaces it with its own id.
var upstreamRequestIDSuffix = regexp.MustCompile(`(?i)[\s.]*\(?request[ _]id:\s*[A-Za-z0-9_\-]+\)?\s*$`)

// arkErrorTypes is Ark's error "type" for each HTTP status.
var arkErrorTypes = map[int]string{
	http.StatusBadRequest:          "BadRequest",
	http.StatusUnauthorized:        "Unauthorized",
	http.StatusForbidden:           "Forbidden",
	http.StatusNotFound:            "NotFound",
	http.StatusConflict:            "Conflict",
	http.StatusTooManyRequests:     "TooManyRequests",
	http.StatusInternalServerError: "InternalServerError",
}

// arkParams names the request field an Ark InvalidParameter error points at,
// by the gateway's own validation error code.
var arkParams = map[string]string{
	"invalid_resolution":   "resolution",
	"invalid_duration":     "duration",
	"invalid_callback_url": "callback_url",
	"missing_model":        "model",
	"missing_content":      "content",
	"invalid_json":         "",
}

// ArkError renders a gateway or upstream error in Ark's error shape
// ({"error":{"code","message","param","type"}}) with the gateway's request
// id, and returns the HTTP status to answer with. An upstream error that is
// already an Ark error keeps its code, param and wording (minus the upstream
// request id); anything else is classified by status.
func ArkError(status int, code, message, requestID string) (int, map[string]any) {
	arkCode, param := "", ""
	text := strings.TrimSpace(message)
	if upstream, ok := parseArkErrorBody(text); ok {
		arkCode, param, text = upstream.Code, upstream.Param, upstream.Message
	}
	if arkCode == "" {
		arkCode = arkErrorCode(status, code, text)
		param = arkParams[code]
		if arkCode == "InvalidEndpointOrModel.NotFound" {
			text = arkModelNotFoundMessage(text)
		}
	}
	status = arkErrorStatus(arkCode, status)
	text = strings.TrimSpace(upstreamRequestIDSuffix.ReplaceAllString(text, ""))
	if text == "" {
		text = http.StatusText(status)
	}
	if requestID != "" {
		text = strings.TrimRight(text, ". ") + ". Request id: " + requestID
	}
	errorType := arkErrorTypes[status]
	if errorType == "" {
		errorType = strings.ReplaceAll(http.StatusText(status), " ", "")
	}
	return status, map[string]any{"error": map[string]any{
		"code": arkCode, "message": text, "param": param, "type": errorType,
	}}
}

type arkErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Param   string `json:"param"`
}

// parseArkErrorBody reads an upstream Ark error ({"error":{...}}) embedded in
// a gateway error message.
func parseArkErrorBody(message string) (arkErrorBody, bool) {
	start := strings.Index(message, "{")
	if start < 0 {
		return arkErrorBody{}, false
	}
	var envelope struct {
		Error *arkErrorBody `json:"error"`
	}
	if common.Unmarshal([]byte(message[start:]), &envelope) != nil || envelope.Error == nil || envelope.Error.Code == "" {
		return arkErrorBody{}, false
	}
	return *envelope.Error, true
}

// unavailableModelName finds the model a gateway "model not available" error
// names ("Model x is not available under group g", "...model x ...").
var unavailableModelName = regexp.MustCompile(`(?i)\bmodel\s+([A-Za-z0-9][\w.:/-]*)`)

// arkModelNotFoundMessage words an unavailable model the way Ark does, without
// the gateway's group or routing details.
func arkModelNotFoundMessage(message string) string {
	if strings.HasPrefix(message, "The model or endpoint ") {
		return message
	}
	if match := unavailableModelName.FindStringSubmatch(message); match != nil {
		return "The model or endpoint " + match[1] + " does not exist or you do not have access to it."
	}
	return "The model or endpoint does not exist or you do not have access to it."
}

// arkErrorCode classifies a gateway error into Ark's error codes.
func arkErrorCode(status int, code, message string) string {
	lower := strings.ToLower(message)
	switch {
	case status == http.StatusUnauthorized:
		return "AuthenticationError"
	case status == http.StatusForbidden && (strings.Contains(lower, "quota") || strings.Contains(message, "余额") || strings.Contains(message, "额度")):
		return "AccountOverdueError"
	case status == http.StatusForbidden:
		return "AccessDenied"
	case code == "ModelNotFound" || code == "model_not_found" || (status == http.StatusNotFound && strings.Contains(lower, "model")):
		return "InvalidEndpointOrModel.NotFound"
	case status == http.StatusNotFound:
		return "ResourceNotFound"
	case status == http.StatusTooManyRequests:
		return "RateLimitExceeded"
	case status == http.StatusConflict:
		return "Conflict"
	case status >= http.StatusInternalServerError:
		return "InternalServiceError"
	}
	return "InvalidParameter"
}

// arkErrorStatus is the HTTP status Ark answers an error code with.
func arkErrorStatus(code string, fallback int) int {
	switch {
	case code == "AuthenticationError":
		return http.StatusUnauthorized
	case code == "AccessDenied", code == "AccountOverdueError":
		return http.StatusForbidden
	case strings.HasSuffix(code, ".NotFound"), code == "ResourceNotFound":
		return http.StatusNotFound
	case strings.HasPrefix(code, "InvalidParameter"), strings.HasPrefix(code, "InvalidAction.NotSupported"):
		return http.StatusBadRequest
	case strings.HasPrefix(code, "RateLimitExceeded"):
		return http.StatusTooManyRequests
	case code == "InternalServiceError":
		return http.StatusInternalServerError
	}
	if fallback < http.StatusBadRequest {
		return http.StatusInternalServerError
	}
	return fallback
}

// ArkNotFound is Ark's answer for an unknown task id.
func ArkNotFound(taskID, requestID string) (int, map[string]any) {
	return ArkError(http.StatusNotFound, "", fmt.Sprintf("The specified resource `%s` is not found.", taskID), requestID)
}

// ArkDeleteNotSupported is the answer to DELETE on a task: the gateway does
// not cancel or delete tasks yet.
func ArkDeleteNotSupported(requestID string) (int, map[string]any) {
	status, body := ArkError(http.StatusBadRequest, "", "Cancelling or deleting video generation tasks is not supported yet (暂不支持取消或删除视频生成任务)", requestID)
	body["error"].(map[string]any)["code"] = "InvalidAction.NotSupported"
	return status, body
}
