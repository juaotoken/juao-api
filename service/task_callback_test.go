package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testCallbackFormat = "test"

// The test renderer reports the status and the charge the task carries when
// it is rendered, so tests can tell whether rendering happened after
// settlement.
func init() {
	RegisterTaskCallbackRenderer(testCallbackFormat, func(task *model.Task) any {
		return map[string]any{"task_id": task.TaskID, "status": string(task.Status), "quota": task.Quota}
	})
}

func callbackTask(status model.TaskStatus) *model.Task {
	task := &model.Task{TaskID: "task_cb", UserId: 7, Status: status}
	task.PrivateData.Callback = &model.TaskCallbackTarget{URL: "https://hooks.example.com/x", Format: testCallbackFormat}
	return task
}

func queuedCallbacks(t *testing.T) []*model.TaskCallback {
	t.Helper()
	var callbacks []*model.TaskCallback
	require.NoError(t, model.DB.Order("id asc").Find(&callbacks).Error)
	return callbacks
}

func TestEnqueueTaskCallbackOnlyWhenTheNotifiedStateChanges(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	EnqueueTaskCallback(ctx, callbackTask(model.TaskStatusQueued), model.TaskStatusNotStart)
	assert.Empty(t, queuedCallbacks(t), "NOT_START -> QUEUED is still queued")

	EnqueueTaskCallback(ctx, callbackTask(model.TaskStatusInProgress), model.TaskStatusQueued)
	EnqueueTaskCallback(ctx, callbackTask(model.TaskStatusSuccess), model.TaskStatusInProgress)
	plain := callbackTask(model.TaskStatusFailure)
	plain.PrivateData.Callback = nil
	EnqueueTaskCallback(ctx, plain, model.TaskStatusInProgress)

	callbacks := queuedCallbacks(t)
	require.Len(t, callbacks, 2)
	assert.Equal(t, "running", callbacks[0].Status)
	assert.Equal(t, 1, callbacks[0].MaxAttempts, "an intermediate state is delivered once")
	assert.Equal(t, "succeeded", callbacks[1].Status)
	assert.Equal(t, 3, callbacks[1].MaxAttempts, "a terminal state is retried")
	assert.Equal(t, "https://hooks.example.com/x", callbacks[1].URL)
	assert.Equal(t, 7, callbacks[1].UserId)
	assert.JSONEq(t, `{"task_id":"task_cb","status":"SUCCESS","quota":0}`, callbacks[1].Payload)
}

func TestEnqueueTaskCallbackWithAnUnknownFormatQueuesNothing(t *testing.T) {
	truncate(t)
	task := callbackTask(model.TaskStatusSuccess)
	task.PrivateData.Callback.Format = "nope"

	EnqueueTaskCallback(context.Background(), task, model.TaskStatusInProgress)

	assert.Empty(t, queuedCallbacks(t))
}

func TestPollingFailureNotifiesAfterTheRefund(t *testing.T) {
	truncate(t)
	const userID, tokenID, channelID = 520, 520, 520
	seedUser(t, userID, 10_000)
	seedToken(t, tokenID, userID, "sk-callback", 7_000)
	ch := &model.Channel{Id: channelID, Type: constant.ChannelTypeKling, Name: "cb", Key: "sk-test", Status: common.ChannelStatusEnabled}
	task := makeTask(userID, channelID, 4_000, tokenID, BillingSourceWallet, 0)
	task.TaskID = "task_cb_poll"
	task.PrivateData.UpstreamTaskID = "upstream_cb_poll"
	task.PrivateData.Callback = &model.TaskCallbackTarget{URL: "https://hooks.example.com/x", Format: testCallbackFormat}
	require.NoError(t, model.DB.Create(task).Error)

	adaptor := &scriptedPollingAdaptor{statusCode: http.StatusNotFound}
	require.NoError(t, updateVideoSingleTask(context.Background(), adaptor, ch, task.GetUpstreamTaskID(), map[string]*model.Task{task.GetUpstreamTaskID(): task}))

	callbacks := queuedCallbacks(t)
	require.Len(t, callbacks, 1)
	assert.Equal(t, "failed", callbacks[0].Status)
	assert.JSONEq(t, `{"task_id":"task_cb_poll","status":"FAILURE","quota":0}`, callbacks[0].Payload, "rendered after the refund cleared the charge")
}

