package relay

import (
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/volcvideo"
	"github.com/QuantumNous/new-api/service"
)

// Callback bodies match what the client reads when it queries the task on the
// API it submitted through: the Ark task object for
// /api/v3/contents/generations/tasks, the gateway task response of
// GET /v1/video/generations/{id} for /v1/video/generations.
func init() {
	service.RegisterTaskCallbackRenderer(model.TaskCallbackFormatArk, func(task *model.Task) any {
		return volcvideo.ArkTaskObject(task)
	})
	service.RegisterTaskCallbackRenderer(model.TaskCallbackFormatTask, func(task *model.Task) any {
		return dto.TaskResponse[any]{Code: "success", Data: TaskModel2APIDto(task)}
	})
}
