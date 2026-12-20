package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/logger"
)

// Login failure log: one WARN line per (ip, username, reason) per minute in
// the regular server log, so brute-force targets can be found with
// `grep 'login_failed ip=<IP>'`. The first attempt of a minute is written at
// once with count=1; further attempts in the same minute are summarised in a
// single follow-up line when the minute ends. Passwords are never logged.

const (
	loginFailureMaxUsername = 64
	loginFailureMaxUA       = 200
	loginFailureMaxKeys     = 10000
)

type loginFailureKey struct {
	ip       string
	username string
	reason   string
}

type loginFailureEntry struct {
	minute  int64
	pending int
	ua      string
}

var loginFailures = struct {
	sync.Mutex
	entries map[loginFailureKey]*loginFailureEntry
	once    sync.Once
}{entries: map[loginFailureKey]*loginFailureEntry{}}

var (
	loginFailureNow   = time.Now
	loginFailureWrite = func(ctx context.Context, line string) { logger.LogWarn(ctx, line) }
)

// RecordLoginFailure logs an unsuccessful login attempt. reason is one of the
// model.LoginFailure* values.
func RecordLoginFailure(ctx context.Context, ip, username, reason, userAgent string) {
	loginFailures.once.Do(func() {
		go func() {
			for range time.Tick(time.Minute) {
				FlushLoginFailures()
			}
		}()
	})
	username, _ = truncateRunes(username, loginFailureMaxUsername)
	userAgent, _ = truncateRunes(userAgent, loginFailureMaxUA)
	key := loginFailureKey{ip: ip, username: username, reason: reason}
	minute := loginFailureNow().Unix() / 60

	loginFailures.Lock()
	entry := loginFailures.entries[key]
	if entry != nil && entry.minute == minute {
		entry.pending++
		entry.ua = userAgent
		loginFailures.Unlock()
		return
	}
	var carried []string
	if entry != nil && entry.pending > 0 {
		carried = append(carried, loginFailureLine(key, entry.pending, entry.ua))
	}
	if entry == nil && len(loginFailures.entries) >= loginFailureMaxKeys {
		carried = append(carried, drainLoginFailures(true)...)
	}
	loginFailures.entries[key] = &loginFailureEntry{minute: minute, ua: userAgent}
	loginFailures.Unlock()

	for _, line := range carried {
		loginFailureWrite(context.Background(), line)
	}
	loginFailureWrite(ctx, loginFailureLine(key, 1, userAgent))
}

// FlushLoginFailures writes the summaries of finished minutes.
func FlushLoginFailures() {
	loginFailures.Lock()
	lines := drainLoginFailures(false)
	loginFailures.Unlock()
	for _, line := range lines {
		loginFailureWrite(context.Background(), line)
	}
}

// drainLoginFailures collects pending summaries of finished minutes (or of all
// minutes when all is set) and forgets idle keys. The caller holds the lock.
func drainLoginFailures(all bool) []string {
	minute := loginFailureNow().Unix() / 60
	var lines []string
	for key, entry := range loginFailures.entries {
		if !all && entry.minute >= minute {
			continue
		}
		if entry.pending > 0 {
			lines = append(lines, loginFailureLine(key, entry.pending, entry.ua))
		}
		delete(loginFailures.entries, key)
	}
	return lines
}

func loginFailureLine(key loginFailureKey, count int, userAgent string) string {
	return fmt.Sprintf("login_failed ip=%s reason=%s username=%q count=%d ua=%q", key.ip, key.reason, key.username, count, userAgent)
}
