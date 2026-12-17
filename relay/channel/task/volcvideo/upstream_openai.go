package volcvideo

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Upstream wire formats, selected by the channel's Other field. Both formats
// submit the same Volcengine-native body to {base}/v1/video/generations and
// poll GET {base}/v1/video/generations/{id}; they differ in the poll body.
const (
	// FormatSLS is the {"code":"success","data":{...}} poll envelope of
	// lm.sls.cn and apihub.dengjia-ai.com. It is the default.
	FormatSLS = "sls"
	// FormatOpenAIVideo is the OpenAI video-generation poll object of
	// tokease.cn: {"object":"video.generation","status":"completed",
	// "output":{"video_url":...},"usage":{"total_tokens":...}}.
	FormatOpenAIVideo = "tokease-openai-video"
)

func upstreamFormat(value string) string {
	if strings.TrimSpace(value) == FormatOpenAIVideo {
		return FormatOpenAIVideo
	}
	return FormatSLS
}

// openAIVideoPoll is the OpenAI video-generation poll object.
type openAIVideoPoll struct {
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
		data.FailReason = p.errorMessage()
	default:
		data.Status = p.Status
	}
	return data
}

// errorMessage reads error as {"message":...} or a bare string.
func (p openAIVideoPoll) errorMessage() string {
	switch common.GetJsonType(p.Error) {
	case "object":
		var detail struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		if common.Unmarshal(p.Error, &detail) == nil {
			if detail.Message != "" {
				return detail.Message
			}
			return detail.Code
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
