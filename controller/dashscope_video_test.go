package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDashScopeErrorFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "req-1"); c.Next() })
	engine.Use(DashScopeErrorFormat())
	engine.GET("/auth", func(c *gin.Context) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "", "message": "Invalid token", "type": "new_api_error"}})
	})
	engine.GET("/model", func(c *gin.Context) {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "model_not_found", "message": "no model"}})
	})
	engine.GET("/native", func(c *gin.Context) {
		c.JSON(http.StatusBadRequest, gin.H{"request_id": "req-1", "code": "InvalidParameter", "message": "bad"})
	})
	engine.GET("/ok", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"output": gin.H{"task_status": "PENDING"}})
	})

	cases := []struct {
		path   string
		status int
		body   string
	}{
		{"/auth", http.StatusUnauthorized, `{"request_id":"req-1","code":"InvalidApiKey","message":"Invalid token"}`},
		{"/model", http.StatusBadRequest, `{"request_id":"req-1","code":"ModelNotFound","message":"no model"}`},
		{"/native", http.StatusBadRequest, `{"request_id":"req-1","code":"InvalidParameter","message":"bad"}`},
		{"/ok", http.StatusOK, `{"output":{"task_status":"PENDING"}}`},
	}
	for _, tc := range cases {
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.path, nil))
		require.Equal(t, tc.status, recorder.Code, tc.path)
		assert.JSONEq(t, tc.body, recorder.Body.String(), tc.path)
	}
}
