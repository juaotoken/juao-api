package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/volcvideo"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// The Volcengine Ark video task API (/api/v3/contents/generations/tasks),
// served for Volcengine Video channels (500) with Ark's own request, response
// and error shapes, so a client written for Ark only changes its base URL and
// key. /v1/video/generations keeps the gateway's own shapes.

var volcVideoPlatform = constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeVolcVideo))

// Ark's list paging bounds.
const (
	arkListMaxPageNum   = 500
	arkListMaxPageSize  = 500
	arkListDefaultPage  = 1
	arkListDefaultLimit = 20
)

// isArkVideoRequest reports whether the request arrived on the Ark submit
// path, whose clients expect Ark bodies.
func isArkVideoRequest(c *gin.Context) bool {
	return c.Request != nil && c.Request.URL.Path == volcvideo.ArkTasksPath
}

func respondArk(c *gin.Context, status int, body map[string]any) {
	c.JSON(status, body)
}

func respondArkError(c *gin.Context, status int, code, message string) {
	status, body := volcvideo.ArkError(status, code, message, c.GetString(common.RequestIdKey))
	respondArk(c, status, body)
}

// respondArkInvalidParameter answers Ark's 400 InvalidParameter for param.
func respondArkInvalidParameter(c *gin.Context, param, message string) {
	status, body := volcvideo.ArkError(http.StatusBadRequest, "", message, c.GetString(common.RequestIdKey))
	errorObject := body["error"].(map[string]any)
	errorObject["code"], errorObject["param"] = "InvalidParameter", param
	respondArk(c, status, body)
}

// respondArkVideoError renders a task submission error in Ark's shape.
func respondArkVideoError(c *gin.Context, taskErr *taskdto.TaskError) {
	respondArkError(c, taskErr.StatusCode, taskErr.Code, taskErr.Message)
}

// RelayArkVideoSubmit serves POST /api/v3/contents/generations/tasks. Only
// Volcengine Video channels (500) speak this protocol.
func RelayArkVideoSubmit(c *gin.Context) {
	if c.GetInt("channel_type") != constant.ChannelTypeVolcVideo {
		modelName := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)
		respondTaskSubmissionError(c, service.TaskErrorWrapperLocal(
			fmt.Errorf("The model or endpoint %s does not exist or you do not have access to it.", modelName),
			"ModelNotFound", http.StatusNotFound))
		return
	}
	RelayTask(c)
}

// arkVideoTask loads the caller's Volcengine Video task, answering Ark's 404
// for an unknown id, another user's task or another platform's task.
func arkVideoTask(c *gin.Context) (*model.Task, bool) {
	taskID := strings.TrimSpace(c.Param("task_id"))
	task, exists, err := model.GetByTaskId(c.GetInt("id"), taskID)
	if err != nil {
		logger.LogError(c, "ark video task lookup failed: "+err.Error())
		respondArkError(c, http.StatusInternalServerError, "", "query task failed")
		return nil, false
	}
	if !exists || task == nil || task.Platform != volcVideoPlatform || !task.ResultRetrievable() {
		status, body := volcvideo.ArkNotFound(taskID, c.GetString(common.RequestIdKey))
		respondArk(c, status, body)
		return nil, false
	}
	return task, true
}

// RelayArkVideoTask serves GET /api/v3/contents/generations/tasks/:task_id.
func RelayArkVideoTask(c *gin.Context) {
	task, ok := arkVideoTask(c)
	if !ok {
		return
	}
	respondArk(c, http.StatusOK, volcvideo.ArkTaskObject(task))
}

// RelayArkVideoDelete serves DELETE /api/v3/contents/generations/tasks/:task_id.
// Cancelling and deleting are not supported yet; an unknown task is reported
// as not found first, as Ark does.
func RelayArkVideoDelete(c *gin.Context) {
	if _, ok := arkVideoTask(c); !ok {
		return
	}
	status, body := volcvideo.ArkDeleteNotSupported(c.GetString(common.RequestIdKey))
	respondArk(c, status, body)
}

