package controller

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupArkVideoDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	prevDB, prevLogDB, prevRedis, prevSQLite := model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath
	prevTypes := [2]common.DatabaseType{common.MainDatabaseType(), common.LogDatabaseType()}
	common.RedisEnabled = false
	common.SQLitePath = filepath.Join(t.TempDir(), "ark-video.db")
	require.NoError(t, model.InitDB())
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	sqlDB, err := model.DB.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = sqlDB.Close()
		model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath = prevDB, prevLogDB, prevRedis, prevSQLite
		common.SetDatabaseTypes(prevTypes[0], prevTypes[1])
	})
}

func seedArkVideoTask(t *testing.T, userID int, taskID string, status model.TaskStatus, platform constant.TaskPlatform) {
	t.Helper()
	task := &model.Task{TaskID: taskID, UserId: userID, Status: status, Platform: platform, SubmitTime: 1797700000, Data: []byte(`{}`)}
	task.Properties.OriginModelName = "doubao-seedance-2-5-260628"
	if status == model.TaskStatusSuccess {
		task.PrivateData.ResultURL = "https://ark.example/" + taskID + ".mp4"
	}
	require.NoError(t, model.DB.Create(task).Error)
}

// arkVideoRequest runs handler for userID on method path and decodes the body.
func arkVideoRequest(t *testing.T, handler gin.HandlerFunc, userID int, method, path string, params gin.Params) (int, map[string]any) {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, path, nil)
	c.Params = params
	c.Set("id", userID)
	c.Set(common.RequestIdKey, "req-test")
	handler(c)
	var body map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &body), recorder.Body.String())
	return recorder.Code, body
}

const arkPath = "/api/v3/contents/generations/tasks"

func TestArkVideoTaskReturnsTheArkObject(t *testing.T) {
	setupArkVideoDB(t)
	seedArkVideoTask(t, 1, "task_ok", model.TaskStatusSuccess, volcVideoPlatform)

	status, body := arkVideoRequest(t, RelayArkVideoTask, 1, http.MethodGet, arkPath+"/task_ok", gin.Params{{Key: "task_id", Value: "task_ok"}})

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "task_ok", body["id"])
	assert.Equal(t, "succeeded", body["status"])
	assert.Equal(t, "doubao-seedance-2-5-260628", body["model"])
	assert.Equal(t, map[string]any{"video_url": "https://ark.example/task_ok.mp4"}, body["content"])
	assert.NotContains(t, body, "code", "no gateway envelope")
	assert.NotContains(t, body, "data", "no gateway envelope")
}

func TestArkVideoTaskAnswersNotFoundForOthersTasksAndOtherPlatforms(t *testing.T) {
	setupArkVideoDB(t)
	seedArkVideoTask(t, 2, "task_someone_else", model.TaskStatusSuccess, volcVideoPlatform)
	seedArkVideoTask(t, 1, "task_dashscope", model.TaskStatusSuccess, dashScopeVideoPlatform)

	for _, id := range []string{"task_someone_else", "task_dashscope", "task_missing"} {
		status, body := arkVideoRequest(t, RelayArkVideoTask, 1, http.MethodGet, arkPath+"/"+id, gin.Params{{Key: "task_id", Value: id}})
		assert.Equal(t, http.StatusNotFound, status, id)
		assert.Equal(t, map[string]any{
			"code": "ResourceNotFound", "message": "The specified resource `" + id + "` is not found. Request id: req-test",
			"param": "", "type": "NotFound",
		}, body["error"], id)
	}
}

func TestArkVideoListPagesNewestFirst(t *testing.T) {
	setupArkVideoDB(t)
	seedArkVideoTask(t, 1, "task_1", model.TaskStatusSuccess, volcVideoPlatform)
	seedArkVideoTask(t, 1, "task_2", model.TaskStatusQueued, volcVideoPlatform)
	seedArkVideoTask(t, 1, "task_3", model.TaskStatusFailure, volcVideoPlatform)
	seedArkVideoTask(t, 2, "task_other", model.TaskStatusSuccess, volcVideoPlatform)

	status, body := arkVideoRequest(t, RelayArkVideoList, 1, http.MethodGet, arkPath+"?page_num=1&page_size=2", nil)

	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, float64(3), body["total"])
	items, _ := body["items"].([]any)
	require.Len(t, items, 2)
	assert.Equal(t, "task_3", items[0].(map[string]any)["id"])
	assert.Equal(t, "failed", items[0].(map[string]any)["status"])
	assert.Equal(t, "task_2", items[1].(map[string]any)["id"])
	assert.Equal(t, []string{"items", "total"}, slices.Sorted(maps.Keys(body)))
}

