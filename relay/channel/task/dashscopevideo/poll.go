package dashscopevideo

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// flexNumber decodes a JSON number or numeric string; anything else is 0.
type flexNumber float64

func (n *flexNumber) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*n = 0
		return nil
	}
	text := strings.Trim(string(data), `"`)
	text = strings.TrimSuffix(strings.TrimSpace(text), "s")
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = flexNumber(value)
	return nil
}

// dashScopeUsage is the usage object of a DashScope video task.
type dashScopeUsage struct {
	OutputVideoDuration flexNumber `json:"output_video_duration"`
	InputVideoDuration  flexNumber `json:"input_video_duration"`
	Duration            flexNumber `json:"duration"`
	SR                  flexNumber `json:"SR"`
	Ratio               string     `json:"ratio"`
	FPS                 flexNumber `json:"fps"`
	VideoCount          flexNumber `json:"video_count"`
}

// dashScopeTaskResponse is GET /api/v1/tasks/{task_id} in DashScope format.
type dashScopeTaskResponse struct {
	RequestID string `json:"request_id"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Output    *struct {
		TaskID        string `json:"task_id"`
		TaskStatus    string `json:"task_status"`
		VideoURL      string `json:"video_url"`
		LastFrameURL  string `json:"last_frame_url"`
		OrigPrompt    string `json:"orig_prompt"`
		ActualPrompt  string `json:"actual_prompt"`
		OutputFormat  string `json:"output_format"`
		SubmitTime    string `json:"submit_time"`
		ScheduledTime string `json:"scheduled_time"`
		EndTime       string `json:"end_time"`
		Code          string `json:"code"`
		Message       string `json:"message"`
	} `json:"output"`
	Usage *dashScopeUsage `json:"usage"`
}

// slsTaskResponse is GET /v1/video/generations/{task_id} on lm.sls.cn.
type slsTaskResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    *struct {
		Status       string     `json:"status"`
		Progress     string     `json:"progress"`
		ResultURL    string     `json:"result_url"`
		LastFrameURL string     `json:"last_frame_url"`
		FailReason   string     `json:"fail_reason"`
		Duration     flexNumber `json:"duration"`
		Resolution   string     `json:"resolution"`
		Ratio        string     `json:"ratio"`
		OutputFormat string     `json:"output_format"`
	} `json:"data"`
}

// taskSnapshot is the normalized, user-visible poll snapshot stored in
// task.Data for both upstream formats. It never carries the upstream
// gateway's own account, billing or task identifiers.
type taskSnapshot struct {
	Format       string         `json:"format"`
	TaskStatus   string         `json:"task_status"`
	VideoURL     string         `json:"video_url,omitempty"`
	LastFrameURL string         `json:"last_frame_url,omitempty"`
	OrigPrompt   string         `json:"orig_prompt,omitempty"`
	ActualPrompt string         `json:"actual_prompt,omitempty"`
	OutputFormat string         `json:"output_format,omitempty"`
	Code         string         `json:"code,omitempty"`
	Message      string         `json:"message,omitempty"`
	Usage        map[string]any `json:"usage,omitempty"`
}

// parsedPoll is the result of decoding one poll body in either format.
type parsedPoll struct {
	snapshot taskSnapshot
	// status is the DashScope task status vocabulary.
	status   string
	progress string
	// facts are the measured completion facts; nil until success.
	facts map[string]any
	// pollError is an envelope-level error (not a task failure).
	pollError string
	// upstreamFailure is the upstream's own failure text, kept for the server
	// log only; the snapshot carries the official restatement.
	upstreamFailure string
}

// parsePollBody decodes a poll body, detecting the format from its shape: an
// SLS body is a {"code","data"} envelope, a DashScope body carries "output".
func parsePollBody(body []byte) (*parsedPoll, bool) {
	var probe map[string]any
	if err := common.Unmarshal(body, &probe); err != nil {
		return nil, false
	}
	if _, hasOutput := probe["output"]; hasOutput {
		return parseDashScopePoll(body)
	}
	// A gateway may wrap the DashScope body as {"data":{"output":...}}; an SLS
	// envelope's data never carries "output".
	if data, ok := probe["data"].(map[string]any); ok {
		if _, hasOutput := data["output"]; hasOutput {
			inner, err := common.Marshal(data)
			if err != nil {
				return nil, false
			}
			return parseDashScopePoll(inner)
		}
	}
	if _, hasData := probe["data"]; hasData {
		return parseSLSPoll(body)
	}
	if code, _ := probe["code"].(string); code != "" {
		message, _ := probe["message"].(string)
		return &parsedPoll{pollError: strings.TrimSpace(code + ": " + message)}, true
	}
	return nil, false
}

func parseDashScopePoll(body []byte) (*parsedPoll, bool) {
	var response dashScopeTaskResponse
	if err := common.Unmarshal(body, &response); err != nil || response.Output == nil {
		return nil, false
	}
	output := response.Output
	status := strings.ToUpper(strings.TrimSpace(output.TaskStatus))
	result := &parsedPoll{
		status: status,
		snapshot: taskSnapshot{
			Format:       FormatDashScope,
			TaskStatus:   status,
			VideoURL:     output.VideoURL,
			LastFrameURL: output.LastFrameURL,
			OrigPrompt:   output.OrigPrompt,
			ActualPrompt: output.ActualPrompt,
			OutputFormat: output.OutputFormat,
		},
	}
	if status == "FAILED" || status == "CANCELED" {
		result.setFailure(output.Code, output.Message)
	}
	if usage := response.Usage; usage != nil {
		result.snapshot.Usage = dashScopeUsageMap(*usage)
		if status == "SUCCEEDED" {
			result.facts = dashScopeCompletionFacts(*usage)
		}
	}
	return result, true
}

func dashScopeUsageMap(usage dashScopeUsage) map[string]any {
	out := map[string]any{}
	setPositive := func(key string, value flexNumber) {
		if value > 0 {
			out[key] = float64(value)
		}
	}
	setPositive("output_video_duration", usage.OutputVideoDuration)
	setPositive("input_video_duration", usage.InputVideoDuration)
	setPositive("duration", usage.Duration)
	setPositive("SR", usage.SR)
	setPositive("fps", usage.FPS)
	setPositive("video_count", usage.VideoCount)
	if usage.Ratio != "" {
		out["ratio"] = usage.Ratio
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// dashScopeCompletionFacts returns the measured billing facts of a successful
// DashScope task. Values out of range are omitted so the submit-time estimate
// stays in place.
func dashScopeCompletionFacts(usage dashScopeUsage) map[string]any {
	facts := map[string]any{}
	output := float64(usage.OutputVideoDuration)
	input := float64(usage.InputVideoDuration)
	if output <= 0 && usage.Duration > 0 {
		output = float64(usage.Duration) - input
	}
	if validSeconds(output) && output > 0 {
		facts["output_seconds"] = output
	}
	if validSeconds(input) {
		facts["input_video_seconds"] = input
	}
	if resolution := resolutionFromSR(int(usage.SR)); resolution != "" {
		facts["resolution"] = resolution
	}
	if len(facts) == 0 {
		return nil
	}
	return facts
}

func parseSLSPoll(body []byte) (*parsedPoll, bool) {
	var response slsTaskResponse
	if err := common.Unmarshal(body, &response); err != nil {
		return nil, false
	}
	if response.Code != "success" || response.Data == nil {
		message := response.Message
		if message == "" {
			message = response.Code
		}
		return &parsedPoll{pollError: message}, true
	}
	data := response.Data
	status := slsStatus(data.Status)
	result := &parsedPoll{
		status:   status,
		progress: data.Progress,
		snapshot: taskSnapshot{
			Format:       FormatSLSV2,
			TaskStatus:   status,
			VideoURL:     data.ResultURL,
			LastFrameURL: data.LastFrameURL,
			OutputFormat: data.OutputFormat,
		},
	}
	if status == "FAILED" {
		result.setFailure("", data.FailReason)
	}
	resolution := strings.ToUpper(strings.TrimSpace(data.Resolution))
	seconds := float64(data.Duration)
	usage := map[string]any{}
	if validSeconds(seconds) && seconds > 0 {
		usage["output_video_duration"] = seconds
		usage["duration"] = seconds
	}
	if sr := srFromResolution(resolution); sr > 0 {
		usage["SR"] = float64(sr)
	}
	if data.Ratio != "" {
		usage["ratio"] = data.Ratio
	}
	if status == "SUCCEEDED" {
		usage["video_count"] = float64(1)
		facts := map[string]any{"input_video_seconds": float64(0)}
		if validSeconds(seconds) && seconds > 0 {
			facts["output_seconds"] = seconds
		}
		if srFromResolution(resolution) > 0 {
			facts["resolution"] = resolution
		}
		result.facts = facts
	}
	if len(usage) > 0 {
		result.snapshot.Usage = usage
	}
	return result, true
}

// slsStatus maps the SLS task status to the DashScope vocabulary.
func slsStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "NOT_START", "SUBMITTED", "QUEUED":
		return "PENDING"
	case "IN_PROGRESS":
		return "RUNNING"
	case "SUCCESS":
		return "SUCCEEDED"
	case "FAILURE":
		return "FAILED"
	default:
		return "UNKNOWN"
	}
}

// validSeconds bounds measured durations before they become billing facts.
func validSeconds(value float64) bool {
	return value >= 0 && value <= relaycommon.MaxTaskDurationSeconds
}

func resolutionFromSR(sr int) string {
	switch sr {
	case 480:
		return "480P"
	case 720:
		return "720P"
	case 1080:
		return "1080P"
	}
	return ""
}

func srFromResolution(resolution string) int {
	switch resolution {
	case "480P":
		return 480
	case "720P":
		return 720
	case "1080P":
		return 1080
	}
	return 0
}

// setFailure stores the official restatement of an upstream task failure.
// A cancellation without an upstream reason stays without a code.
func (p *parsedPoll) setFailure(code, message string) {
	if code == "" && message == "" {
		return
	}
	official := newOfficialError(0, code, message)
	p.snapshot.Code = official.Code
	p.snapshot.Message = official.Message
	p.upstreamFailure = strings.TrimSpace(code + ": " + message)
}
