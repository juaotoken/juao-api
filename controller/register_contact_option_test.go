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

func putRegisterContactEmail(t *testing.T, value string) map[string]any {
	t.Helper()
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	body, err := common.Marshal(map[string]string{"key": "RegisterContactEmail", "value": value})
	require.NoError(t, err)
	context.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(string(body)))

	UpdateOption(context)

	var payload map[string]any
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	return payload
}

func keepRegisterContactState(t *testing.T, registerEnabled bool) {
	t.Helper()
	previousEnabled := common.RegisterEnabled
	previousEmail := setting.RegisterContactEmail
	common.RegisterEnabled = registerEnabled
	t.Cleanup(func() {
		common.RegisterEnabled = previousEnabled
		setting.RegisterContactEmail = previousEmail
	})
}

func TestUpdateRegisterContactEmailRejectsInvalidAddress(t *testing.T) {
	keepRegisterContactState(t, false)
	for _, value := range []string{"", "   ", "juao", "juao@", "@juaosc.cn", "juao@juaosc", "a b@juaosc.cn", "Juao <juao@juaosc.cn>", "juao@juaosc.cn,x@y.cn"} {
		payload := putRegisterContactEmail(t, value)
		assert.Equal(t, false, payload["success"], "value %q should be rejected", value)
		assert.Contains(t, payload["message"], "邮箱地址格式不正确", "value %q", value)
	}
	assert.Equal(t, "juao@juaosc.cn", setting.RegisterContactEmail)
}

func TestUpdateRegisterContactEmailBlockedWhileRegistrationEnabled(t *testing.T) {
	keepRegisterContactState(t, true)

	payload := putRegisterContactEmail(t, "sales@juaosc.cn")

	assert.Equal(t, false, payload["success"])
	assert.Contains(t, payload["message"], "注册已启用")
	assert.Equal(t, "juao@juaosc.cn", setting.RegisterContactEmail)
}

func TestUpdateRegisterContactEmailValidatesBeforeRegistrationCheck(t *testing.T) {
	keepRegisterContactState(t, true)

	payload := putRegisterContactEmail(t, "not-an-email")

	assert.Equal(t, false, payload["success"])
	assert.Contains(t, payload["message"], "邮箱地址格式不正确")
}

func TestUpdateRegisterContactEmailSavesWhenRegistrationDisabled(t *testing.T) {
	keepRegisterContactState(t, false)
	prevDB, prevLogDB, prevRedis, prevSQLite := model.DB, model.LOG_DB, common.RedisEnabled, common.SQLitePath
	prevTypes := [2]common.DatabaseType{common.MainDatabaseType(), common.LogDatabaseType()}
	common.RedisEnabled = false
	common.SQLitePath = filepath.Join(t.TempDir(), "register-contact.db")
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

	payload := putRegisterContactEmail(t, "  sales@juaosc.cn ")

	assert.Equal(t, true, payload["success"], payload["message"])
	assert.Equal(t, "sales@juaosc.cn", setting.RegisterContactEmail)
	var stored model.Option
	require.NoError(t, model.DB.Where(&model.Option{Key: "RegisterContactEmail"}).First(&stored).Error)
	assert.Equal(t, "sales@juaosc.cn", stored.Value)
}

func TestNormalizeRegisterContactEmailTrimsAndAcceptsCommonForms(t *testing.T) {
	for input, want := range map[string]string{
		" juao@juaosc.cn ":            "juao@juaosc.cn",
		"first.last+tag@sub.juao.com": "first.last+tag@sub.juao.com",
	} {
		got, err := setting.NormalizeRegisterContactEmail(input)
		require.NoError(t, err, input)
		assert.Equal(t, want, got)
	}
}

func TestGetStatusAdvertisesRegisterContactEmail(t *testing.T) {
	keepRegisterContactState(t, false)
	setting.RegisterContactEmail = "sales@juaosc.cn"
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
	assert.Equal(t, "sales@juaosc.cn", payload.Data["register_contact_email"])
	assert.Equal(t, false, payload.Data["register_enabled"])
}
