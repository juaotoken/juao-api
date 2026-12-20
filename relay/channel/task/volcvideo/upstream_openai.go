package volcvideo

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Upstream wire formats, selected by the channel's Other field. Every format
// receives the same Volcengine-native body. SLS and tokease submit to
// {base}/v1/video/generations and poll {base}/v1/video/generations/{id}, and
// differ in the poll body; Ark uses its own task path (see upstream_ark.go).
const (
	// FormatSLS is the {"code":"success","data":{...}} poll envelope of
	// lm.sls.cn and apihub.dengjia-ai.com. It is the default.
	FormatSLS = "sls"
	// FormatOpenAIVideo is the OpenAI video-generation poll object of
	// tokease.cn: {"object":"video.generation","status":"completed",
	// "output":{"video_url":...},"usage":{"total_tokens":...}}.
	FormatOpenAIVideo = "tokease-openai-video"
	// FormatArk is Volcengine Ark's own task API, also served by resellers
	// such as tp-api.chinadatapay.com: submit and poll on
	// {base}/api/v3/contents/generations/tasks, poll body is the Ark task
	// object ({"id","status":"succeeded","content":{"video_url"},"usage"}).
	FormatArk = "ark"
	// formatOpenAIVideoLegacy is the value saved before the protocol was
	// renamed; channels configured with it keep using the tokease protocol.
	formatOpenAIVideoLegacy = "openai-video"
)

// Client-visible failure reasons of tokease tasks. The upstream's own wording
// (gateway names, plugin traces, vendor codes) is logged server-side only.
const (
	msgFailedSensitive = "The request or the generated video may contain sensitive information."
	msgFailedGeneric   = "Video generation failed. Please try again later or contact support."
)

func upstreamFormat(value string) string {
	switch strings.TrimSpace(value) {
	case FormatOpenAIVideo, formatOpenAIVideoLegacy:
		return FormatOpenAIVideo
	case FormatArk:
		return FormatArk
	}
	return FormatSLS
}

// pluginState is persisted on the task at submit so polling knows which
// upstream protocol the task was sent with, and the Ark API can report the
// parameters the client asked for (see arkRequest).
type pluginState struct {
	Format  string      `json:"format"`
	Request *arkRequest `json:"request,omitempty"`
}

// taskFormat reads the protocol recorded at submit; known is false for tasks
// submitted before it was recorded.
func taskFormat(task *model.Task) (format string, known bool) {
	if task == nil || len(task.PrivateData.PluginState) == 0 {
		return "", false
	}
	var state pluginState
	if common.Unmarshal(task.PrivateData.PluginState, &state) != nil || state.Format == "" {
		return "", false
	}
	return upstreamFormat(state.Format), true
}

// openAIPollFor decodes body as a tokease OpenAI poll object when the task
// uses that protocol. For tasks without a recorded protocol the shape decides,
// and only an explicit "object":"video.generation" counts, so an SLS error
// body such as {"status":"error"} is never mistaken for it.
func openAIPollFor(task *model.Task, body []byte) (openAIVideoPoll, bool) {
	format, known := taskFormat(task)
	if known && format != FormatOpenAIVideo {
		return openAIVideoPoll{}, false
	}
	poll, ok := decodeOpenAIVideoPoll(body)
	if !ok {
		return openAIVideoPoll{}, false
	}
	if !known && poll.Object != "video.generation" {
		return openAIVideoPoll{}, false
	}
	return poll, true
}

// publicFailureReason restates an upstream failure without its wording.
func publicFailureReason(raw string) string {
	if strings.TrimSpace(raw) == "" {
		// No upstream reason: the caller's default ("task failed") applies.
		return ""
	}
	text := strings.ToLower(raw)
	for _, word := range []string{"sensitive", "inappropriate", "risk", "审核", "敏感", "违规", "不合规"} {
		if strings.Contains(text, word) {
			return msgFailedSensitive
		}
	}
	return msgFailedGeneric
}

