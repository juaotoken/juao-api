package dashscopevideo

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// videoRequest is a validated DashScope video-synthesis request.
type videoRequest struct {
	// body is the client request with normalized values written back
	// (uppercase resolution, lowercase enums). It is forwarded unchanged,
	// except for the model, to DashScope-format upstreams.
	body       map[string]any
	model      string
	input      map[string]any
	parameters map[string]any
	media      []mediaItem
	// resolution is the requested tier, or Bailian's default when absent.
	resolution string
	// duration is the requested seconds, or -1 when left to the model.
	duration int
	taskType string
}

type mediaItem struct {
	Type string
	URL  string
}

// parseVideoRequest validates a DashScope video-synthesis body against
// Bailian's happywan rules, so invalid requests are rejected locally instead
// of being forwarded (some resale gateways forward them and fail later).
func parseVideoRequest(body map[string]any) (*videoRequest, error) {
	req := &videoRequest{body: body, duration: -1, resolution: defaultResolution}

	modelName, _ := body["model"].(string)
	req.model = strings.TrimSpace(modelName)
	if req.model == "" {
		return nil, errors.New("model is required")
	}

	input, ok := body["input"].(map[string]any)
	if !ok {
		return nil, errors.New("input must be an object")
	}
	req.input = input
	prompt, _ := input["prompt"].(string)
	if strings.TrimSpace(prompt) == "" {
		return nil, errors.New("input.prompt is required")
	}
	if utf8.RuneCountInString(prompt) > maxPromptRunes {
		return nil, fmt.Errorf("input.prompt must not exceed %d characters", maxPromptRunes)
	}
	if value, present := input["negative_prompt"]; present {
		if _, isString := value.(string); !isString {
			return nil, errors.New("input.negative_prompt must be a string")
		}
	}

	media, err := parseMedia(input["media"])
	if err != nil {
		return nil, err
	}
	req.media = media

	parameters := map[string]any{}
	if raw, present := body["parameters"]; present && raw != nil {
		parameters, ok = raw.(map[string]any)
		if !ok {
			return nil, errors.New("parameters must be an object")
		}
	}
	req.parameters = parameters

	if raw, present := parameters["resolution"]; present {
		value, isString := raw.(string)
		resolution := strings.ToUpper(strings.TrimSpace(value))
		if !isString || !slices.Contains(resolutions, resolution) {
			return nil, fmt.Errorf("parameters.resolution must be one of %s", strings.Join(resolutions, ", "))
		}
		parameters["resolution"] = resolution
		req.resolution = resolution
	}

	ratio := ""
	if raw, present := parameters["ratio"]; present {
		value, isString := raw.(string)
		ratio = strings.ToLower(strings.TrimSpace(value))
		if !isString || !slices.Contains(ratios, ratio) {
			return nil, fmt.Errorf("parameters.ratio must be one of %s", strings.Join(ratios, ", "))
		}
		parameters["ratio"] = ratio
	}

	if raw, present := parameters["duration"]; present {
		value, isNumber := raw.(float64)
		if !isNumber || value != float64(int(value)) {
			return nil, errors.New("parameters.duration must be an integer")
		}
		duration := int(value)
		if duration != -1 && (duration < minVideoSeconds || duration > maxVideoSeconds) {
			return nil, fmt.Errorf("parameters.duration must be -1 or between %d and %d", minVideoSeconds, maxVideoSeconds)
		}
		req.duration = duration
	}

	for _, key := range []string{"audio", "watermark", "return_last_frame", "prompt_extend"} {
		if raw, present := parameters[key]; present {
			if _, isBool := raw.(bool); !isBool {
				return nil, fmt.Errorf("parameters.%s must be a boolean", key)
			}
		}
	}

	if raw, present := parameters["output_format"]; present {
		value, isString := raw.(string)
		format := strings.ToLower(strings.TrimSpace(value))
		if !isString || !slices.Contains(outputFormats, format) {
			return nil, fmt.Errorf("parameters.output_format must be one of %s", strings.Join(outputFormats, ", "))
		}
		parameters["output_format"] = format
	}

	req.taskType = "auto"
	if raw, present := parameters["reference_task_type"]; present {
		value, isString := raw.(string)
		taskType := strings.ToLower(strings.TrimSpace(value))
		if !isString || !slices.Contains(referenceTaskTypes, taskType) {
			return nil, fmt.Errorf("parameters.reference_task_type must be one of %s", strings.Join(referenceTaskTypes, ", "))
		}
		parameters["reference_task_type"] = taskType
		req.taskType = taskType
	}
	switch req.taskType {
	case "edit", "extend":
		if req.countMedia("reference_video") == 0 {
			return nil, fmt.Errorf("reference_task_type %s requires at least one reference_video", req.taskType)
		}
		if ratio != "" && ratio != "adaptive" {
			return nil, fmt.Errorf("reference_task_type %s requires ratio adaptive", req.taskType)
		}
		if req.taskType == "edit" && req.duration != -1 {
			return nil, errors.New("reference_task_type edit requires duration -1")
		}
	}

	return req, nil
}

