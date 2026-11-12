package service

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"github.com/gin-gonic/gin"
)

// Moonshot/Kimi private response headers reporting cache writes per TTL bucket.
const (
	MshCacheWrite5mHeader = "Msh-Usage-Cache-Write-Tokens-5m"
	MshCacheWrite1hHeader = "Msh-Usage-Cache-Write-Tokens-1h"
)

// SetMoonshotCacheWriteHeaders writes both Msh-Usage-Cache-Write-Tokens-* headers
// from the final usage, so clients always see them (explicit "0" when the
// upstream reported no writes), matching what Kimi upstreams such as Tencent
// MaaS return. Must be called before the response header is flushed.
func SetMoonshotCacheWriteHeaders(c *gin.Context, usage *dto.Usage) {
	if c == nil || c.Writer == nil || usage == nil {
		return
	}
	tokens5m, tokens1h := usage.PromptTokensDetails.CacheCreationSplit()
	if usage.ClaudeCacheCreation5mTokens > 0 || usage.ClaudeCacheCreation1hTokens > 0 {
		tokens5m, tokens1h = usage.ClaudeCacheCreation5mTokens, usage.ClaudeCacheCreation1hTokens
	}
	c.Writer.Header().Set(MshCacheWrite5mHeader, strconv.Itoa(max(tokens5m, 0)))
	c.Writer.Header().Set(MshCacheWrite1hHeader, strconv.Itoa(max(tokens1h, 0)))
}

// upstreamRequestIdHeaders lists the response headers upstreams use for their
// request ID, in priority order: new-api sites send X-Oneapi-Request-Id,
// Tencent MaaS and Aliyun gateways send X-Request-Id, derouter sends
// Request-Id, and Azure OpenAI sends Apim-Request-Id.
var upstreamRequestIdHeaders = []string{common.RequestIdKey, "X-Request-Id", "Request-Id", "Apim-Request-Id"}

// maxUpstreamRequestIdLength matches logs.upstream_request_id varchar(128).
const maxUpstreamRequestIdLength = 128

// UpstreamRequestIdFromHeader returns the upstream request ID carried by the
// response headers, or "" when the upstream sends none.
func UpstreamRequestIdFromHeader(header http.Header) string {
	for _, name := range upstreamRequestIdHeaders {
		if id := strings.TrimSpace(header.Get(name)); id != "" {
			if len(id) > maxUpstreamRequestIdLength {
				id = id[:maxUpstreamRequestIdLength]
			}
			return id
		}
	}
	return ""
}

func CloseResponseBodyGracefully(httpResponse *http.Response) {
	if httpResponse == nil || httpResponse.Body == nil {
		return
	}
	err := httpResponse.Body.Close()
	if err != nil {
		common.SysError("failed to close response body: " + err.Error())
	}
}

// ShouldCopyUpstreamHeader checks whether a given upstream response header
// should be copied to the client response. It returns false for Content-Length
// (managed separately) and X-Oneapi-Request-Id (to preserve the local instance
// ID). When the upstream header is X-Oneapi-Request-Id, the value is captured
// into the Gin context for later logging.
func ShouldCopyUpstreamHeader(c *gin.Context, k string, v []string) bool {
	if strings.EqualFold(k, "Content-Length") {
		return false
	}
	if strings.EqualFold(k, common.RequestIdKey) {
		if c != nil && len(v) > 0 {
			c.Set(common.UpstreamRequestIdKey, v[0])
		}
		return false
	}
	return true
}

func IOCopyBytesGracefully(c *gin.Context, src *http.Response, data []byte) {
	if c.Writer == nil {
		return
	}

	body := io.NopCloser(bytes.NewBuffer(data))

	// We shouldn't set the header before we parse the response body, because the parse part may fail.
	// And then we will have to send an error response, but in this case, the header has already been set.
	// So the httpClient will be confused by the response.
	// For example, Postman will report error, and we cannot check the response at all.
	if src != nil {
		for k, v := range src.Header {
			if !ShouldCopyUpstreamHeader(c, k, v) {
				continue
			}
			// Platform-computed Msh values come from the final usage and win.
			if strings.HasPrefix(k, "Msh-Usage-Cache-Write-Tokens-") && c.Writer.Header().Get(k) != "" {
				continue
			}
			c.Writer.Header().Set(k, v[0])
		}
	}

	// set Content-Length header manually BEFORE calling WriteHeader
	c.Writer.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))

	// Write header with status code (this sends the headers)
	if src != nil {
		c.Writer.WriteHeader(src.StatusCode)
	} else {
		c.Writer.WriteHeader(http.StatusOK)
	}

	_, err := io.Copy(c.Writer, body)
	if err != nil {
		logger.LogError(c, fmt.Sprintf("failed to copy response body: %s", err.Error()))
	}
	c.Writer.Flush()
}
