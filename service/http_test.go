package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetMoonshotCacheWriteHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name   string
		usage  *dto.Usage
		want5m string
		want1h string
	}{
		{name: "openai kimi 1h split", usage: &dto.Usage{PromptTokensDetails: dto.InputTokenDetails{
			CacheWriteTokens: 6912, CacheCreation: &dto.ClaudeCacheCreationUsage{Ephemeral1hInputTokens: 6912}}}, want5m: "0", want1h: "6912"},
		{name: "write without split counts as 5m", usage: &dto.Usage{PromptTokensDetails: dto.InputTokenDetails{CacheWriteTokens: 5120}}, want5m: "5120", want1h: "0"},
		{name: "anthropic split fields", usage: &dto.Usage{ClaudeCacheCreation5mTokens: 3, ClaudeCacheCreation1hTokens: 4}, want5m: "3", want1h: "4"},
		{name: "no writes still reports zero", usage: &dto.Usage{PromptTokens: 10}, want5m: "0", want1h: "0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			SetMoonshotCacheWriteHeaders(c, tc.usage)
			assert.Equal(t, tc.want5m, w.Header().Get(MshCacheWrite5mHeader))
			assert.Equal(t, tc.want1h, w.Header().Get(MshCacheWrite1hHeader))
		})
	}
}

func TestIOCopyBytesGracefullyKeepsPlatformMshHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	SetMoonshotCacheWriteHeaders(c, &dto.Usage{PromptTokensDetails: dto.InputTokenDetails{
		CacheWriteTokens: 6912, CacheCreation: &dto.ClaudeCacheCreationUsage{Ephemeral1hInputTokens: 6912}}})

	upstream := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}}
	upstream.Header.Set(MshCacheWrite1hHeader, "1")
	upstream.Header.Set(MshCacheWrite5mHeader, "2")
	upstream.Header.Set("X-Other", "kept")
	IOCopyBytesGracefully(c, upstream, []byte(`{}`))

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "6912", w.Header().Get(MshCacheWrite1hHeader))
	assert.Equal(t, "0", w.Header().Get(MshCacheWrite5mHeader))
	assert.Equal(t, "kept", w.Header().Get("X-Other"))
}

func TestUpstreamRequestIdFromHeader(t *testing.T) {
	tests := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{name: "new-api upstream", headers: map[string]string{"X-Oneapi-Request-Id": "202611121019", "X-Request-Id": "other"}, want: "202611121019"},
		{name: "tencent maas", headers: map[string]string{"X-Request-Id": "377422a4-170a-46e4-bd7a-2bcc43b530b3", "X-Trace-Id": "377422a4170a"}, want: "377422a4-170a-46e4-bd7a-2bcc43b530b3"},
		{name: "aliyun wuying lowercase", headers: map[string]string{"x-request-id": "ff7a13c3-5811-4c74-a189-5716521ac5cf"}, want: "ff7a13c3-5811-4c74-a189-5716521ac5cf"},
		{name: "derouter", headers: map[string]string{"request-id": "req_4bbde67f00e14d6091d49968"}, want: "req_4bbde67f00e14d6091d49968"},
		{name: "azure", headers: map[string]string{"Apim-Request-Id": "azure-1"}, want: "azure-1"},
		{name: "none", headers: map[string]string{"X-Trace-Id": "only-trace"}, want: ""},
		{name: "truncated to column width", headers: map[string]string{"X-Request-Id": strings.Repeat("a", 200)}, want: strings.Repeat("a", 128)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			for k, v := range tc.headers {
				header.Set(k, v)
			}
			assert.Equal(t, tc.want, UpstreamRequestIdFromHeader(header))
		})
	}
}
