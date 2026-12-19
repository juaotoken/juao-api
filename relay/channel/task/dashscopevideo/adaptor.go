// Package dashscopevideo implements the Go-native TaskAdaptor for channel type
// 501 (DashScope Video). Clients call the Alibaba Cloud Bailian (DashScope)
// native video-synthesis API; the channel's Other field selects how the
// upstream is spoken to:
//
//   - "dashscope" (default): the same DashScope protocol, for Bailian itself
//     and gateways that mirror it (tokease.cn).
//   - "sls-v2": lm.sls.cn's unified /v2/video/generations protocol.
//   - "model-router": the Alibaba Model Router gateway, DashScope bodies on
//     /v1/videos/generations and /v1/tasks/{task_id}.
package dashscopevideo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

var (
	_ channel.TaskAdaptor                     = (*Adaptor)(nil)
	_ channel.TaskUsageFactsProvider          = (*Adaptor)(nil)
	_ channel.TaskValidatedUsageFactsProvider = (*Adaptor)(nil)
	_ service.TaskSettlementLogProvider       = (*Adaptor)(nil)
	_ service.TaskDataSanitizer               = (*Adaptor)(nil)
)

// maxSubmitResponseBytes bounds how much of the upstream submit response this
// adaptor buffers in memory.
const maxSubmitResponseBytes = 1 << 20 // 1 MiB

var errRequestNotValidated = errors.New("request has not been validated")

// pluginState is persisted on the task so polling uses the submit format even
// if the channel's setting changes later.
type pluginState struct {
	Format string `json:"format"`
}

// Adaptor is the Go-native task adaptor for DashScope Video.
type Adaptor struct {
	request *videoRequest
	format  string
}

func (a *Adaptor) Init(info *relaycommon.RelayInfo) {
	a.format = FormatDashScope
	if info != nil && info.ChannelMeta != nil {
		a.format = upstreamFormat(info.ApiVersion)
	}
}

// ValidateRequestAndSetAction validates the DashScope request body locally,
// so invalid requests never reach an upstream that would accept and fail them.
func (a *Adaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	raw, err := storage.Bytes()
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	var body map[string]any
	if err := common.Unmarshal(raw, &body); err != nil {
		return service.TaskErrorWrapperLocal(errors.New("request body must be a JSON object"), "InvalidParameter", http.StatusBadRequest)
	}
	request, err := parseVideoRequest(body)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "InvalidParameter", http.StatusBadRequest)
	}
	if info.ChannelMeta != nil {
		a.format = upstreamFormat(info.ApiVersion)
	}
	// SLS reports no input video duration, so reference-video tasks cannot be
	// settled against what the upstream bills.
	if a.format == FormatSLSV2 && request.countMedia("reference_video") > 0 {
		return service.TaskErrorWrapperLocal(errors.New("reference_video is not supported by this channel"), "InvalidParameter", http.StatusBadRequest)
	}
	a.request = request

	info.Action = constant.TaskActionTextToVideo
	if len(request.media) > 0 {
		info.Action = constant.TaskActionImageToVideo
	}
	if info.OriginModelName == "" {
		info.OriginModelName = request.model
	}
	return nil
}

// EstimateBilling serves models priced without a usage expression: the
// per-call price is multiplied by the reserved billable seconds. Usage
// expressions (the recommended setup) bypass this path.
func (a *Adaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	if a.request == nil {
		return nil
	}
	a.recordSubmitLogUsage(info)
	seconds := a.request.outputSecondsEstimate() + a.request.inputVideoSecondsEstimate()
	return map[string]float64{"seconds": float64(seconds)}
}

func (a *Adaptor) AdjustBillingOnSubmit(info *relaycommon.RelayInfo, taskData []byte) map[string]float64 {
	return nil
}

// AdjustBillingOnComplete keeps the reservation for models without a usage
// expression; expression-priced tasks settle on the measured usage facts.
func (a *Adaptor) AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int {
	return 0
}

