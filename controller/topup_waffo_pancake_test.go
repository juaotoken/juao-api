package controller

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatWaffoPancakeAmount_UsesDisplayPriceString(t *testing.T) {
	testCases := []struct {
		name     string
		amount   float64
		expected string
	}{
		{name: "whole amount", amount: 29, expected: "29.00"},
		{name: "decimal amount", amount: 29.9, expected: "29.90"},
		{name: "round half up to cents", amount: 29.999, expected: "30.00"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expected, formatWaffoPancakeAmount(tc.amount))
		})
	}
}

func TestGetWaffoPancakePayMoney(t *testing.T) {
	originalUnitPrice := setting.WaffoPancakeUnitPrice
	originalQuotaDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	originalDiscounts := make(map[int]float64, len(operation_setting.GetPaymentSetting().AmountDiscount))
	maps.Copy(originalDiscounts, operation_setting.GetPaymentSetting().AmountDiscount)
	originalTopupGroupRatio := common.TopupGroupRatio2JSONString()

	t.Cleanup(func() {
		setting.WaffoPancakeUnitPrice = originalUnitPrice
		operation_setting.GetGeneralSetting().QuotaDisplayType = originalQuotaDisplayType
		operation_setting.GetPaymentSetting().AmountDiscount = originalDiscounts
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(originalTopupGroupRatio))
	})

	setting.WaffoPancakeUnitPrice = 2.5
	operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{
		10:                           0.8,
		int(common.QuotaPerUnit * 3): 0.5,
		20:                           0,
	}
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"default":1,"vip":1.2}`))

	testCases := []struct {
		name             string
		amount           int64
		group            string
		quotaDisplayType string
		expected         float64
	}{
		{
			name:             "currency display applies unit price group ratio and discount",
			amount:           10,
			group:            "vip",
			quotaDisplayType: operation_setting.QuotaDisplayTypeUSD,
			expected:         24,
		},
		{
			name:             "tokens display converts quota to display units before pricing",
			amount:           int64(common.QuotaPerUnit * 3),
			group:            "vip",
			quotaDisplayType: operation_setting.QuotaDisplayTypeTokens,
			expected:         4.5,
		},
		{
			name:             "non-positive discount falls back to no discount",
			amount:           20,
			group:            "default",
			quotaDisplayType: operation_setting.QuotaDisplayTypeUSD,
			expected:         50,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			operation_setting.GetGeneralSetting().QuotaDisplayType = tc.quotaDisplayType
			actual := getWaffoPancakePayMoney(tc.amount, tc.group)
			require.InDelta(t, tc.expected, actual, 0.000001)
		})
	}
}

func TestWaffoPancakeCNYUnitPriceCheckoutAmount(t *testing.T) {
	originalUnitPrice := setting.WaffoPancakeUnitPrice
	originalQuotaDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	originalDiscounts := make(map[int]float64, len(operation_setting.GetPaymentSetting().AmountDiscount))
	maps.Copy(originalDiscounts, operation_setting.GetPaymentSetting().AmountDiscount)
	originalTopupGroupRatio := common.TopupGroupRatio2JSONString()
	t.Cleanup(func() {
		setting.WaffoPancakeUnitPrice = originalUnitPrice
		operation_setting.GetGeneralSetting().QuotaDisplayType = originalQuotaDisplayType
		operation_setting.GetPaymentSetting().AmountDiscount = originalDiscounts
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(originalTopupGroupRatio))
	})

	setting.WaffoPancakeUnitPrice = 0.1428571
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{}
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"default":1}`))

	testCases := []struct {
		amount   int64
		expected string
	}{
		{amount: 70, expected: "10.00"},
		{amount: 50, expected: "7.14"},
		{amount: 1, expected: "0.14"},
	}
	for _, tc := range testCases {
		require.Equal(t, tc.expected, formatWaffoPancakeAmount(getWaffoPancakePayMoney(tc.amount, "default")))
	}
}

func TestUpdateOptionRejectsInvalidWaffoPancakeUnitPrice(t *testing.T) {
	originalUnitPrice := setting.WaffoPancakeUnitPrice
	t.Cleanup(func() { setting.WaffoPancakeUnitPrice = originalUnitPrice })

	testCases := []struct {
		name string
		body string
	}{
		{name: "empty", body: `{"key":"WaffoPancakeUnitPrice","value":""}`},
		{name: "zero", body: `{"key":"WaffoPancakeUnitPrice","value":0}`},
		{name: "negative", body: `{"key":"WaffoPancakeUnitPrice","value":"-0.1"}`},
		{name: "not a number", body: `{"key":"WaffoPancakeUnitPrice","value":"abc"}`},
		{name: "nan", body: `{"key":"WaffoPancakeUnitPrice","value":"NaN"}`},
		{name: "infinity", body: `{"key":"WaffoPancakeUnitPrice","value":"Inf"}`},
		{name: "above business range", body: `{"key":"WaffoPancakeUnitPrice","value":"10.01"}`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(tc.body))

			UpdateOption(context)

			var payload struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.False(t, payload.Success)
			assert.NotEmpty(t, payload.Message)
			assert.Equal(t, originalUnitPrice, setting.WaffoPancakeUnitPrice)
		})
	}
}

func TestUpdateOptionRejectsInvalidAssetLibrarySettings(t *testing.T) {
	originalQuota, originalRetention := setting.AssetDefaultQuotaMB, setting.AssetRetentionDays
	t.Cleanup(func() { setting.AssetDefaultQuotaMB, setting.AssetRetentionDays = originalQuota, originalRetention })

	for _, body := range []string{
		`{"key":"AssetRetentionDays","value":"-1"}`,
		`{"key":"AssetRetentionDays","value":"3651"}`,
		`{"key":"AssetRetentionDays","value":"1.5"}`,
		`{"key":"AssetRetentionDays","value":"abc"}`,
		`{"key":"AssetDefaultQuotaMB","value":"-5"}`,
		`{"key":"AssetDefaultQuotaMB","value":""}`,
	} {
		t.Run(body, func(t *testing.T) {
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(body))

			UpdateOption(context)

			var payload struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.False(t, payload.Success)
			assert.NotEmpty(t, payload.Message)
			assert.Equal(t, originalRetention, setting.AssetRetentionDays)
			assert.Equal(t, originalQuota, setting.AssetDefaultQuotaMB)
		})
	}
}
