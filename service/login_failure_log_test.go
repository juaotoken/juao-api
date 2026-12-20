package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoginFailureLogMergesPerMinute(t *testing.T) {
	now := time.Unix(1_800_000_000, 0) // start of a minute
	var lines []string
	previousNow, previousWrite := loginFailureNow, loginFailureWrite
	loginFailureNow = func() time.Time { return now }
	loginFailureWrite = func(_ context.Context, line string) { lines = append(lines, line) }
	loginFailures.once.Do(func() {}) // no background ticker in tests
	t.Cleanup(func() {
		loginFailureNow, loginFailureWrite = previousNow, previousWrite
		loginFailures.Lock()
		clear(loginFailures.entries)
		loginFailures.Unlock()
	})

	for range 1000 {
		RecordLoginFailure(context.Background(), "186.246.53.190", "victim", "wrong_password", "curl/8")
	}
	RecordLoginFailure(context.Background(), "186.246.53.190", "other", "rate_limited", "curl/8")
	require.Len(t, lines, 2, "first attempt of each key is written immediately")
	assert.Equal(t, `login_failed ip=186.246.53.190 reason=wrong_password username="victim" count=1 ua="curl/8"`, lines[0])

	FlushLoginFailures()
	assert.Len(t, lines, 2, "the running minute is not summarised yet")

	now = now.Add(time.Minute)
	FlushLoginFailures()
	require.Len(t, lines, 3, "one summary line for the 999 merged attempts")
	assert.Equal(t, `login_failed ip=186.246.53.190 reason=wrong_password username="victim" count=999 ua="curl/8"`, lines[2])

	long := strings.Repeat("名", 80) + "\nforged=1"
	RecordLoginFailure(context.Background(), "1.1.1.1", long, "user_not_found", strings.Repeat("u", 300))
	last := lines[len(lines)-1]
	assert.Contains(t, last, `username="`+strings.Repeat("名", 64)+`"`)
	assert.NotContains(t, last, "\n", "usernames cannot inject log lines")
	assert.Contains(t, last, `ua="`+strings.Repeat("u", 200)+`"`)
}