// callbackReceiver records the requests it gets and answers with the scripted
// statuses in turn (the last one repeats).
type callbackReceiver struct {
	mu       sync.Mutex
	statuses []int
	bodies   []string
	headers  []http.Header
}

func (r *callbackReceiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	body, _ := io.ReadAll(req.Body)
	r.bodies = append(r.bodies, string(body))
	r.headers = append(r.headers, req.Header.Clone())
	status := r.statuses[min(len(r.bodies)-1, len(r.statuses)-1)]
	if status == http.StatusFound {
		w.Header().Set("Location", "http://169.254.169.254/latest/meta-data")
	}
	w.WriteHeader(status)
}

func (r *callbackReceiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.bodies)
}

// useLocalCallbackClient lets delivery reach a loopback test server, which the
// production SSRF policy refuses.
func useLocalCallbackClient(t *testing.T) {
	t.Helper()
	previous := taskCallbackClient
	taskCallbackClient = func() (*http.Client, error) {
		return &http.Client{
			Timeout:       taskCallbackTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}, nil
	}
	t.Cleanup(func() { taskCallbackClient = previous })
}

func queueTestCallback(t *testing.T, url, status string, maxAttempts int) *model.TaskCallback {
	t.Helper()
	callback := &model.TaskCallback{TaskID: "task_cb", UserId: 7, URL: url, Format: testCallbackFormat, Status: status, Payload: `{"status":"` + status + `"}`, MaxAttempts: maxAttempts}
	require.NoError(t, model.CreateTaskCallback(callback))
	return callback
}

func reloadTaskCallback(t *testing.T, id int64) model.TaskCallback {
	t.Helper()
	var callback model.TaskCallback
	require.NoError(t, model.DB.First(&callback, id).Error)
	return callback
}

// makeDue brings a scheduled retry forward to now.
func makeDue(t *testing.T, id int64) {
	t.Helper()
	require.NoError(t, model.DB.Model(&model.TaskCallback{}).Where("id = ?", id).Update("next_attempt_at", time.Now().Unix()).Error)
}

func TestTaskCallbackDeliveredOnA2xxAnswer(t *testing.T) {
	truncate(t)
	useLocalCallbackClient(t)
	receiver := &callbackReceiver{statuses: []int{http.StatusNoContent}}
	server := httptest.NewServer(receiver)
	defer server.Close()
	callback := queueTestCallback(t, server.URL+"/hook", "succeeded", 3)

	RunTaskCallbackPass(context.Background())

	got := reloadTaskCallback(t, callback.ID)
	assert.Equal(t, model.TaskCallbackDelivered, got.State)
	assert.Equal(t, 1, got.Attempts)
	assert.Equal(t, http.StatusNoContent, got.LastHTTPStatus)
	require.Equal(t, 1, receiver.count())
	assert.JSONEq(t, `{"status":"succeeded"}`, receiver.bodies[0])
	assert.Equal(t, "application/json", receiver.headers[0].Get("Content-Type"))
	assert.Equal(t, "Juao-Task-Callback/1.0", receiver.headers[0].Get("User-Agent"))

	RunTaskCallbackPass(context.Background())
	assert.Equal(t, 1, receiver.count(), "a delivered notification is not sent again")
}

