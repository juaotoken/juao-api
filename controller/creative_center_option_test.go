package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func putCreativeCenterURL(t *testing.T, value string) map[string]any {
	t.Helper()
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	body, err := common.Marshal(map[string]string{"key": "CreativeCenterURL", "value": value})
	require.NoError(t, err)
	context.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(string(body)))

	UpdateOption(context)

	var payload map[string]any
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	return payload
}

func keepCreativeCenterURL(t *testing.T) {
	t.Helper()
	previous := setting.CreativeCenterURL
	t.Cleanup(func() { setting.CreativeCenterURL = previous })
}

func setupCreativeCenterDB(t *testing.T) {
	t.Helper()
	prevDB, prevLogDB, prevRedis, prevSQLite := model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath
	prevTypes := [2]common.DatabaseType{common.MainDatabaseType(), common.LogDatabaseType()}
	common.RedisEnabled = false
	common.SQLitePath = filepath.Join(t.TempDir(), "creative-center.db")
	require.NoError(t, model.InitDB())
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}))
	sqlDB, err := model.DB.DB()
	require.NoError(t, err)
	previousMap := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		common.OptionMap = previousMap
		model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath = prevDB, prevLogDB, prevRedis, prevSQLite
		common.SetDatabaseTypes(prevTypes[0], prevTypes[1])
	})
}

func TestCreativeCenterURLDefaultsToTheJuaoCreativeSite(t *testing.T) {
	assert.Equal(t, "https://creative.juaotoken.com", setting.DefaultCreativeCenterURL)
}

func TestUpdateCreativeCenterURLRejectsInvalidAddresses(t *testing.T) {
	keepCreativeCenterURL(t)
	for _, value := range []string{"creative.example.com", "ftp://creative.example.com", "/relative", "https://user:pass@creative.example.com", "javascript:alert(1)", "https://" + strings.Repeat("a", 2100) + ".com"} {
		payload := putCreativeCenterURL(t, value)
		assert.Equal(t, false, payload["success"], value)
		assert.Contains(t, payload["message"], "创意中心 URL", value)
	}
}

func TestUpdateCreativeCenterURLSavesATrimmedAddress(t *testing.T) {
	keepCreativeCenterURL(t)
	setupCreativeCenterDB(t)

	payload := putCreativeCenterURL(t, "  https://studio.example.com/app/  ")

	assert.Equal(t, true, payload["success"], payload["message"])
	assert.Equal(t, "https://studio.example.com/app", setting.CreativeCenterURL)
	var stored model.Option
	require.NoError(t, model.DB.Where(&model.Option{Key: "CreativeCenterURL"}).First(&stored).Error)
	assert.Equal(t, "https://studio.example.com/app", stored.Value)
}

func TestUpdateCreativeCenterURLAcceptsEmptyToHideTheEntry(t *testing.T) {
	keepCreativeCenterURL(t)
	setupCreativeCenterDB(t)

	payload := putCreativeCenterURL(t, "   ")

	assert.Equal(t, true, payload["success"], payload["message"])
	assert.Equal(t, "", setting.CreativeCenterURL)
}

func TestGetStatusAdvertisesCreativeCenterURL(t *testing.T) {
	keepCreativeCenterURL(t)
	setting.CreativeCenterURL = "https://studio.example.com"
	previousMap := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = previousMap })
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)

	GetStatus(context)

	var payload struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.Equal(t, "https://studio.example.com", payload.Data["creative_center_url"])
}
