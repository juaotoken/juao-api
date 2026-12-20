package volcvideo

import (
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func submitWithCallback(t *testing.T, path string, callback any) (*relaycommon.RelayInfo, string) {
	t.Helper()
	body := map[string]any{"model": "doubao-seedance-2-5", "content": []any{map[string]any{"type": "text", "text": "x"}}}
	if callback != nil {
		body["callback_url"] = callback
	}
	c := newTestContext(t, body)
	c.Request.URL.Path = path
	info := &relaycommon.RelayInfo{OriginModelName: "doubao-seedance-2-5", ChannelMeta: &relaycommon.ChannelMeta{}, TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	taskErr := (&Adaptor{}).ValidateRequestAndSetAction(c, info)
	if taskErr != nil {
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
		return info, taskErr.Code
	}
	return info, ""
}

func TestCallbackURLIsRecordedWithTheSubmitAPIsFormat(t *testing.T) {
	info, code := submitWithCallback(t, "/v1/video/generations", " https://hooks.example.com/order-1?x=1 ")
	require.Empty(t, code)
	assert.Equal(t, "https://hooks.example.com/order-1?x=1", info.CallbackURL)
	assert.Equal(t, model.TaskCallbackFormatTask, info.CallbackFormat)

	info, code = submitWithCallback(t, ArkTasksPath, "http://hooks.example.com:8080/x")
	require.Empty(t, code)
	assert.Equal(t, model.TaskCallbackFormatArk, info.CallbackFormat)
}

func TestNoCallbackURLRecordsNothing(t *testing.T) {
	for _, value := range []any{nil, "", "   "} {
		info, code := submitWithCallback(t, "/v1/video/generations", value)
		require.Empty(t, code)
		assert.Empty(t, info.CallbackURL)
	}
}

func TestInvalidCallbackURLIsRejectedAtSubmit(t *testing.T) {
	for _, value := range []any{
		123,
		"hooks.example.com/x",
		"ftp://hooks.example.com/x",
		"https://user:pass@hooks.example.com/x",
		"http://127.0.0.1/x",
		"http://10.0.0.8:8080/x",
		"http://169.254.169.254/latest/meta-data",
		"http://[::1]/x",
		"https://hooks.example.com:22/x",
		"https://hooks.example.com/" + strings.Repeat("a", 2100),
	} {
		info, code := submitWithCallback(t, "/v1/video/generations", value)
		assert.Equal(t, "invalid_callback_url", code, "%v", value)
		assert.Empty(t, info.CallbackURL)
	}
}

func TestInvalidCallbackURLHasAnArkParam(t *testing.T) {
	_, body := ArkError(http.StatusBadRequest, "invalid_callback_url", "callback_url must be an absolute http or https URL", "")
	assert.Equal(t, "callback_url", body["error"].(map[string]any)["param"])
}