func TestTerminalTaskCallbackRetriesThenFails(t *testing.T) {
	truncate(t)
	useLocalCallbackClient(t)
	receiver := &callbackReceiver{statuses: []int{http.StatusInternalServerError}}
	server := httptest.NewServer(receiver)
	defer server.Close()
	callback := queueTestCallback(t, server.URL, "failed", 3)

	before := time.Now().Unix()
	RunTaskCallbackPass(context.Background())
	got := reloadTaskCallback(t, callback.ID)
	assert.Equal(t, model.TaskCallbackPending, got.State)
	assert.Equal(t, 1, got.Attempts)
	assert.Equal(t, http.StatusInternalServerError, got.LastHTTPStatus)
	assert.GreaterOrEqual(t, got.NextAttemptAt, before+10, "second attempt waits 10 seconds")

	RunTaskCallbackPass(context.Background())
	assert.Equal(t, 1, receiver.count(), "not retried before it is due")

	makeDue(t, callback.ID)
	RunTaskCallbackPass(context.Background())
	got = reloadTaskCallback(t, callback.ID)
	assert.Equal(t, 2, got.Attempts)
	assert.GreaterOrEqual(t, got.NextAttemptAt, time.Now().Unix()+59, "third attempt waits 60 seconds")

	makeDue(t, callback.ID)
	RunTaskCallbackPass(context.Background())
	got = reloadTaskCallback(t, callback.ID)
	assert.Equal(t, model.TaskCallbackFailed, got.State)
	assert.Equal(t, 3, got.Attempts)
	assert.Equal(t, 3, receiver.count())
}

func TestIntermediateTaskCallbackIsTriedOnce(t *testing.T) {
	truncate(t)
	useLocalCallbackClient(t)
	receiver := &callbackReceiver{statuses: []int{http.StatusBadGateway}}
	server := httptest.NewServer(receiver)
	defer server.Close()
	callback := queueTestCallback(t, server.URL, "running", 1)

	RunTaskCallbackPass(context.Background())

	got := reloadTaskCallback(t, callback.ID)
	assert.Equal(t, model.TaskCallbackFailed, got.State)
	assert.Equal(t, "callback answered HTTP 502", got.LastError)
}

func TestTaskCallbackDoesNotFollowRedirects(t *testing.T) {
	truncate(t)
	useLocalCallbackClient(t)
	receiver := &callbackReceiver{statuses: []int{http.StatusFound}}
	server := httptest.NewServer(receiver)
	defer server.Close()
	callback := queueTestCallback(t, server.URL, "running", 1)

	RunTaskCallbackPass(context.Background())

	got := reloadTaskCallback(t, callback.ID)
	assert.Equal(t, model.TaskCallbackFailed, got.State)
	assert.Equal(t, http.StatusFound, got.LastHTTPStatus)
}

func TestProductionTaskCallbackClientRefusesLoopbackTargets(t *testing.T) {
	truncate(t)
	receiver := &callbackReceiver{statuses: []int{http.StatusOK}}
	server := httptest.NewServer(receiver)
	defer server.Close()
	callback := queueTestCallback(t, server.URL, "running", 1)

	RunTaskCallbackPass(context.Background())

	got := reloadTaskCallback(t, callback.ID)
	assert.Equal(t, model.TaskCallbackFailed, got.State)
	assert.Zero(t, receiver.count(), "the SSRF policy never connects to a loopback address")
	assert.NotEmpty(t, got.LastError)
}

func TestValidateTaskCallbackURL(t *testing.T) {
	for _, valid := range []string{"https://hooks.example.com/x", "http://hooks.example.com:8080/x?a=1", "https://8.8.8.8/hook"} {
		assert.NoError(t, ValidateTaskCallbackURL(valid), valid)
	}
	for _, invalid := range []string{"", "/relative", "ftp://hooks.example.com/x", "http://localhost.invalid:22/x", "http://192.168.1.10/x", "https://u:p@hooks.example.com/x"} {
		assert.Error(t, ValidateTaskCallbackURL(invalid), invalid)
	}
}
