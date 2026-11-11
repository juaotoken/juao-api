package service

import (
	"net/http"
	"net/http/httptest"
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
