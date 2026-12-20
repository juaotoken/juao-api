package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
)

// Task callbacks: the gateway notifies the client's callback URL of task
// status changes itself. The URL is recorded at submit and never sent
// upstream, so no vendor can bypass the gateway and call the client directly.
// Notifications go through the task_callbacks outbox: a status change queues
// one, the worker delivers it and retries terminal ones.

const (
	// MaxTaskCallbackURLLength bounds the callback URL a client may register.
	MaxTaskCallbackURLLength = 2048

	taskCallbackTimeout      = 5 * time.Second
	taskCallbackLease        = 60 * time.Second
	taskCallbackBatchSize    = 20
	taskCallbackConcurrency  = 8
	taskCallbackIdleInterval = 2 * time.Second
	taskCallbackRetention    = 7 * 24 * time.Hour
	taskCallbackCleanupEvery = time.Hour
	taskCallbackMaxBodyRead  = 64 << 10
	// A terminal status (succeeded / failed) is tried up to 3 times; an
	// intermediate one once, as Ark resellers deliver them.
	taskCallbackTerminalAttempts = 3
)

// taskCallbackRetryDelays is the wait before the 2nd and 3rd attempt.
var taskCallbackRetryDelays = []time.Duration{10 * time.Second, 60 * time.Second}

// TaskCallbackRenderer renders the callback body of a task in one format.
type TaskCallbackRenderer func(task *model.Task) any

var (
	taskCallbackRenderersMu sync.RWMutex
	taskCallbackRenderers   = map[string]TaskCallbackRenderer{}
)

// RegisterTaskCallbackRenderer registers the body renderer of a callback
// format (model.TaskCallbackFormat*). The relay package registers them at
// init, since the renderers need relay-level views of a task.
func RegisterTaskCallbackRenderer(format string, render TaskCallbackRenderer) {
	taskCallbackRenderersMu.Lock()
	defer taskCallbackRenderersMu.Unlock()
	taskCallbackRenderers[format] = render
}

func taskCallbackRenderer(format string) TaskCallbackRenderer {
	taskCallbackRenderersMu.RLock()
	defer taskCallbackRenderersMu.RUnlock()
	return taskCallbackRenderers[format]
}

// taskCallbackStatus folds the platform task status into the states a client
// is notified of; changes within one state (NOT_START → QUEUED) are silent.
func taskCallbackStatus(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSuccess:
		return "succeeded"
	case model.TaskStatusFailure:
		return "failed"
	case model.TaskStatusInProgress:
		return "running"
	default:
		return "queued"
	}
}

// taskCallbackProtection is the SSRF policy for client callback URLs. Like
// asset URLs it ignores the global fetch setting: private, loopback and
// link-local targets are always refused. Callback servers often listen on a
// high port, so 1024-65535 is allowed besides 80 and 443.
func taskCallbackProtection() (*common.SSRFProtection, error) {
	return common.NewSSRFProtectionFromFetchSetting(false, false, false, nil, nil,
		[]string{"80", "443", "1024-65535"}, false)
}

// ValidateTaskCallbackURL checks a client callback URL at submit: an absolute
// http(s) URL without credentials, within length, whose literal host and port
// pass the callback SSRF policy. Hostnames are re-checked against every
// resolved address when the notification is delivered.
func ValidateTaskCallbackURL(raw string) error {
	if len(raw) > MaxTaskCallbackURLLength {
		return fmt.Errorf("callback_url must be at most %d characters", MaxTaskCallbackURLLength)
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return errors.New("callback_url must be an absolute http or https URL")
	}
	if parsed.User != nil {
		return errors.New("callback_url must not contain credentials")
	}
	protection, err := taskCallbackProtection()
	if err != nil {
		return err
	}
	if err := protection.ValidateURL(raw); err != nil {
		return fmt.Errorf("callback_url is not allowed: %w", err)
	}
	return nil
}

// EnqueueTaskCallback queues a notification after a task's status changed
// from `from` to task.Status, if the client registered a callback and the
// notified state changed. The body is rendered now, so it reports the state
// the task was in at this transition.
func EnqueueTaskCallback(ctx context.Context, task *model.Task, from model.TaskStatus) {
	if task == nil || task.PrivateData.Callback == nil || strings.TrimSpace(task.PrivateData.Callback.URL) == "" {
		return
	}
	status := taskCallbackStatus(task.Status)
	if status == taskCallbackStatus(from) {
		return
	}
	target := task.PrivateData.Callback
	render := taskCallbackRenderer(target.Format)
	if render == nil {
		logger.LogError(ctx, fmt.Sprintf("task %s callback: no renderer for format %q", task.TaskID, target.Format))
		return
	}
	payload, err := common.Marshal(render(task))
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("task %s callback: render failed: %s", task.TaskID, err.Error()))
		return
	}
	maxAttempts := 1
	if status == "succeeded" || status == "failed" {
		maxAttempts = taskCallbackTerminalAttempts
	}
	callback := &model.TaskCallback{
		TaskID: task.TaskID, UserId: task.UserId, URL: target.URL, Format: target.Format,
		Status: status, Payload: string(payload), MaxAttempts: maxAttempts,
	}
	if err := model.CreateTaskCallback(callback); err != nil {
		logger.LogError(ctx, fmt.Sprintf("task %s callback: queue failed: %s", task.TaskID, err.Error()))
		return
	}
	wakeTaskCallbackWorker()
}

