package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupArkRouterDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	previousDB, previousType, previousLogType := model.DB, common.MainDatabaseType(), common.LogDatabaseType()
	previousSQLitePath, previousMasterNode, previousRedis := common.SQLitePath, common.IsMasterNode, common.RedisEnabled
	common.SQLitePath = t.TempDir() + "/router-ark.db"
	common.IsMasterNode, common.RedisEnabled = false, false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	database := model.DB
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Ability{}, &model.Task{}))
	t.Cleanup(func() {
		sqlDB, err := database.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		model.DB = previousDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.SQLitePath, common.IsMasterNode, common.RedisEnabled = previousSQLitePath, previousMasterNode, previousRedis
	})
	require.NoError(t, database.Create(&model.User{Id: 92, Username: "ark-user", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 100, Group: "default", AuthVersion: 1}).Error)
	require.NoError(t, database.Create(&model.Token{Id: 1, UserId: 92, Key: "arkrouter", Status: common.TokenStatusEnabled, Name: "ark", ExpiredTime: -1, UnlimitedQuota: true}).Error)
	task := &model.Task{TaskID: "task_ark_public", Platform: constant.TaskPlatform("500"), UserId: 92, Group: "default", Status: model.TaskStatusSuccess, SubmitTime: 1797700000, PrivateData: model.TaskPrivateData{ResultURL: "https://ark.example/v.mp4"}}
	task.Properties.OriginModelName = "doubao-seedance-2-5-260628"
	task.SetData(map[string]any{"status": "SUCCESS", "result_url": "https://ark.example/v.mp4", "total_tokens": 48437})
	require.NoError(t, database.Create(task).Error)
}

func arkEngine() *gin.Engine {
	engine := gin.New()
	SetApiRouter(engine) // the /api management group must not collide with /api/v3
	SetDashScopeVideoRouter(engine)
	SetArkVideoRouter(engine)
	return engine
}

func serveArk(t *testing.T, engine *gin.Engine, method, path, key, body string) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(method, path, nil)
	if body != "" {
		request = httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	var decoded map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &decoded), recorder.Body.String())
	return recorder.Code, decoded
}

func arkErrorOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	errorObject, _ := body["error"].(map[string]any)
	require.NotNil(t, errorObject, body)
	for _, field := range []string{"code", "message", "param", "type"} {
		assert.Contains(t, errorObject, field)
	}
	return errorObject
}

func TestArkRoutesServeTheArkTaskObject(t *testing.T) {
	setupArkRouterDB(t)
	engine := arkEngine()

	status, body := serveArk(t, engine, http.MethodGet, "/api/v3/contents/generations/tasks/task_ark_public", "sk-arkrouter", "")
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, "task_ark_public", body["id"])
	assert.Equal(t, "succeeded", body["status"])
	assert.Equal(t, map[string]any{"completion_tokens": float64(48437), "total_tokens": float64(48437)}, body["usage"])

	status, body = serveArk(t, engine, http.MethodGet, "/api/v3/contents/generations/tasks?page_size=10", "sk-arkrouter", "")
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, float64(1), body["total"])
}

func TestArkRoutesAnswerAuthAndRoutingErrorsInArkShape(t *testing.T) {
	setupArkRouterDB(t)
	engine := arkEngine()

	status, body := serveArk(t, engine, http.MethodGet, "/api/v3/contents/generations/tasks/task_ark_public", "sk-wrong", "")
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Equal(t, "AuthenticationError", arkErrorOf(t, body)["code"])

	status, body = serveArk(t, engine, http.MethodPost, "/api/v3/contents/generations/tasks", "sk-arkrouter",
		`{"model":"doubao-seedance-nope","content":[{"type":"text","text":"x"}]}`)
	assert.GreaterOrEqual(t, status, http.StatusBadRequest)
	errorObject := arkErrorOf(t, body)
	assert.NotEmpty(t, errorObject["code"])

	status, body = serveArk(t, engine, http.MethodDelete, "/api/v3/contents/generations/tasks/task_ark_public", "sk-arkrouter", "")
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "InvalidAction.NotSupported", arkErrorOf(t, body)["code"])
}
