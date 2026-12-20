package volcvideo

import "strings"

// estimateTokens implements Volcengine Ark's billing-token formula for video
// generation: tokens = seconds × W × H × 24 / 1024, where W×H is the maximum
// pixel count of the requested resolution tier (16:9 reference frame).
func estimateTokens(seconds int, resolution string) float64 {
	w, h := resolutionMaxPixels(resolution)
	return float64(seconds) * float64(w) * float64(h) * 24 / 1024
}

// resolutionMaxPixels returns the maximum pixel dimensions Ark bills for a
// resolution tier, using the 16:9 reference frame for each tier. An absent or
// unrecognized resolution bills as 1080p so a missing/unknown value never
// underbills relative to the documented tiers. The match is
// case/whitespace-insensitive so "4K"/"1080P" resolve the same as "4k"/"1080p".
func resolutionMaxPixels(resolution string) (width, height int) {
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "480p":
		return 854, 480
	case "720p":
		return 1280, 720
	case "1080p":
		return 1920, 1080
	case "4k":
		return 3840, 2160
	default:
		return 1920, 1080
	}
}

// seedanceMaxSeconds is the longest clip a model may choose when the request
// leaves the length to it (duration=-1); unlisted models stop at 15 s.
var seedanceMaxSeconds = map[string]int{
	"doubao-seedance-2-6":              30,
	"doubao-seedance-2-6-261215":       30,
	"doubao-seedance-2-6-flash":        30,
	"doubao-seedance-2-6-flash-261215": 30,
}

// modelChosenSeconds returns the pre-charge length for duration=-1: the
// longest clip of the first declared candidate model, else 15 s.
func modelChosenSeconds(models ...string) int {
	for _, name := range models {
		if seconds, ok := seedanceMaxSeconds[strings.TrimSpace(name)]; ok {
			return seconds
		}
	}
	return 15
}

// requestSeconds derives the billable clip duration from the submit body.
// An absent duration defaults to 5s (the shortest Ark clip). duration=-1
// means "let the model choose the length"; the model's longest clip (see
// modelChosenSeconds; models is the upstream then the client model name) is
// the worst-case pre-charge estimate. Any other value is the requested
// integer number of seconds (already bounds-checked by
// ValidateRequestAndSetAction).
func requestSeconds(body map[string]any, models ...string) int {
	raw, ok := body["duration"]
	if !ok {
		return 5
	}
	v, ok := raw.(float64)
	if !ok {
		return 5
	}
	if int(v) == -1 {
		return modelChosenSeconds(models...)
	}
	return int(v)
}
