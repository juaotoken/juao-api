package service

import (
	"fmt"
	"net/http"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
)

// CheckInputTokenLimit rejects a request whose estimated input tokens exceed
// the request-check limit. It runs after a channel is selected so the error
// log names that channel; the error is a local rejection that never retries
// and never counts against channel health.
func CheckInputTokenLimit(info *relaycommon.RelayInfo) *types.NewAPIError {
	if !setting.InputTokenLimitEnabled || info == nil {
		return nil
	}
	limit := setting.InputTokenLimit
	tokens := info.GetEstimatePromptTokens()
	if limit <= 0 || tokens <= limit {
		return nil
	}
	return types.NewErrorWithStatusCode(
		fmt.Errorf("输入 token 数 %d 超过上限 %d，请缩短输入后重试", tokens, limit),
		types.ErrorCodeInputTokensExceeded, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
}
