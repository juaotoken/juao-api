package dashscopevideo

// ChannelTypeName is the display name for channel type 501 (DashScope Video).
const ChannelTypeName = "DashScope Video"

// Upstream wire formats, selected by the channel's Other field.
const (
	// FormatDashScope speaks the Alibaba Cloud Bailian (DashScope) native
	// protocol: POST /api/v1/services/aigc/video-generation/video-synthesis
	// with X-DashScope-Async, polled through GET /api/v1/tasks/{task_id}.
	// Bailian itself and resale gateways that mirror it (tokease.cn) use it.
	FormatDashScope = "dashscope"
	// FormatSLSV2 speaks the lm.sls.cn unified video protocol: POST
	// /v2/video/generations with top-level fields plus an extra object, polled
	// through GET /v1/video/generations/{task_id}.
	FormatSLSV2 = "sls-v2"
	// FormatModelRouter speaks the Alibaba Model Router gateway
	// (model-router*.edu-aliyun.com): the DashScope request and poll bodies on
	// POST /v1/videos/generations with X-MR-Async, polled through
	// GET /v1/tasks/{task_id}. Upstream model names carry a vendor prefix
	// (qwen/happywan), set through the channel's model mapping.
	FormatModelRouter = "model-router"
)

// Client-facing DashScope paths served by this channel type.
const (
	SubmitPath = "/api/v1/services/aigc/video-generation/video-synthesis"
	TaskPath   = "/api/v1/tasks/"
)

// ModelList enumerates the happywan video models served through this adaptor.
var ModelList = []string{
	"happywan",
	"happywan-prime",
}

// modelPrefixes covers future happywan releases on the same protocol so their
// tiered pricing expressions remain savable.
var modelPrefixes = []string{"happywan"}

// Resolution tiers accepted by happywan, uppercase as Bailian spells them.
var resolutions = []string{"480P", "720P", "1080P"}

// defaultResolution is Bailian's default output tier.
const defaultResolution = "1080P"

// maxVideoSeconds is the longest happywan output clip and the combined
// reference video/audio limit. It also bounds the pre-charge estimate of a
// request that leaves the duration to the model (duration -1).
const maxVideoSeconds = 45

// minVideoSeconds is the shortest explicit happywan duration.
const minVideoSeconds = 2

// Media item limits from Bailian's happywan documentation.
var mediaLimits = map[string]int{
	"first_frame":     1,
	"last_frame":      1,
	"reference_image": 50,
	"reference_video": 10,
	"reference_audio": 10,
}

var ratios = []string{"adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}

var referenceTaskTypes = []string{"auto", "reference", "edit", "extend"}

var outputFormats = []string{"mp4", "mov"}

// maxPromptRunes is Bailian's prompt length limit.
const maxPromptRunes = 25000

// upstreamFormat normalizes a channel's Other value to a wire format.
func upstreamFormat(value string) string {
	switch value {
	case FormatSLSV2, FormatModelRouter:
		return value
	}
	return FormatDashScope
}
