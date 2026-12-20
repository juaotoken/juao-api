package middleware

import (
	"bytes"
	"io"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const loginPath = "/api/user/login"

// recordLoginFailure is replaceable in tests.
var recordLoginFailure = service.RecordLoginFailure

// recordRateLimitedLogin logs a password login rejected by the critical rate
// limit. The body is read only to find the submitted username, within the
// same size cap anonymous requests already have; the password is ignored.
func recordRateLimitedLogin(c *gin.Context) {
	var username string
	if c.Request.Body != nil {
		maxBytes := common.GetAnonymousRequestBodyLimitBytes()
		if maxBytes <= 0 {
			maxBytes = 512 << 10
		}
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBytes+1))
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		if err == nil && int64(len(body)) <= maxBytes {
			var request struct {
				Username string `json:"username"`
			}
			if common.Unmarshal(body, &request) == nil {
				username = request.Username
			}
		}
	}
	recordLoginFailure(c.Request.Context(), c.ClientIP(), username, model.LoginFailureRateLimited, c.Request.UserAgent())
}
