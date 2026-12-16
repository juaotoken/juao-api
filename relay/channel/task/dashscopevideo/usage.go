package dashscopevideo

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/pkg/taskusage"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/gin-gonic/gin"
)

func init() {
	taskusage.Register(ModelList, usageSchema(), usageExamples())
	taskusage.RegisterPrefix(modelPrefixes, usageSchema(), usageExamples())
}

// usageSchema declares the happywan billing facts. Bailian bills output video
// seconds and reference (input) video seconds separately, each by resolution
// tier, so an expression looks like:
//
//	u("resolution") == "480P" ? tier("480P", u("output_seconds") * 0.45 + u("input_video_seconds") * 0.27) : ...
func usageSchema() map[string]jsplugin.UsageFieldSchema {
	labels := make(map[string]jsplugin.LocalizedText, len(resolutions))
	for _, resolution := range resolutions {
		labels[resolution] = jsplugin.LocalizedText{"en": resolution, "zh": resolution}
	}
	return map[string]jsplugin.UsageFieldSchema{
		"output_seconds": {
			Type:        "number",
			Unit:        "second",
			Description: jsplugin.LocalizedText{"en": "Output video unit price", "zh": "输出视频单价"},
		},
		"input_video_seconds": {
			Type:        "number",
			Unit:        "second",
			Description: jsplugin.LocalizedText{"en": "Input video unit price", "zh": "输入视频单价"},
		},
		"resolution": {
			Enum:        append([]string(nil), resolutions...),
			EnumLabels:  labels,
			Description: jsplugin.LocalizedText{"en": "Output video resolution", "zh": "输出视频分辨率"},
		},
	}
}

func usageExamples() []jsplugin.UsageExample {
	examples := make([]jsplugin.UsageExample, 0, len(resolutions)+1)
	for _, resolution := range resolutions {
		examples = append(examples, jsplugin.UsageExample{
			Label: resolution + " · 5s",
			Facts: map[string]any{"output_seconds": float64(5), "input_video_seconds": float64(0), "resolution": resolution},
		})
	}
	examples = append(examples, jsplugin.UsageExample{
		Label: "720P · 5s (+5s 输入视频)",
		Facts: map[string]any{"output_seconds": float64(5), "input_video_seconds": float64(5), "resolution": "720P"},
	})
	return examples
}

// ExtractUsageFacts implements channel.TaskUsageFactsProvider.
func (a *Adaptor) ExtractUsageFacts(c *gin.Context, info *relaycommon.RelayInfo) map[string]any {
	facts, _ := a.ExtractUsageFactsValidated(c, info)
	return facts
}

// ExtractUsageFactsValidated returns the submit-time facts: the requested
// tier, the requested output seconds (45 when the model chooses), and the
// reference video seconds (45 when any reference video is present). The
// completion poll replaces them with the measured values.
func (a *Adaptor) ExtractUsageFactsValidated(c *gin.Context, info *relaycommon.RelayInfo) (map[string]any, error) {
	if a.request == nil {
		return nil, errRequestNotValidated
	}
	a.recordSubmitLogUsage(info)
	return map[string]any{
		"output_seconds":      float64(a.request.outputSecondsEstimate()),
		"input_video_seconds": float64(a.request.inputVideoSecondsEstimate()),
		"resolution":          a.request.resolution,
	}, nil
}

// recordSubmitLogUsage publishes the requested video parameters on the
// submit consume log.
func (a *Adaptor) recordSubmitLogUsage(info *relaycommon.RelayInfo) {
	if info == nil || info.TaskRelayInfo == nil || a.request == nil {
		return
	}
	other := map[string]any{
		"video_requested_seconds": a.request.duration,
		"video_resolution":        a.request.resolution,
	}
	if ratio, _ := a.request.parameters["ratio"].(string); ratio != "" {
		other["video_ratio"] = ratio
	}
	if seconds := a.request.inputVideoSecondsEstimate(); seconds > 0 {
		other["video_input_seconds_reserved"] = seconds
	}
	info.TaskRelayInfo.LogUsage = &relaycommon.TaskLogUsage{Other: other}
}

// TaskSettlementLog implements service.TaskSettlementLogProvider: the
// settlement log carries the generation time and the delivered video
// parameters from the sanitized poll snapshot.
func (a *Adaptor) TaskSettlementLog(task *model.Task, taskResult *relaycommon.TaskInfo) relaycommon.TaskLogUsage {
	usage := relaycommon.TaskLogUsage{Other: map[string]any{"is_task": true}}
	if task == nil {
		return usage
	}
	if task.SubmitTime > 0 && task.FinishTime >= task.SubmitTime {
		usage.UseTimeSeconds = int(min(task.FinishTime-task.SubmitTime, int64(common.MaxQuota)))
		usage.Other["video_generation_seconds"] = usage.UseTimeSeconds
	}
	snapshot := snapshotOf(task)
	if seconds, ok := snapshot.Usage["output_video_duration"].(float64); ok && validSeconds(seconds) {
		usage.Other["video_seconds"] = seconds
	}
	if seconds, ok := snapshot.Usage["input_video_duration"].(float64); ok && validSeconds(seconds) {
		usage.Other["video_input_seconds"] = seconds
	}
	if sr, ok := snapshot.Usage["SR"].(float64); ok {
		if resolution := resolutionFromSR(int(sr)); resolution != "" {
			usage.Other["video_resolution"] = resolution
		}
	}
	if ratio, ok := snapshot.Usage["ratio"].(string); ok && ratio != "" {
		usage.Other["video_ratio"] = ratio
	}
	return usage
}

func snapshotOf(task *model.Task) taskSnapshot {
	var snapshot taskSnapshot
	if task != nil && len(task.Data) > 0 {
		_ = common.Unmarshal(task.Data, &snapshot)
	}
	return snapshot
}