var (
	taskCallbackWake       = make(chan struct{}, 1)
	taskCallbackWorkerOnce sync.Once
	// taskCallbackClient builds the delivery client; tests replace it to
	// reach a local receiver, which the SSRF policy would refuse.
	taskCallbackClient = newTaskCallbackClient
)

func wakeTaskCallbackWorker() {
	select {
	case taskCallbackWake <- struct{}{}:
	default:
	}
}

// newTaskCallbackClient dials only SSRF-checked addresses, gives each
// attempt 5 seconds and does not follow redirects.
func newTaskCallbackClient() (*http.Client, error) {
	protection, err := taskCallbackProtection()
	if err != nil {
		return nil, err
	}
	client := assetURLClient(protection, &net.Dialer{Timeout: taskCallbackTimeout})
	client.Timeout = taskCallbackTimeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client, nil
}

// StartTaskCallbackWorker starts the delivery loop once per process. Every
// node may run it: notifications are claimed with a lease, so each is
// delivered by one node at a time.
func StartTaskCallbackWorker() {
	taskCallbackWorkerOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(taskCallbackIdleInterval)
			defer ticker.Stop()
			lastCleanup := time.Time{}
			for {
				select {
				case <-ticker.C:
				case <-taskCallbackWake:
				}
				RunTaskCallbackPass(context.Background())
				if time.Since(lastCleanup) >= taskCallbackCleanupEvery {
					lastCleanup = time.Now()
					cutoff := time.Now().Add(-taskCallbackRetention).Unix()
					if _, err := model.DeleteFinishedTaskCallbacksBefore(cutoff, 500); err != nil {
						common.SysError("task callback cleanup failed: " + err.Error())
					}
				}
			}
		}()
	})
}

// RunTaskCallbackPass claims the due notifications and delivers them
// concurrently, returning when every claimed one has been attempted.
func RunTaskCallbackPass(ctx context.Context) {
	now := time.Now()
	claimed, err := model.ClaimDueTaskCallbacks(now.Unix(), now.Add(taskCallbackLease).Unix(), taskCallbackBatchSize)
	if err != nil {
		common.SysError("task callback claim failed: " + err.Error())
	}
	if len(claimed) == 0 {
		return
	}
	client, err := taskCallbackClient()
	if err != nil {
		common.SysError("task callback client: " + err.Error())
		return
	}
	limit := make(chan struct{}, taskCallbackConcurrency)
	var wg sync.WaitGroup
	for _, callback := range claimed {
		wg.Add(1)
		limit <- struct{}{}
		go func(callback *model.TaskCallback) {
			defer wg.Done()
			defer func() { <-limit }()
			deliverTaskCallback(ctx, client, callback)
		}(callback)
	}
	wg.Wait()
}

// deliverTaskCallback makes one delivery attempt and records its outcome. A
// 2xx answer is delivered; anything else is retried while attempts remain.
func deliverTaskCallback(ctx context.Context, client *http.Client, callback *model.TaskCallback) {
	httpStatus, attemptErr := postTaskCallback(ctx, client, callback)
	delivered := attemptErr == nil && httpStatus >= 200 && httpStatus < 300
	message := ""
	if attemptErr != nil {
		message = attemptErr.Error()
	} else if !delivered {
		message = fmt.Sprintf("callback answered HTTP %d", httpStatus)
	}
	var nextAttemptAt int64
	attempt := callback.Attempts + 1
	if !delivered && attempt < callback.MaxAttempts {
		delay := taskCallbackRetryDelays[min(attempt-1, len(taskCallbackRetryDelays)-1)]
		nextAttemptAt = time.Now().Add(delay).Unix()
	}
	if err := model.FinishTaskCallbackAttempt(callback.ID, delivered, httpStatus, message, nextAttemptAt); err != nil {
		common.SysError(fmt.Sprintf("task %s callback: record attempt failed: %s", callback.TaskID, err.Error()))
	}
	if !delivered {
		logger.LogWarn(ctx, fmt.Sprintf("task %s callback (%s) attempt %d/%d failed: %s",
			callback.TaskID, callback.Status, attempt, callback.MaxAttempts, message))
	}
}

func postTaskCallback(ctx context.Context, client *http.Client, callback *model.TaskCallback) (int, error) {
	requestCtx, cancel := context.WithTimeout(ctx, taskCallbackTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, callback.URL, bytes.NewReader([]byte(callback.Payload)))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Juao-Task-Callback/1.0")
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, taskCallbackMaxBodyRead))
	return response.StatusCode, nil
}
