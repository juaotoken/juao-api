package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tiktoken's BPE merge is quadratic in the length of a single regex piece; a
// 6 MiB run of one letter kept a CPU core busy for days in production. Text
// longer than the tokenizer limit must fall back to the linear estimator.
func TestCountTextTokenFallsBackToEstimatorForLongText(t *testing.T) {
	InitTokenEncoders()
	const model = "gpt-4o"
	sentence := "The quick brown fox jumps over the lazy dog, 42 times. "

	atLimit := strings.Repeat(sentence, maxTokenizerTextBytes/len(sentence))
	atLimit += strings.Repeat("x", maxTokenizerTextBytes-len(atLimit))
	require.Len(t, atLimit, maxTokenizerTextBytes)
	overLimit := atLimit + "y"

	tests := []struct {
		name string
		text string
		want int
	}{
		{name: "short text uses tokenizer", text: sentence, want: getTokenNum(getTokenEncoder(model), sentence)},
		{name: "text at limit uses tokenizer", text: atLimit, want: getTokenNum(getTokenEncoder(model), atLimit)},
		{name: "text over limit uses estimator", text: overLimit, want: EstimateTokenByModel(model, overLimit)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, CountTextToken(tt.text, model))
		})
	}

	assert.NotEqual(t, getTokenNum(getTokenEncoder(model), overLimit), EstimateTokenByModel(model, overLimit),
		"fixture must distinguish tokenizer from estimator")
}
