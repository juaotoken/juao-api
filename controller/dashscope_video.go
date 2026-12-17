package controller

import (
	"bytes"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/dashscopevideo"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

var dashScopeVideoPlatform = constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeDashScopeVideo))

// isDashScopeVideoRequest reports whether the request arrived on the
// DashScope-compatible submit path, whose clients expect DashScope bodies.
func isDashScopeVideoRequest(c *gin.Context) bool {
	return c.Request != nil && c.Request.URL.Path == dashscopevideo.SubmitPath
}

// RelayDashScopeVideoSubmit serves POST
// /api/v1/services/aigc/video-generation/video-synthesis. Only DashScope Video
// channels (501) speak this protocol.
func RelayDashScopeVideoSubmit(c *gin.Context) {
	if c.GetInt("channel_type") != constant.ChannelTypeDashScopeVideo {
		respondTaskSubmissionError(c, service.TaskErrorWrapperLocal(errors.New("model is not available on the DashScope video endpoint"), "ModelNotFound", http.StatusNotFound))
		return
	}
	RelayTask(c)
}

// RelayDashScopeVideoTask serves GET /api/v1/tasks/:task_id from the stored
// task, in DashScope format. Unknown IDs answer task_status UNKNOWN, as
// DashScope does.
func RelayDashScopeVideoTask(c *gin.Context) {
	requestID := c.GetString(common.RequestIdKey)
	taskID := strings.TrimSpace(c.Param("task_id"))
	task, exists, err := model.GetByTaskId(c.GetInt("id"), taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dashscopevideo.ErrorResponse(http.StatusInternalServerError, "InternalError", "query task failed", requestID))
		return
	}
	if !exists || task == nil || task.Platform != dashScopeVideoPlatform {
		c.JSON(http.StatusOK, dashscopevideo.UnknownTaskResponse(taskID, requestID))
		return
	}
	c.JSON(http.StatusOK, dashscopevideo.TaskResponse(task, requestID))
}

func respondDashScopeVideoError(c *gin.Context, taskErr *taskdto.TaskError) {
	body := dashscopevideo.ErrorResponse(taskErr.StatusCode, taskErr.Code, taskErr.Message, c.GetString(common.RequestIdKey))
	status := taskErr.StatusCode
	if !taskErr.LocalError {
		// Upstream failures keep their upstream status internally for retry
		// and auto-ban; callers get the status Bailian uses for the code.
		code, _ := body["code"].(string)
		status = dashscopevideo.PublicStatus(code, status)
	}
	c.JSON(status, body)
}

// dashScopeErrorWriter holds back error responses so DashScopeErrorFormat can
// rewrite them; successful responses stream through unchanged.
type dashScopeErrorWriter struct {
	gin.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *dashScopeErrorWriter) WriteHeader(code int) {
	if code >= http.StatusBadRequest {
		w.status = code
		return
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *dashScopeErrorWriter) WriteHeaderNow() {
	if w.status == 0 {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *dashScopeErrorWriter) Status() int {
	if w.status != 0 {
		return w.status
	}
	return w.ResponseWriter.Status()
}

func (w *dashScopeErrorWriter) Written() bool {
	return w.status != 0 || w.ResponseWriter.Written()
}

func (w *dashScopeErrorWriter) Write(data []byte) (int, error) {
	if w.status != 0 {
		return w.body.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *dashScopeErrorWriter) WriteString(data string) (int, error) {
	if w.status != 0 {
		return w.body.WriteString(data)
	}
	return w.ResponseWriter.WriteString(data)
}

// DashScopeErrorFormat rewrites the host's OpenAI-style error bodies
// ({"error":{...}}), produced by authentication, rate limiting and channel
// selection on the DashScope video routes, into DashScope's
// {"request_id","code","message"} shape so DashScope SDKs can read them.
func DashScopeErrorFormat() gin.HandlerFunc {
	return func(c *gin.Context) {
		original := c.Writer
		writer := &dashScopeErrorWriter{ResponseWriter: original}
		c.Writer = writer
		c.Next()
		c.Writer = original
		if writer.status == 0 {
			return
		}
		body := writer.body.Bytes()
		var hostError struct {
			Error *struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if common.Unmarshal(body, &hostError) == nil && hostError.Error != nil {
			code, _ := hostError.Error.Code.(string)
			if converted, err := common.Marshal(dashscopevideo.ErrorResponse(writer.status, code, hostError.Error.Message, c.GetString(common.RequestIdKey))); err == nil {
				body = converted
			}
		}
		original.Header().Del("Content-Length")
		original.WriteHeader(writer.status)
		_, _ = original.Write(body)
	}
}