// openAIVideoPoll is the OpenAI video-generation poll object.
type openAIVideoPoll struct {
	Object   string     `json:"object"`
	Status   string     `json:"status"`
	Progress tokenCount `json:"progress"`
	Output   struct {
		VideoURL string `json:"video_url"`
	} `json:"output"`
	Content struct {
		VideoURL     string `json:"video_url"`
		LastFrameURL string `json:"last_frame_url"`
	} `json:"content"`
	Metadata struct {
		LastFrameURL string `json:"last_frame_url"`
	} `json:"metadata"`
	Error json.RawMessage `json:"error"`
	Usage struct {
		CompletionTokens tokenCount `json:"completion_tokens"`
		TotalTokens      tokenCount `json:"total_tokens"`
	} `json:"usage"`
	Duration   tokenCount `json:"duration"`
	Resolution string     `json:"resolution"`
	Ratio      string     `json:"ratio"`
}

// decodeOpenAIVideoPoll recognizes the OpenAI poll object by its shape: a
// top-level string status and no "code" field. Gateway error envelopes such
// as {"code":"task_not_exist",...} keep going through the Volcengine-native
// path, so they surface as poll errors for both formats.
func decodeOpenAIVideoPoll(body []byte) (openAIVideoPoll, bool) {
	var probe map[string]json.RawMessage
	if err := common.Unmarshal(body, &probe); err != nil {
		return openAIVideoPoll{}, false
	}
	if _, hasCode := probe["code"]; hasCode {
		return openAIVideoPoll{}, false
	}
	if common.GetJsonType(probe["status"]) != "string" {
		return openAIVideoPoll{}, false
	}
	var poll openAIVideoPoll
	if err := common.Unmarshal(body, &poll); err != nil {
		return openAIVideoPoll{}, false
	}
	return poll, true
}

// volcData maps the OpenAI poll object onto the Volcengine-native data
// object, so status mapping, billing facts and the stored snapshot stay the
// same for every upstream format.
func (p openAIVideoPoll) volcData() pollData {
	data := pollData{
		Progress:    strconv.Itoa(min(p.Progress.Int(), 100)) + "%",
		ResultURL:   p.Output.VideoURL,
		TotalTokens: p.Usage.TotalTokens,
		Resolution:  p.Resolution,
	}
	if data.ResultURL == "" {
		data.ResultURL = p.Content.VideoURL
	}
	if data.TotalTokens == 0 {
		data.TotalTokens = p.Usage.CompletionTokens
	}
	switch strings.ToLower(strings.TrimSpace(p.Status)) {
	case "queued", "pending", "submitted":
		data.Status = "QUEUED"
	case "in_progress", "processing", "running":
		data.Status = "IN_PROGRESS"
	case "completed", "succeeded", "success":
		data.Status = "SUCCESS"
		data.Progress = "100%"
	case "failed", "cancelled", "canceled", "expired":
		data.Status = "FAILURE"
		data.FailReason = publicFailureReason(p.rawFailure())
	default:
		data.Status = p.Status
	}
	return data
}

// rawFailure is the upstream's own failure text (code and message, or a bare
// string). It is for the server log and classification only.
func (p openAIVideoPoll) rawFailure() string {
	switch common.GetJsonType(p.Error) {
	case "object":
		var detail struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		if common.Unmarshal(p.Error, &detail) == nil {
			return strings.TrimSpace(detail.Code + " " + detail.Message)
		}
	case "string":
		var message string
		if common.Unmarshal(p.Error, &message) == nil {
			return message
		}
	}
	return ""
}

// snapshot is the stored task data in the same field names SLS tasks use.
// The upstream task ID and model name are never included: users must not be
// able to tell which upstream served the task.
func (p openAIVideoPoll) snapshot(task *model.Task) map[string]any {
	data := p.volcData()
	out := map[string]any{"status": data.Status, "progress": data.Progress}
	if data.ResultURL != "" {
		out["result_url"] = data.ResultURL
	}
	lastFrame := p.Content.LastFrameURL
	if lastFrame == "" {
		lastFrame = p.Metadata.LastFrameURL
	}
	if lastFrame != "" {
		out["last_frame_url"] = lastFrame
	}
	if data.FailReason != "" {
		out["fail_reason"] = data.FailReason
	}
	if seconds := p.Duration.Int(); seconds > 0 {
		out["duration"] = seconds
	}
	if p.Resolution != "" {
		out["resolution"] = p.Resolution
	}
	if p.Ratio != "" {
		out["ratio"] = p.Ratio
	}
	if tokens := data.TotalTokens.Int(); tokens > 0 {
		out["total_tokens"] = tokens
	}
	if task != nil && task.Properties.OriginModelName != "" {
		out["model"] = task.Properties.OriginModelName
	}
	return out
}