func (a *Adaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.ChannelBaseUrl == "" {
		return "", errors.New("channel base url is empty")
	}
	base := strings.TrimSuffix(info.ChannelBaseUrl, "/")
	switch a.format {
	case FormatSLSV2:
		return base + "/v2/video/generations", nil
	case FormatModelRouter:
		return base + "/v1/videos/generations", nil
	}
	return base + SubmitPath, nil
}

func (a *Adaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)
	switch a.format {
	case FormatDashScope:
		req.Header.Set("X-DashScope-Async", "enable")
	case FormatModelRouter:
		req.Header.Set("X-MR-Async", "true")
	}
	return nil
}

func (a *Adaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	if a.request == nil {
		return nil, errRequestNotValidated
	}
	upstreamModel := info.UpstreamModelName
	if upstreamModel == "" {
		upstreamModel = info.OriginModelName
	}
	var body map[string]any
	if a.format == FormatSLSV2 {
		body = a.request.slsBody(upstreamModel)
	} else {
		body = a.request.dashScopeBody(upstreamModel)
	}
	data, err := common.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request body failed: %w", err)
	}
	return bytes.NewReader(data), nil
}

// DoRequest submits upstream and restates any upstream failure in Bailian's
// official error vocabulary (see officialErrorResponse).
func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	resp, err := channel.DoTaskApiRequest(a, c, info, requestBody)
	if err != nil {
		logRawUpstreamError(c, "request", 0, err.Error())
		return nil, errors.New(msgInternalError)
	}
	return officialErrorResponse(c, resp), nil
}

type dashScopeSubmitResponse struct {
	Output *struct {
		TaskID     string `json:"task_id"`
		TaskStatus string `json:"task_status"`
	} `json:"output"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type slsSubmitResponse struct {
	ID     string `json:"id"`
	TaskID string `json:"task_id"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ParseResponse extracts the upstream task ID and records the wire format for
// polling. The stored task data is reduced to a normalized PENDING snapshot.
func (a *Adaptor) ParseResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (*channel.TaskSubmitResponse, *dto.TaskError) {
	body, err := readLimited(resp.Body, maxSubmitResponseBytes)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "read_response_failed", http.StatusBadGateway)
	}
	taskID := ""
	if a.format == FormatSLSV2 {
		var parsed slsSubmitResponse
		if err := common.Unmarshal(body, &parsed); err != nil {
			return nil, service.TaskErrorWrapper(err, "invalid_response", http.StatusBadGateway)
		}
		taskID = parsed.TaskID
		if taskID == "" {
			taskID = parsed.ID
		}
	} else {
		var parsed dashScopeSubmitResponse
		if err := common.Unmarshal(body, &parsed); err != nil {
			return nil, service.TaskErrorWrapper(err, "invalid_response", http.StatusBadGateway)
		}
		if parsed.Output != nil {
			taskID = parsed.Output.TaskID
		}
		if taskID == "" && parsed.Code != "" {
			var ctx context.Context
			if c != nil {
				ctx = c
			}
			logRawUpstreamError(ctx, "submit", resp.StatusCode, string(body))
			official := newOfficialError(0, parsed.Code, parsed.Message)
			officialBody, _ := common.Marshal(map[string]string{"code": official.Code, "message": official.Message})
			return nil, service.TaskErrorWrapper(errors.New(string(officialBody)), official.Code, official.Status)
		}
	}
	if taskID == "" {
		return nil, service.TaskErrorWrapper(errors.New("upstream response missing task id"), "missing_task_id", http.StatusBadGateway)
	}
	state, err := common.Marshal(pluginState{Format: a.format})
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "invalid_response", http.StatusInternalServerError)
	}
	snapshot, err := common.Marshal(taskSnapshot{Format: a.format, TaskStatus: "PENDING"})
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "invalid_response", http.StatusInternalServerError)
	}
	return &channel.TaskSubmitResponse{UpstreamTaskID: taskID, TaskData: snapshot, PluginState: state}, nil
}