func TestArkVideoListFilters(t *testing.T) {
	setupArkVideoDB(t)
	seedArkVideoTask(t, 1, "task_1", model.TaskStatusSuccess, volcVideoPlatform)
	seedArkVideoTask(t, 1, "task_2", model.TaskStatusQueued, volcVideoPlatform)
	seedArkVideoTask(t, 1, "task_3", model.TaskStatusSuccess, volcVideoPlatform)

	_, body := arkVideoRequest(t, RelayArkVideoList, 1, http.MethodGet, arkPath+"?filter.status=succeeded&filter.task_ids=task_1&filter.task_ids=task_2", nil)
	assert.Equal(t, float64(1), body["total"])
	assert.Equal(t, "task_1", body["items"].([]any)[0].(map[string]any)["id"])

	_, body = arkVideoRequest(t, RelayArkVideoList, 1, http.MethodGet, arkPath+"?filter.status=cancelled", nil)
	assert.Equal(t, float64(0), body["total"])
	assert.Equal(t, []any{}, body["items"], "an empty page is an empty array, not null")

	_, body = arkVideoRequest(t, RelayArkVideoList, 1, http.MethodGet, arkPath+"?filter.model=doubao-seedance-2-5-260628", nil)
	assert.Equal(t, float64(3), body["total"])
}

func TestArkVideoListRejectsInvalidParameters(t *testing.T) {
	setupArkVideoDB(t)
	for query, param := range map[string]string{
		"page_num=0":         "page_num",
		"page_num=501":       "page_num",
		"page_num=x":         "page_num",
		"page_size=0":        "page_size",
		"page_size=501":      "page_size",
		"filter.status=done": "filter.status",
	} {
		status, body := arkVideoRequest(t, RelayArkVideoList, 1, http.MethodGet, arkPath+"?"+query, nil)
		assert.Equal(t, http.StatusBadRequest, status, query)
		errorObject, _ := body["error"].(map[string]any)
		require.NotNil(t, errorObject, query)
		assert.Equal(t, "InvalidParameter", errorObject["code"], query)
		assert.Equal(t, param, errorObject["param"], query)
		assert.Equal(t, "BadRequest", errorObject["type"], query)
	}
}

func TestArkVideoDeleteIsNotSupportedYet(t *testing.T) {
	setupArkVideoDB(t)
	seedArkVideoTask(t, 1, "task_ok", model.TaskStatusSuccess, volcVideoPlatform)

	status, body := arkVideoRequest(t, RelayArkVideoDelete, 1, http.MethodDelete, arkPath+"/task_ok", gin.Params{{Key: "task_id", Value: "task_ok"}})
	assert.Equal(t, http.StatusBadRequest, status)
	errorObject := body["error"].(map[string]any)
	assert.Equal(t, "InvalidAction.NotSupported", errorObject["code"])
	assert.Contains(t, errorObject["message"], "暂不支持")

	status, body = arkVideoRequest(t, RelayArkVideoDelete, 1, http.MethodDelete, arkPath+"/task_missing", gin.Params{{Key: "task_id", Value: "task_missing"}})
	assert.Equal(t, http.StatusNotFound, status, "an unknown task is not found first, as on Ark")
	assert.Equal(t, "ResourceNotFound", body["error"].(map[string]any)["code"])
}

func TestArkErrorFormatRewritesHostErrors(t *testing.T) {
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "req-mw"); c.Next() }, ArkErrorFormat())
	engine.GET("/denied", func(c *gin.Context) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"message": "无效的令牌", "type": "new_api_error"}})
	})
	engine.GET("/ok", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"id": "task_1"}) })

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/denied", nil))
	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.JSONEq(t, `{"error":{"code":"AuthenticationError","message":"无效的令牌. Request id: req-mw","param":"","type":"Unauthorized"}}`, recorder.Body.String())

	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/ok", nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, `{"id":"task_1"}`, recorder.Body.String())
}