func parseMedia(raw any) ([]mediaItem, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("input.media must be an array")
	}
	counts := make(map[string]int, len(mediaLimits))
	items := make([]mediaItem, 0, len(list))
	for index, entry := range list {
		object, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("input.media[%d] must be an object", index)
		}
		kind, _ := object["type"].(string)
		limit, known := mediaLimits[kind]
		if !known {
			return nil, fmt.Errorf("input.media[%d].type must be one of first_frame, last_frame, reference_image, reference_video, reference_audio", index)
		}
		mediaURL, _ := object["url"].(string)
		mediaURL = strings.TrimSpace(mediaURL)
		if mediaURL == "" {
			return nil, fmt.Errorf("input.media[%d].url is required", index)
		}
		if kind == "reference_video" && strings.HasPrefix(strings.ToLower(mediaURL), "data:") {
			return nil, fmt.Errorf("input.media[%d]: reference_video does not accept Base64 data", index)
		}
		counts[kind]++
		if counts[kind] > limit {
			return nil, fmt.Errorf("input.media allows at most %d %s", limit, kind)
		}
		items = append(items, mediaItem{Type: kind, URL: mediaURL})
	}
	frames := counts["first_frame"] + counts["last_frame"]
	references := counts["reference_image"] + counts["reference_video"] + counts["reference_audio"]
	if frames > 0 && references > 0 {
		return nil, errors.New("input.media cannot mix first_frame/last_frame with reference media")
	}
	return items, nil
}

func (r *videoRequest) countMedia(kind string) int {
	count := 0
	for _, item := range r.media {
		if item.Type == kind {
			count++
		}
	}
	return count
}

// outputSecondsEstimate is the billable output duration reserved at submit:
// the requested duration, or the longest clip when the model chooses.
func (r *videoRequest) outputSecondsEstimate() int {
	if r.duration > 0 {
		return r.duration
	}
	return maxVideoSeconds
}

// inputVideoSecondsEstimate reserves the combined reference video limit when
// any reference video is present; completion replaces it with the measured
// input duration.
func (r *videoRequest) inputVideoSecondsEstimate() int {
	if r.countMedia("reference_video") > 0 {
		return maxVideoSeconds
	}
	return 0
}

// dashScopeBody returns the body for a DashScope-format upstream: the client
// request with the mapped upstream model.
func (r *videoRequest) dashScopeBody(upstreamModel string) map[string]any {
	body := make(map[string]any, len(r.body))
	maps.Copy(body, r.body)
	body["model"] = upstreamModel
	return body
}

// slsTopLevelParameters are the DashScope parameters the SLS v2 protocol
// accepts as top-level fields (with aspect_ratio spelling ratio).
var slsTopLevelParameters = map[string]string{
	"resolution":    "resolution",
	"ratio":         "aspect_ratio",
	"audio":         "audio",
	"watermark":     "watermark",
	"output_format": "output_format",
	"prompt_extend": "prompt_extend",
}

// slsBody converts the request to the SLS v2 unified shape: prompt, media and
// the common parameters at the top level, everything else under
// extra.input / extra.parameters, which SLS forwards to the vendor verbatim.
func (r *videoRequest) slsBody(upstreamModel string) map[string]any {
	body := map[string]any{
		"model":  upstreamModel,
		"prompt": r.input["prompt"],
	}
	if len(r.media) > 0 {
		media := make([]any, 0, len(r.media))
		for _, item := range r.media {
			media = append(media, map[string]any{"type": item.Type, "url": item.URL})
		}
		body["media"] = media
	}
	if negative, present := r.input["negative_prompt"]; present {
		body["negative_prompt"] = negative
	}

	extraInput := map[string]any{}
	for key, value := range r.input {
		switch key {
		case "prompt", "media", "negative_prompt":
		default:
			extraInput[key] = value
		}
	}
	extraParameters := map[string]any{}
	for key, value := range r.parameters {
		if target, ok := slsTopLevelParameters[key]; ok {
			body[target] = value
			continue
		}
		if key == "duration" {
			// SLS accepts explicit seconds at the top level; -1 (model
			// chooses) is passed through to the vendor parameters.
			if r.duration > 0 {
				body["duration"] = r.duration
			} else {
				extraParameters["duration"] = -1
			}
			continue
		}
		extraParameters[key] = value
	}
	extra := map[string]any{}
	if len(extraInput) > 0 {
		extra["input"] = extraInput
	}
	if len(extraParameters) > 0 {
		extra["parameters"] = extraParameters
	}
	if len(extra) > 0 {
		body["extra"] = extra
	}
	return body
}
