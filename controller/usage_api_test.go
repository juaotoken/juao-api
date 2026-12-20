package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/security_limits"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type usageAPIFixture struct {
	engine *gin.Engine
	alice  int
	bob    int
	base   int64 // Beijing midnight three days ago
	key    string
	logIDs []int // user 1's consume logs in insertion order
}

type usageAPIResponse struct {
	Success bool           `json:"success"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

func newUsageAPIToken(t *testing.T, db *gorm.DB, userID int, key string, mutate func(*model.Token)) {
	t.Helper()
	token := &model.Token{UserId: userID, Key: key, Name: "tk-" + key[:4], Status: common.TokenStatusEnabled,
		ExpiredTime: -1, UnlimitedQuota: true, CreatedTime: common.GetTimestamp()}
	if mutate != nil {
		mutate(token)
	}
	require.NoError(t, db.Create(token).Error)
}

func setupUsageAPIFixture(t *testing.T, kind, dsn string) *usageAPIFixture {
	t.Helper()
	db := modelManagementDB(t, kind, dsn)
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.Token{}, &model.ExportTask{}, &model.SystemTask{}))
	previousQuota, previousExport, previousQuery := common.QuotaPerUnit, common.ExportRateLimitNum, common.UsageQueryRateLimitNum
	common.QuotaPerUnit, common.ExportRateLimitNum, common.UsageQueryRateLimitNum = 500000, 1000, 1000
	security_limits.Apply(nil) // rebuild the runtime limits from the values above
	t.Cleanup(func() {
		common.QuotaPerUnit, common.ExportRateLimitNum, common.UsageQueryRateLimitNum = previousQuota, previousExport, previousQuery
		security_limits.Apply(nil)
	})

	fixture := &usageAPIFixture{key: "usagekeyalice0000000000000000000000000000000000a"}
	for _, name := range []string{"alice", "bob"} {
		user := &model.User{Username: name, Password: "x", Status: common.UserStatusEnabled, Group: "default", AffCode: "aff-" + name}
		require.NoError(t, db.Create(user).Error)
		if name == "alice" {
			fixture.alice = user.Id
		} else {
			fixture.bob = user.Id
		}
	}
	alice, bob := fixture.alice, fixture.bob
	newUsageAPIToken(t, db, alice, fixture.key, nil)

	now := time.Now().In(time.FixedZone("CST", 8*3600))
	fixture.base = time.Date(now.Year(), now.Month(), now.Day()-3, 0, 0, 0, 0, now.Location()).Unix()
	base := fixture.base
	logs := []*model.Log{
		// day 1: m1 twice; the second row is the last second of the Beijing day
		{UserId: alice, Type: model.LogTypeConsume, CreatedAt: base + 100, ModelName: "m1", TokenName: "t1", Group: "g1", Quota: 500000, PromptTokens: 100, CompletionTokens: 10, Ip: "9.9.9.9", ChannelId: 7, RequestId: "r1",
			Other: `{"cache_tokens":50,"cache_write_tokens":20,"admin_info":{"channel_id":7}}`},
		{UserId: alice, Type: model.LogTypeConsume, CreatedAt: base + 86399, ModelName: "m1", TokenName: "t1", Group: "g1", Quota: 250000, PromptTokens: 200, CompletionTokens: 20, RequestId: "r2",
			Other: `{"cache_creation_tokens":0,"cache_creation_tokens_5m":30,"cache_creation_tokens_1h":40}`},
		// day 2: one row with empty other, one with malformed other
		{UserId: alice, Type: model.LogTypeConsume, CreatedAt: base + 86400, ModelName: "m2", TokenName: "t2", Group: "g1", Quota: 100, RequestId: "r3", Other: ""},
		{UserId: alice, Type: model.LogTypeConsume, CreatedAt: base + 86405, ModelName: "m1", TokenName: "t1", Group: "g1", Quota: 0, RequestId: "r4", Other: "not json"},
	}
	for _, log := range logs {
		require.NoError(t, db.Create(log).Error)
		fixture.logIDs = append(fixture.logIDs, log.Id)
	}
	// noise: another log type and another user
	require.NoError(t, db.Create(&model.Log{UserId: alice, Type: model.LogTypeTopup, CreatedAt: base + 150, ModelName: "m1", Quota: 123}).Error)
	require.NoError(t, db.Create(&model.Log{UserId: bob, Type: model.LogTypeConsume, CreatedAt: base + 200, ModelName: "m1", Quota: 999, Other: `{"cache_tokens":1}`}).Error)

	gin.SetMode(gin.TestMode)
	fixture.engine = gin.New()
	usageRouter := fixture.engine.Group("/v1/usage", middleware.UsageAPIAuth())
	usageRouter.GET("/report", middleware.UsageQueryRateLimit(), GetUsageReport)
	usageRouter.GET("/logs", middleware.UsageQueryRateLimit(), GetUsageLogs)
	usageRouter.POST("/export", middleware.UsageExportRateLimit(), CreateUsageExport)
	usageRouter.GET("/export/:task_id", GetUsageExport)
	usageRouter.GET("/export/:task_id/download", DownloadUsageExport)
	return fixture
}

func (f *usageAPIFixture) call(t *testing.T, method, path string, query url.Values, body string, key string) (int, usageAPIResponse) {
	t.Helper()
	if query != nil {
		path += "?" + query.Encode()
	}
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Authorization", "Bearer sk-"+key)
	recorder := httptest.NewRecorder()
	f.engine.ServeHTTP(recorder, request)
	var response usageAPIResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response), recorder.Body.String())
	return recorder.Code, response
}

func (f *usageAPIFixture) rangeQuery(extra map[string]string) url.Values {
	query := url.Values{"start_time": {fmt.Sprint(f.base)}, "end_time": {fmt.Sprint(f.base + 2*86400 - 1)}}
	for key, value := range extra {
		query.Set(key, value)
	}
	return query
}

// 聚合、明细、导出在三种主库上行为一致：缓存 token 从 other JSON 中用各方言
// 的 JSON 函数取出，空/非法 JSON 记 0 而不是让整个查询失败。
func TestUsageAPIDatabaseMatrix(t *testing.T) {
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			f := setupUsageAPIFixture(t, dialect.kind, os.Getenv(dialect.env))

			t.Run("report by model per Beijing day", func(t *testing.T) {
				status, response := f.call(t, http.MethodGet, "/v1/usage/report", f.rangeQuery(nil), "", f.key)
				require.Equal(t, http.StatusOK, status, response.Message)
				buckets := response.Data["data"].([]any)
				require.Len(t, buckets, 2)
				day1 := buckets[0].(map[string]any)
				assert.EqualValues(t, f.base, day1["bucket_start_time"])
				assert.Equal(t, []any{map[string]any{
					"model_name": "m1", "requests": float64(2), "input_tokens": float64(300), "output_tokens": float64(30),
					"cache_read_tokens": float64(50), "cache_write_tokens": float64(90), "quota": float64(750000), "amount_cny": "1.5000",
				}}, day1["results"])
				day2 := buckets[1].(map[string]any)
				assert.EqualValues(t, f.base+86400, day2["bucket_start_time"])
				assert.Equal(t, []any{
					map[string]any{"model_name": "m1", "requests": float64(1), "input_tokens": float64(0), "output_tokens": float64(0),
						"cache_read_tokens": float64(0), "cache_write_tokens": float64(0), "quota": float64(0), "amount_cny": "0.0000"},
					map[string]any{"model_name": "m2", "requests": float64(1), "input_tokens": float64(0), "output_tokens": float64(0),
						"cache_read_tokens": float64(0), "cache_write_tokens": float64(0), "quota": float64(100), "amount_cny": "0.0002"},
				}, day2["results"])
			})

			t.Run("report hourly buckets and combined dimensions", func(t *testing.T) {
				status, response := f.call(t, http.MethodGet, "/v1/usage/report",
					f.rangeQuery(map[string]string{"bucket_width": "1h", "group_by": "token_name,group"}), "", f.key)
				require.Equal(t, http.StatusOK, status, response.Message)
				buckets := response.Data["data"].([]any)
				require.Len(t, buckets, 48)
				first := buckets[0].(map[string]any)["results"].([]any)
				require.Len(t, first, 1)
				assert.Equal(t, "t1", first[0].(map[string]any)["token_name"])
				assert.Equal(t, "g1", first[0].(map[string]any)["group"])
				assert.NotContains(t, first[0], "model_name")
				assert.Empty(t, buckets[1].(map[string]any)["results"])
			})

			t.Run("logs page by cursor without ip or channel", func(t *testing.T) {
				status, page1 := f.call(t, http.MethodGet, "/v1/usage/logs", f.rangeQuery(map[string]string{"limit": "2"}), "", f.key)
				require.Equal(t, http.StatusOK, status, page1.Message)
				rows := page1.Data["data"].([]any)
				require.Len(t, rows, 2)
				assert.EqualValues(t, f.logIDs[3], rows[0].(map[string]any)["id"])
				assert.EqualValues(t, f.logIDs[2], rows[1].(map[string]any)["id"])
				assert.Equal(t, true, page1.Data["has_more"])
				assert.EqualValues(t, f.logIDs[2], page1.Data["next_after_id"])

				status, page2 := f.call(t, http.MethodGet, "/v1/usage/logs",
					f.rangeQuery(map[string]string{"limit": "2", "after_id": fmt.Sprint(page1.Data["next_after_id"])}), "", f.key)
				require.Equal(t, http.StatusOK, status, page2.Message)
				rows = page2.Data["data"].([]any)
				require.Len(t, rows, 2)
				assert.Equal(t, false, page2.Data["has_more"])
				assert.Nil(t, page2.Data["next_after_id"])
				oldest := rows[1].(map[string]any)
				assert.EqualValues(t, f.logIDs[0], oldest["id"])
				assert.EqualValues(t, 50, oldest["cache_read_tokens"])
				assert.EqualValues(t, 20, oldest["cache_write_tokens"])
				assert.Equal(t, "1.0000", oldest["amount_cny"])
				assert.Equal(t, "消费", oldest["type_name"])
				assert.NotContains(t, oldest, "ip")
				assert.NotContains(t, oldest, "channel")
				assert.NotContains(t, oldest, "channel_id")
				assert.EqualValues(t, 70, rows[0].(map[string]any)["cache_write_tokens"])
			})

			t.Run("logs filter by model", func(t *testing.T) {
				status, response := f.call(t, http.MethodGet, "/v1/usage/logs", f.rangeQuery(map[string]string{"model_name": "m2"}), "", f.key)
				require.Equal(t, http.StatusOK, status, response.Message)
				require.Len(t, response.Data["data"].([]any), 1)
			})

			t.Run("export submit, status, not yet downloadable, queue cap", func(t *testing.T) {
				body := fmt.Sprintf(`{"start_time":%d,"end_time":%d}`, f.base, f.base+86400)
				status, submitted := f.call(t, http.MethodPost, "/v1/usage/export", nil, body, f.key)
				require.Equal(t, http.StatusAccepted, status, submitted.Message)
				taskID := submitted.Data["task_id"].(string)
				assert.Equal(t, "pending", submitted.Data["status"])

				status, progress := f.call(t, http.MethodGet, "/v1/usage/export/"+taskID, nil, "", f.key)
				require.Equal(t, http.StatusOK, status)
				assert.Equal(t, taskID, progress.Data["task_id"])

				status, download := f.call(t, http.MethodGet, "/v1/usage/export/"+taskID+"/download", nil, "", f.key)
				assert.Equal(t, http.StatusBadRequest, status)
				assert.Equal(t, "导出文件不可下载", download.Message)

				for range 2 {
					status, _ = f.call(t, http.MethodPost, "/v1/usage/export", nil, body, f.key)
					require.Equal(t, http.StatusAccepted, status)
				}
				status, full := f.call(t, http.MethodPost, "/v1/usage/export", nil, body, f.key)
				assert.Equal(t, http.StatusTooManyRequests, status)
				assert.Contains(t, full.Message, "导出任务过多")
			})
		})
	}
}

// 鉴权、权限与参数校验只依赖请求本身，不随数据库方言变化，只在 SQLite 上跑。
func TestUsageAPIRejectsBadRequests(t *testing.T) {
	f := setupUsageAPIFixture(t, "sqlite", "")
	db := model.DB
	newUsageAPIToken(t, db, f.alice, "usagekeydisabled000000000000000000000000000000000", func(token *model.Token) {
		token.Status = common.TokenStatusDisabled
	})
	newUsageAPIToken(t, db, f.alice, "usagekeyiplimit0000000000000000000000000000000000", func(token *model.Token) {
		allow := "10.1.2.3"
		token.AllowIps = &allow
	})
	newUsageAPIToken(t, db, f.alice, "usagekeymodels00000000000000000000000000000000000", func(token *model.Token) {
		token.ModelLimitsEnabled = true
		token.ModelLimits = "m1"
	})
	newUsageAPIToken(t, db, f.alice, "usagekeyexpired0000000000000000000000000000000000", func(token *model.Token) {
		token.ExpiredTime = common.GetTimestamp() - 60
	})
	newUsageAPIToken(t, db, f.alice, "usagekeyexhausted00000000000000000000000000000000", func(token *model.Token) {
		token.UnlimitedQuota = false
		token.RemainQuota = 0
		token.Status = common.TokenStatusExhausted
	})
	newUsageAPIToken(t, db, f.bob, "usagekeybob000000000000000000000000000000000000000", nil)
	day := int64(86400)

	cases := []struct {
		name        string
		method      string
		path        string
		query       url.Values
		body        string
		key         string
		wantStatus  int
		wantMessage string
	}{
		{name: "unknown token", method: http.MethodGet, path: "/v1/usage/report", query: f.rangeQuery(nil), key: "nosuchkey", wantStatus: http.StatusUnauthorized, wantMessage: "Invalid token"},
		{name: "disabled token", method: http.MethodGet, path: "/v1/usage/report", query: f.rangeQuery(nil), key: "usagekeydisabled000000000000000000000000000000000", wantStatus: http.StatusUnauthorized, wantMessage: "Invalid token"},
		{name: "ip not allowed", method: http.MethodGet, path: "/v1/usage/report", query: f.rangeQuery(nil), key: "usagekeyiplimit0000000000000000000000000000000000", wantStatus: http.StatusForbidden, wantMessage: "您的 IP 不在令牌允许访问的列表中"},
		{name: "model outside token limits", method: http.MethodGet, path: "/v1/usage/logs", query: f.rangeQuery(map[string]string{"model_name": "m2"}), key: "usagekeymodels00000000000000000000000000000000000", wantStatus: http.StatusForbidden, wantMessage: "m2"},
		{name: "wildcard export with model limits", method: http.MethodPost, path: "/v1/usage/export", body: fmt.Sprintf(`{"start_time":%d,"end_time":%d,"model_name":"m%%"}`, f.base, f.base+day), key: "usagekeymodels00000000000000000000000000000000000", wantStatus: http.StatusForbidden, wantMessage: "m%"},
		{name: "missing start", method: http.MethodGet, path: "/v1/usage/report", query: url.Values{"end_time": {fmt.Sprint(f.base)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "start_time is required"},
		{name: "non-numeric start_time", method: http.MethodGet, path: "/v1/usage/report", query: url.Values{"start_time": {"abc"}, "end_time": {fmt.Sprint(f.base)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "start_time 必须是秒级整数时间戳"},
		{name: "non-integer after_id", method: http.MethodGet, path: "/v1/usage/logs", query: f.rangeQuery(map[string]string{"after_id": "abc"}), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "after_id 必须是正整数"},
		{name: "null after_id", method: http.MethodGet, path: "/v1/usage/logs", query: f.rangeQuery(map[string]string{"after_id": "null"}), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "after_id 必须是正整数"},
		{name: "report span 31 days plus 1 second", method: http.MethodGet, path: "/v1/usage/report", query: url.Values{"start_time": {fmt.Sprint(f.base - 30*day)}, "end_time": {fmt.Sprint(f.base + day)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "查询时间跨度不能超过 31 天"},
		{name: "export start after end", method: http.MethodPost, path: "/v1/usage/export", body: fmt.Sprintf(`{"start_time":%d,"end_time":%d}`, f.base+day, f.base), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "end_time 不能早于 start_time"},
		{name: "expired token", method: http.MethodGet, path: "/v1/usage/report", query: f.rangeQuery(nil), key: "usagekeyexpired0000000000000000000000000000000000", wantStatus: http.StatusUnauthorized, wantMessage: "Invalid token"},
		{name: "millisecond timestamps", method: http.MethodGet, path: "/v1/usage/logs", query: url.Values{"start_time": {fmt.Sprint(f.base * 1000)}, "end_time": {fmt.Sprint(f.base*1000 + 1000)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "秒级"},
		{name: "report over 31 days", method: http.MethodGet, path: "/v1/usage/report", query: url.Values{"start_time": {fmt.Sprint(f.base - 31*day)}, "end_time": {fmt.Sprint(f.base + 1)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "31 天"},
		{name: "logs over 7 days", method: http.MethodGet, path: "/v1/usage/logs", query: url.Values{"start_time": {fmt.Sprint(f.base - 7*day)}, "end_time": {fmt.Sprint(f.base + 1)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "7 天"},
		{name: "older than 90 days", method: http.MethodGet, path: "/v1/usage/report", query: url.Values{"start_time": {fmt.Sprint(f.base - 95*day)}, "end_time": {fmt.Sprint(f.base - 94*day)}}, key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "90 天"},
		{name: "bad bucket width", method: http.MethodGet, path: "/v1/usage/report", query: f.rangeQuery(map[string]string{"bucket_width": "1w"}), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "bucket_width"},
		{name: "bad group_by", method: http.MethodGet, path: "/v1/usage/report", query: f.rangeQuery(map[string]string{"group_by": "model,channel"}), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "group_by"},
		{name: "bad log_type", method: http.MethodGet, path: "/v1/usage/logs", query: f.rangeQuery(map[string]string{"log_type": "3"}), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "log_type"},
		{name: "limit over 1000", method: http.MethodGet, path: "/v1/usage/logs", query: f.rangeQuery(map[string]string{"limit": "1001"}), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "limit"},
		{name: "export over 31 days", method: http.MethodPost, path: "/v1/usage/export", body: fmt.Sprintf(`{"start_time":%d,"end_time":%d}`, f.base-31*day, f.base+1), key: f.key, wantStatus: http.StatusBadRequest, wantMessage: "31 天"},
		{name: "unknown export task", method: http.MethodGet, path: "/v1/usage/export/nope", key: f.key, wantStatus: http.StatusNotFound, wantMessage: "task not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, response := f.call(t, tc.method, tc.path, tc.query, tc.body, tc.key)
			assert.Equal(t, tc.wantStatus, status)
			assert.False(t, response.Success)
			assert.Contains(t, response.Message, tc.wantMessage)
		})
	}

	t.Run("another account cannot read the task", func(t *testing.T) {
		status, submitted := f.call(t, http.MethodPost, "/v1/usage/export", nil,
			fmt.Sprintf(`{"start_time":%d,"end_time":%d}`, f.base, f.base+day), f.key)
		require.Equal(t, http.StatusAccepted, status, submitted.Message)
		status, response := f.call(t, http.MethodGet, "/v1/usage/export/"+submitted.Data["task_id"].(string), nil, "",
			"usagekeybob000000000000000000000000000000000000000")
		assert.Equal(t, http.StatusNotFound, status)
		assert.Equal(t, "task not found", response.Message)
	})

	t.Run("exhausted token can still read its bills", func(t *testing.T) {
		status, response := f.call(t, http.MethodGet, "/v1/usage/report", f.rangeQuery(nil), "", "usagekeyexhausted00000000000000000000000000000000")
		assert.Equal(t, http.StatusOK, status, response.Message)
	})

	t.Run("span of exactly 31 days is accepted", func(t *testing.T) {
		start := f.base - 28*day
		status, response := f.call(t, http.MethodGet, "/v1/usage/report",
			url.Values{"start_time": {fmt.Sprint(start)}, "end_time": {fmt.Sprint(start + 31*day - 1)}}, "", f.key)
		assert.Equal(t, http.StatusOK, status, response.Message)
		assert.Len(t, response.Data["data"].([]any), 31)
	})

	t.Run("topup logs carry the credited amount", func(t *testing.T) {
		model.RecordTopupQuotaLog(f.alice, "通过兑换码充值 ¥500", 250000000)
		now := common.GetTimestamp()
		status, response := f.call(t, http.MethodGet, "/v1/usage/logs",
			url.Values{"start_time": {fmt.Sprint(now - 3600)}, "end_time": {fmt.Sprint(now + 60)}, "log_type": {"1"}}, "", f.key)
		require.Equal(t, http.StatusOK, status, response.Message)
		rows := response.Data["data"].([]any)
		require.Len(t, rows, 1)
		assert.Equal(t, "500.0000", rows[0].(map[string]any)["amount_cny"])
		assert.Equal(t, "充值", rows[0].(map[string]any)["type_name"])
	})

	t.Run("query and export rate limits say which limit was hit", func(t *testing.T) {
		security_limits.Apply(map[string]string{"security_limits.uq.count": "1", "security_limits.ex.count": "1"})
		t.Cleanup(func() { security_limits.Apply(nil) })
		limited := gin.New()
		group := limited.Group("/v1/usage", middleware.UsageAPIAuth())
		group.GET("/logs", middleware.UsageQueryRateLimit(), GetUsageLogs)
		group.POST("/export", middleware.UsageExportRateLimit(), CreateUsageExport)
		hit := func(method, path, body string, query url.Values) usageAPIResponse {
			for range 3 {
				target := path
				if query != nil {
					target += "?" + query.Encode()
				}
				request := httptest.NewRequest(method, target, bytes.NewBufferString(body))
				request.Header.Set("Authorization", "Bearer sk-"+f.key)
				recorder := httptest.NewRecorder()
				limited.ServeHTTP(recorder, request)
				if recorder.Code == http.StatusTooManyRequests {
					var response usageAPIResponse
					require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
					return response
				}
			}
			t.Fatalf("%s was never rate limited", path)
			return usageAPIResponse{}
		}
		assert.Contains(t, hit(http.MethodGet, "/v1/usage/logs", "", f.rangeQuery(nil)).Message, "查询过于频繁")
		exportBody := fmt.Sprintf(`{"start_time":%d,"end_time":%d,"model_name":"no-such-model"}`, f.base, f.base+day)
		assert.Contains(t, hit(http.MethodPost, "/v1/usage/export", exportBody, nil).Message, "导出提交过于频繁")
	})
}

// 数据库出错时只返回固定文案，SQL、表名等内部错误原文只写服务端日志。
func TestUsageAPIHidesInternalErrors(t *testing.T) {
	f := setupUsageAPIFixture(t, "sqlite", "")
	require.NoError(t, model.LOG_DB.Migrator().DropTable(&model.Log{}))

	status, response := f.call(t, http.MethodGet, "/v1/usage/report", f.rangeQuery(nil), "", f.key)
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, "查询用量失败", response.Message)

	status, response = f.call(t, http.MethodGet, "/v1/usage/logs", f.rangeQuery(nil), "", f.key)
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, "查询日志失败", response.Message)
}
