package helper

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func ResolveIncomingBillingExprRequestInput(c *gin.Context, info *relaycommon.RelayInfo) (billingexpr.RequestInput, error) {
	if info != nil && info.BillingRequestInput != nil {
		input := cloneRequestInput(*info.BillingRequestInput)
		merged := cloneStringMap(info.RequestHeaders)
		maps.Copy(merged, input.Headers)
		input.Headers = merged
		return input, nil
	}

	input := billingexpr.RequestInput{}
	if info != nil {
		input.Headers = cloneStringMap(info.RequestHeaders)
	}

	bodyBytes, err := readIncomingBillingExprBody(c)
	if err != nil {
		return billingexpr.RequestInput{}, err
	}
	input.Body = bodyBytes
	return input, nil
}

// ResolveImageBillingRequestInput freezes only the validated scalar image
// parameters needed by pricing. Image files, prompts and base64 payloads are
// deliberately excluded, including for multipart edits.
func ResolveImageBillingRequestInput(c *gin.Context, info *relaycommon.RelayInfo, input billingexpr.RequestInput) (billingexpr.RequestInput, error) {
	request, ok := info.Request.(*dto.ImageRequest)
	if !ok {
		return input, nil
	}
	count, err := request.ImageCount(false)
	if err != nil {
		return input, err
	}
	body := map[string]any{"model": request.Model, "n": count, "size": request.Size, "quality": request.Quality}
	if request.BillingParameters != nil {
		body["parameters"] = request.BillingParameters
	}
	encoded, err := common.Marshal(body)
	if err != nil {
		return input, err
	}
	input.Body = encoded
	input.ImageCount = &count
	pixels := ImageSizePixels(request.Size)
	input.ImagePixels = &pixels
	inputImages, err := ImageRequestInputCount(request)
	if err != nil {
		return input, err
	}
	input.InputImages = &inputImages
	return input, nil
}

// imageSizePresets are the Seedream/Ark output size presets (square edge in
// pixels); a WxH size is used as given.
var imageSizePresets = map[string]float64{
	"1k":   1024 * 1024,
	"1.5k": 1536 * 1536,
	"2k":   2048 * 2048,
	"3k":   3072 * 3072,
	"4k":   4096 * 4096,
}

// ImageSizePixels estimates the per-image pixel count of a requested size for
// reservation. An absent size uses the Ark 2K default; a size that is neither a
// preset nor a valid WxH reserves the largest bounded value, so an unknown
// size can never under-reserve. Settlement replaces it with returned sizes.
func ImageSizePixels(size string) float64 {
	size = strings.ToLower(strings.TrimSpace(size))
	if size == "" {
		return billingexpr.DefaultImagePixels
	}
	if pixels, ok := imageSizePresets[size]; ok {
		return pixels
	}
	if pixels, ok := ParseImageDimensions(size); ok {
		return pixels
	}
	return billingexpr.MaxImagePixels
}

// ParseImageDimensions reads a "WxH" size, bounded to billingexpr.MaxImagePixels.
func ParseImageDimensions(size string) (float64, bool) {
	widthText, heightText, found := strings.Cut(strings.ToLower(strings.TrimSpace(size)), "x")
	if !found {
		return 0, false
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(widthText))
	height, heightErr := strconv.Atoi(strings.TrimSpace(heightText))
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return 0, false
	}
	return min(float64(width)*float64(height), billingexpr.MaxImagePixels), true
}

// ImageRequestInputCount counts the reference images of a JSON image request:
// "image" may be one URL/data string or an array of them, and "images" an
// array; empty entries do not count. The count is bounded because it becomes
// a per-image billing multiplier.
func ImageRequestInputCount(request *dto.ImageRequest) (int, error) {
	count := 0
	for _, raw := range []json.RawMessage{request.Image, request.Images} {
		value := gjson.ParseBytes(raw)
		switch {
		case value.Type == gjson.String && value.Str != "":
			count++
		case value.IsArray():
			value.ForEach(func(_, item gjson.Result) bool {
				if item.Type == gjson.String && item.Str != "" {
					count++
				}
				return true
			})
		}
	}
	if count > billingexpr.MaxInputImages {
		return 0, fmt.Errorf("at most %d reference images are allowed", billingexpr.MaxInputImages)
	}
	return count, nil
}

func BuildBillingExprRequestInputFromRequest(request dto.Request, headers map[string]string) (billingexpr.RequestInput, error) {
	input := billingexpr.RequestInput{
		Headers: cloneStringMap(headers),
	}
	if request == nil {
		return input, nil
	}

	bodyBytes, err := common.Marshal(request)
	if err != nil {
		return billingexpr.RequestInput{}, err
	}
	input.Body = bodyBytes
	return input, nil
}

func readIncomingBillingExprBody(c *gin.Context) ([]byte, error) {
	if c == nil || c.Request == nil || !isJSONContentType(c.Request.Header.Get("Content-Type")) {
		return nil, nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	return storage.Bytes()
}

func cloneRequestInput(src billingexpr.RequestInput) billingexpr.RequestInput {
	input := billingexpr.RequestInput{
		Headers: cloneStringMap(src.Headers),
	}
	if src.ImageCount != nil {
		count := *src.ImageCount
		input.ImageCount = &count
	}
	if src.ImagePixels != nil {
		pixels := *src.ImagePixels
		input.ImagePixels = &pixels
	}
	if src.InputImages != nil {
		inputs := *src.InputImages
		input.InputImages = &inputs
	}
	if len(src.Body) > 0 {
		input.Body = append([]byte(nil), src.Body...)
	}
	return input
}

func isJSONContentType(contentType string) bool {
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(contentType, "application/json")
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return map[string]string{}
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		if strings.TrimSpace(key) == "" {
			continue
		}
		dst[key] = value
	}
	return dst
}