// arkListBound parses an optional integer query parameter within [1, max].
func arkListBound(c *gin.Context, name string, fallback, upper int) (int, bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > upper {
		respondArkInvalidParameter(c, name, fmt.Sprintf("The parameter `%s` specified in the request is not valid: expected an integer in [1, %d].", name, upper))
		return 0, false
	}
	return value, true
}

// RelayArkVideoList serves GET /api/v3/contents/generations/tasks: the
// caller's Volcengine Video tasks, newest first, as {"items","total"}.
func RelayArkVideoList(c *gin.Context) {
	pageNum, ok := arkListBound(c, "page_num", arkListDefaultPage, arkListMaxPageNum)
	if !ok {
		return
	}
	pageSize, ok := arkListBound(c, "page_size", arkListDefaultLimit, arkListMaxPageSize)
	if !ok {
		return
	}
	var filter model.ArkTaskFilter
	if raw := strings.TrimSpace(c.Query("filter.status")); raw != "" {
		statuses, known := volcvideo.ArkStatusFilter(raw)
		if !known {
			respondArkInvalidParameter(c, "filter.status", fmt.Sprintf("The parameter `filter.status` specified in the request is not valid: %q.", raw))
			return
		}
		filter.Statuses = statuses
	}
	for _, id := range c.QueryArray("filter.task_ids") {
		if id = strings.TrimSpace(id); id != "" {
			filter.TaskIDs = append(filter.TaskIDs, id)
		}
	}
	filter.Model = strings.TrimSpace(c.Query("filter.model"))

	tasks, total, err := model.ListUserArkTasks(c.GetInt("id"), volcVideoPlatform, filter, (pageNum-1)*pageSize, pageSize)
	if err != nil {
		logger.LogError(c, "ark video task list failed: "+err.Error())
		respondArkError(c, http.StatusInternalServerError, "", "list tasks failed")
		return
	}
	items := make([]map[string]any, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, volcvideo.ArkTaskObject(task))
	}
	respondArk(c, http.StatusOK, map[string]any{"items": items, "total": total})
}

// ArkErrorFormat rewrites the host's OpenAI-style error bodies
// ({"error":{...}}), produced by authentication, rate limiting and channel
// selection on the Ark routes, into Ark's error shape. It shares the held-back
// writer of DashScopeErrorFormat; successful responses stream through.
func ArkErrorFormat() gin.HandlerFunc {
	return func(c *gin.Context) {
		original := c.Writer
		writer := &dashScopeErrorWriter{ResponseWriter: original}
		c.Writer = writer
		c.Next()
		c.Writer = original
		if writer.status == 0 {
			return
		}
		status, body := writer.status, writer.body.Bytes()
		var hostError struct {
			Error *struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
				Param   string `json:"param"`
				Type    string `json:"type"`
			} `json:"error"`
		}
		if common.Unmarshal(body, &hostError) == nil && hostError.Error != nil && !isArkErrorType(hostError.Error.Type) {
			code, _ := hostError.Error.Code.(string)
			arkStatus, payload := volcvideo.ArkError(status, code, hostError.Error.Message, c.GetString(common.RequestIdKey))
			if converted, err := common.Marshal(payload); err == nil {
				status, body = arkStatus, converted
			}
		}
		original.Header().Del("Content-Length")
		original.WriteHeader(status)
		_, _ = original.Write(body)
	}
}

// isArkErrorType reports a body already rendered in Ark's shape by a handler,
// which ArkErrorFormat must not rewrite again.
func isArkErrorType(errorType string) bool {
	switch errorType {
	case "BadRequest", "Unauthorized", "Forbidden", "NotFound", "Conflict", "TooManyRequests", "InternalServerError":
		return true
	}
	return false
}
