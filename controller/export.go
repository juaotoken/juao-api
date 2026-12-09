package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CreateLogExportTask queues a background export of the caller's own logs.
func CreateLogExportTask(c *gin.Context) {
	userID := c.GetInt("id")

	var filters service.LogExportFilters
	if err := c.ShouldBindJSON(&filters); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid request: " + err.Error()})
		return
	}

	exportTask, err := service.CreateLogExportTask(userID, filters)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": exportTask})
}

// ListExportTasks lists the caller's export tasks, newest first. Filters:
// status (pending/running/success/failed/expired) and start_time/end_time
// (unix seconds, inclusive) on task creation time.
func ListExportTasks(c *gin.Context) {
	userID := c.GetInt("id")

	page, _ := strconv.Atoi(c.Query("page"))
	pageSize, _ := strconv.Atoi(c.Query("page_size"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	startTime, _ := strconv.ParseInt(c.Query("start_time"), 10, 64)
	endTime, _ := strconv.ParseInt(c.Query("end_time"), 10, 64)
	filter := model.ExportTaskFilter{
		Status:    c.Query("status"),
		StartTime: startTime,
		EndTime:   endTime,
	}

	tasks, total, err := model.ListExportTasks(userID, filter, (page-1)*pageSize, pageSize)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"items": tasks,
			"total": total,
			"page":  page,
			"size":  pageSize,
		},
	})
}

// GetExportTask returns a single task owned by the caller.
func GetExportTask(c *gin.Context) {
	userID := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid id"})
		return
	}

	task, err := model.GetExportTaskByID(id, userID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if task == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "task not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task})
}

// DownloadExportTask returns a short-lived presigned URL for a finished
// export. Export files contain log details, so they are never served from a
// permanent public link; the link is minted per download and expires.
func DownloadExportTask(c *gin.Context) {
	userID := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid id"})
		return
	}

	task, err := model.GetExportTaskByID(id, userID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if task == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "task not found"})
		return
	}
	if task.Status != model.ExportTaskStatusSuccess || task.OssKey == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "导出文件不可下载"})
		return
	}
	if task.ExpireAt > 0 && task.ExpireAt < common.GetTimestamp() {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "导出文件已过期"})
		return
	}

	storage := service.GetAssetStorage()
	if storage == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": service.ErrAssetStorageDisabled.Error()})
		return
	}

	url, err := storage.PresignGet(c.Request.Context(), task.OssKey, service.LogExportDownloadTTL())
	if err != nil {
		common.ApiError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"url": url, "file_name": task.FileName},
	})
}

// DeleteExportTask soft deletes a task and removes its stored file.
func DeleteExportTask(c *gin.Context) {
	userID := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid id"})
		return
	}

	task, err := model.GetExportTaskByID(id, userID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if task == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "task not found"})
		return
	}

	if task.OssKey != "" {
		if storage := service.GetAssetStorage(); storage != nil {
			if err := storage.DeletePrefix(c.Request.Context(), task.OssKey); err != nil {
				common.SysError("failed to delete export file from OSS: " + err.Error())
			}
		}
	}

	if err := model.DeleteExportTask(id, userID); err != nil {
		common.ApiError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}
