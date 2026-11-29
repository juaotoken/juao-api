package setting

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Waffo Pancake hosted checkout configuration. Gateway is enabled once
// MerchantID + PrivateKey + ProductID are populated (no separate Enabled
// flag, matching Stripe / Creem). StoreID + ProductID are operator-bound
// via SaveWaffoPancakeConfig.
var (
	WaffoPancakeMerchantID string
	WaffoPancakePrivateKey string
	WaffoPancakeReturnURL  string
	WaffoPancakeUnitPrice  float64 = 1.0
	WaffoPancakeMinTopUp   int     = 1
	WaffoPancakeStoreID    string
	WaffoPancakeProductID  string
)

// WaffoPancakeMaxUnitPrice bounds the USD amount charged per one unit of
// site top-up quota. Real values are ~0.14 (CNY display) or 1 (USD display);
// anything above this is treated as an operator typo.
const WaffoPancakeMaxUnitPrice = 10.0

// ParseWaffoPancakeUnitPrice validates the operator-entered USD unit price.
func ParseWaffoPancakeUnitPrice(value string) (float64, error) {
	price, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(price) || math.IsInf(price, 0) {
		return 0, fmt.Errorf("Waffo Pancake 支付单价必须是有效数字")
	}
	if price <= 0 || price > WaffoPancakeMaxUnitPrice {
		return 0, fmt.Errorf("Waffo Pancake 支付单价必须大于 0 且不超过 %v", WaffoPancakeMaxUnitPrice)
	}
	return price, nil
}