func (a *Adaptor) GetModelList() []string {
	return append([]string(nil), ModelList...)
}

func (a *Adaptor) GetChannelName() string {
	return ChannelTypeName
}

// taskFormat reads the wire format recorded at submit.
func taskFormat(task *model.Task) string {
	if task == nil || len(task.PrivateData.PluginState) == 0 {
		return FormatDashScope
	}
	var state pluginState
	if err := common.Unmarshal(task.PrivateData.PluginState, &state); err != nil {
		return FormatDashScope
	}
	return upstreamFormat(state.Format)
}

func (a *Adaptor) FetchTask(baseURL, key string, task *model.Task, proxy string) (*http.Response, error) {
	base := strings.TrimSuffix(baseURL, "/")
	upstreamID := url.PathEscape(task.GetUpstreamTaskID())
	fullURL := base + TaskPath + upstreamID
	switch taskFormat(task) {
	case FormatSLSV2:
		fullURL = base + "/v1/video/generations/" + upstreamID
	case FormatModelRouter:
		fullURL = base + "/v1/tasks/" + upstreamID
	}
	req, err := http.NewRequest(http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// ParseTaskResult maps either poll format to the host's TaskInfo.
func (a *Adaptor) ParseTaskResult(task *model.Task, resp *http.Response, body []byte) (*relaycommon.TaskInfo, error) {
	parsed, ok := parsePollBody(body)
	if !ok {
		return nil, errors.New("invalid poll response")
	}
	if parsed.pollError != "" {
		return nil, fmt.Errorf("upstream poll error: %s", parsed.pollError)
	}
	info := &relaycommon.TaskInfo{Progress: parsed.progress}
	switch parsed.status {
	case "PENDING":
		info.Status = string(model.TaskStatusQueued)
	case "RUNNING":
		info.Status = string(model.TaskStatusInProgress)
	case "SUCCEEDED":
		info.Status = string(model.TaskStatusSuccess)
		info.Progress = "100%"
		info.Url = parsed.snapshot.VideoURL
		info.UsageFacts = parsed.facts
	case "FAILED", "CANCELED":
		info.Status = string(model.TaskStatusFailure)
		info.Reason = failureReason(parsed.snapshot)
		if parsed.upstreamFailure != "" {
			stage := "task"
			if task != nil {
				stage += " " + task.GetUpstreamTaskID()
			}
			logRawUpstreamError(nil, stage, 0, parsed.upstreamFailure)
		}
	default:
		info.Status = string(model.TaskStatusUnknown)
		info.Reason = "unrecognized status: " + parsed.status
	}
	return info, nil
}

func failureReason(snapshot taskSnapshot) string {
	switch {
	case snapshot.Code != "" && snapshot.Message != "":
		return snapshot.Code + ": " + snapshot.Message
	case snapshot.Message != "":
		return snapshot.Message
	case snapshot.Code != "":
		return snapshot.Code
	case snapshot.TaskStatus == "CANCELED":
		return "task canceled"
	}
	return "task failed"
}

// SanitizeTaskData stores the normalized snapshot instead of the upstream
// body: resale gateways embed their own account and billing fields there.
func (a *Adaptor) SanitizeTaskData(body []byte) []byte {
	return a.SanitizeTaskDataForTask(nil, body)
}

// SanitizeTaskDataForTask is SanitizeTaskData with the task at hand, so the
// snapshot records the protocol the task was submitted with: Model Router
// answers in the DashScope body shape, which alone would read as dashscope.
func (a *Adaptor) SanitizeTaskDataForTask(task *model.Task, body []byte) []byte {
	parsed, ok := parsePollBody(body)
	if !ok || parsed.pollError != "" {
		return nil
	}
	if task != nil && parsed.snapshot.Format == FormatDashScope {
		parsed.snapshot.Format = taskFormat(task)
	}
	out, err := common.Marshal(parsed.snapshot)
	if err != nil {
		return nil
	}
	return out
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return data, nil
}
