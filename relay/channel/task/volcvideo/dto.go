package volcvideo

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
)

// submitResponse is the Volcengine-native submit response:
//
//	{"id":"vid_x","task_id":"vid_x","object":"video","model":"...","status":"queued","progress":0,"created_at":...}
//
// task_id and id carry the same value upstream; ParseResponse prefers
// task_id and falls back to id for forward compatibility.
type submitResponse struct {
	ID     string `json:"id"`
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}

// pollEnvelope is the Volcengine-native polling envelope:
//
//	{"code":"success","message":"","data":{"task_id":"...","status":"SUCCESS", ...}}
//
// A not-found task comes back as HTTP 400 with
// {"code":"task_not_exist","message":"task_not_exist","data":null}.
type pollEnvelope struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Data    pollData `json:"data"`
}

type pollData struct {
	Status      string     `json:"status"`
	Progress    string     `json:"progress"`
	ResultURL   string     `json:"result_url"`
	FailReason  string     `json:"fail_reason"`
	TotalTokens tokenCount `json:"total_tokens"`
	Resolution  string     `json:"resolution"`
	// Nested is the vendor task some resale gateways (for example
	// apihub.dengjia-ai.com) wrap one level below this object. It carries
	// the billed tokens and the delivered video parameters instead of this
	// object. A gateway that reports both keeps the outer values.
	Nested *pollNested `json:"data"`
}

// pollNested is the resale gateway's task wrapper (data.data).
type pollNested struct {
	Task *pollNestedTask `json:"task"`
}

// pollNestedTask is the vendor task record: billing lives in Usage, the
// parameters of the delivered video in Metadata.
type pollNestedTask struct {
	Metadata pollNestedMetadata `json:"metadata"`
	Usage    pollNestedUsage    `json:"usage"`
}

type pollNestedMetadata struct {
	Resolution string     `json:"resolution"`
	Duration   tokenCount `json:"duration"`
	Ratio      string     `json:"ratio"`
	CreatedAt  tokenCount `json:"created_at"`
	UpdatedAt  tokenCount `json:"updated_at"`
	// Kept raw: they are only passed on, and an odd value must not fail the
	// poll that bills the task.
	Seed          json.RawMessage `json:"seed"`
	GenerateAudio json.RawMessage `json:"generate_audio"`
	Content       struct {
		LastFrameURL string `json:"last_frame_url"`
	} `json:"content"`
}

type pollNestedUsage struct {
	CompletionTokens tokenCount `json:"completion_tokens"`
	TotalTokens      tokenCount `json:"total_tokens"`
}

// nestedTask returns the wrapped vendor task, or nil when this gateway does
// not wrap one.
func (d pollData) nestedTask() *pollNestedTask {
	if d.Nested == nil {
		return nil
	}
	return d.Nested.Task
}

// normalize fills the billing fields this adaptor reads from the nested
// vendor task when the gateway left them off the outer object.
func (d *pollData) normalize() {
	task := d.nestedTask()
	if task == nil {
		return
	}
	if d.TotalTokens == 0 {
		d.TotalTokens = task.Usage.TotalTokens
		if d.TotalTokens == 0 {
			d.TotalTokens = task.Usage.CompletionTokens
		}
	}
	if d.Resolution == "" {
		d.Resolution = task.Metadata.Resolution
	}
}

// tokenCount decodes the upstream total_tokens tolerantly: a JSON number
// (integral or float) or a numeric string. Anything else, a negative value,
// or a value above math.MaxInt32 becomes 0 so a malformed count can never
// become an absurd billing quantity.
type tokenCount int

func (t *tokenCount) UnmarshalJSON(data []byte) error {
	*t = 0
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := common.Unmarshal(data, &text); err != nil {
			return nil
		}
		data = bytes.TrimSpace([]byte(text))
	}
	value, err := strconv.ParseFloat(string(data), 64)
	if err != nil || math.IsNaN(value) || value < 0 || value > math.MaxInt32 {
		return nil
	}
	*t = tokenCount(value)
	return nil
}

func (t tokenCount) Int() int { return int(t) }
