package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateOptionRejectsNegativeClaudeDefaultMaxTokens(t *testing.T) {
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/option/",
		strings.NewReader(`{"key":"claude.default_max_tokens","value":"{\"default\":-1}"}`),
	)

	UpdateOption(context)

	assert.Equal(t, http.StatusOK, response.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.False(t, payload.Success)
	assert.Contains(t, payload.Message, "-1")
}

func TestUpdateOptionAssetDownloadConcurrency(t *testing.T) {
	cases := []struct {
		name         string
		proxyEnabled bool
		key          string
		value        string
		wantSuccess  bool
		wantMessage  string
	}{
		{name: "代理开启时可改代理并发", proxyEnabled: true, key: "AssetProxyDownloadConcurrency", value: "4", wantSuccess: true},
		{name: "代理开启时不能改直连并发", proxyEnabled: true, key: "AssetDirectDownloadConcurrency", value: "4", wantMessage: "juao-proxy 开启时"},
		{name: "代理开启时直连并发提交原值不算修改", proxyEnabled: true, key: "AssetDirectDownloadConcurrency", value: "8", wantSuccess: true},
		{name: "代理关闭时可改直连并发", proxyEnabled: false, key: "AssetDirectDownloadConcurrency", value: "16", wantSuccess: true},
		{name: "代理关闭时不能改代理并发", proxyEnabled: false, key: "AssetProxyDownloadConcurrency", value: "2", wantMessage: "juao-proxy 关闭时"},
		{name: "并发数上限 16", proxyEnabled: true, key: "AssetProxyDownloadConcurrency", value: "17", wantMessage: "1 到 16"},
		{name: "并发数下限 1", proxyEnabled: false, key: "AssetDirectDownloadConcurrency", value: "0", wantMessage: "1 到 16"},
		{name: "并发数必须是整数", proxyEnabled: true, key: "AssetProxyDownloadConcurrency", value: "1.5", wantMessage: "1 到 16"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			modelManagementDB(t, "sqlite", "")
			setting.AssetDownloadProxyEnabled = tc.proxyEnabled
			setting.AssetProxyDownloadConcurrency = 1
			setting.AssetDirectDownloadConcurrency = 8
			t.Cleanup(func() {
				setting.AssetDownloadProxyEnabled = true
				setting.AssetProxyDownloadConcurrency = 1
				setting.AssetDirectDownloadConcurrency = 8
			})
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(
				http.MethodPut,
				"/api/option/",
				strings.NewReader(`{"key":"`+tc.key+`","value":"`+tc.value+`"}`),
			)

			UpdateOption(context)

			var payload struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.Equal(t, tc.wantSuccess, payload.Success, payload.Message)
			if tc.wantMessage != "" {
				assert.Contains(t, payload.Message, tc.wantMessage)
			}
		})
	}
}
