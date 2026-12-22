package service

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
)

const (
	// logExportBatchSize rows per read, and logExportBatchDelayMs of sleep
	// between reads: ~10k rows/s of steady read pressure, deliberately far
	// below what the production log database serves at peak so an export
	// never competes with relay writes.
	logExportBatchSize    = 1000
	logExportBatchDelayMs = 100
	// logExportQueueLimit caps queued+running exports per user. Exports run
	// one at a time across the site (the system task runner holds a per-type
	// lease), so this is a queue-depth cap, not a parallel-worker cap.
	logExportQueueLimit      = 3
	logExportFileExpireDays  = 7
	logExportMaxDaysSpan     = 31
	logExportRecentDaysLimit = 90
	// logExportDownloadTTL bounds how long a presigned download link stays
	// valid. OSS validates the signature when the GET starts, not while bytes
	// stream, so a long download is not cut off mid-transfer; the TTL only
	// limits how late a link can be used or resumed.
	logExportDownloadTTL = 60 * time.Minute
	// logExportCleanupBatchSize caps how many expired files one cleanup pass
	// removes, so the hourly task stays short.
	logExportCleanupBatchSize = 200
)

var logExportCSVHeader = []string{
	"id", "created_at", "时间", "type", "类型", "username", "token_name",
	"model_name", "group", "amount_cny", "prompt_tokens", "completion_tokens",
	"cache_read_tokens", "cache_write_tokens", "use_time", "is_stream", "ip", "request_id", "upstream_request_id", "content", "user_agent",
}

type LogExportFilters struct {
	LogType           int    `json:"log_type"`
	StartTimestamp    int64  `json:"start_timestamp"`
	EndTimestamp      int64  `json:"end_timestamp"`
	ModelName         string `json:"model_name"`
	TokenName         string `json:"token_name"`
	Group             string `json:"group"`
	RequestID         string `json:"request_id"`
	UpstreamRequestID string `json:"upstream_request_id"`
	QuotaFilter       string `json:"quota_filter"`
	OutputFilter      string `json:"output_filter"`
	IP                string `json:"ip"`
	UserAgent         string `json:"user_agent"`
}

func (f LogExportFilters) searchFilter() model.LogSearchFilter {
	return model.LogSearchFilter{Quota: f.QuotaFilter, Output: f.OutputFilter, IP: f.IP, UserAgent: f.UserAgent}
}

// LogExportDownloadTTL is how long a presigned download link stays valid.
func LogExportDownloadTTL() time.Duration { return logExportDownloadTTL }

type logExportHandler struct{}

func (logExportHandler) Type() string { return "log_export" }

func (logExportHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	runLogExportTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(logExportHandler{})
	RegisterSystemTaskHandler(logExportCleanupHandler{})
}

type LogExportPayload struct {
	ExportTaskID string `json:"export_task_id"`
}

// ErrLogExportQueueFull is returned when the user already has the maximum
// number of queued or running exports.
var ErrLogExportQueueFull = fmt.Errorf("导出任务过多（最多 %d 个），请等待现有任务完成后再试", logExportQueueLimit)

// ValidateLogExportFilters enforces the retention and span limits the UI
// advertises: only the last 90 days exist unarchived, and no single export may
// span more than 31 days.
func ValidateLogExportFilters(filters LogExportFilters, now int64) error {
	if filters.StartTimestamp <= 0 {
		return errors.New("start_timestamp is required")
	}
	if filters.EndTimestamp <= 0 {
		return errors.New("end_timestamp is required")
	}
	if filters.EndTimestamp < filters.StartTimestamp {
		return errors.New("end_timestamp must be greater than or equal to start_timestamp")
	}
	if filters.EndTimestamp-filters.StartTimestamp > logExportMaxDaysSpan*86400 {
		return fmt.Errorf("导出时间跨度不能超过 %d 天", logExportMaxDaysSpan)
	}
	if filters.StartTimestamp < now-logExportRecentDaysLimit*86400 {
		return fmt.Errorf("仅支持导出近 %d 天内的数据", logExportRecentDaysLimit)
	}
	return nil
}

func CreateLogExportTask(userID int, filters LogExportFilters) (*model.ExportTask, error) {
	if err := ValidateLogExportFilters(filters, common.GetTimestamp()); err != nil {
		return nil, err
	}

	queued, err := model.CountRunningExportTasks(userID)
	if err != nil {
		return nil, err
	}
	if queued >= logExportQueueLimit {
		return nil, ErrLogExportQueueFull
	}

	filtersJSON, err := common.Marshal(filters)
	if err != nil {
		return nil, err
	}

	fileName := fmt.Sprintf("usage_logs_%d.csv.gz", time.Now().UnixMilli())
	exportTask, err := model.CreateExportTask(userID, model.ExportTaskTypeUsageLogs, string(filtersJSON), fileName)
	if err != nil {
		return nil, err
	}

	// One system task per export task. Using the bare type here would make
	// the active_key unique index allow only one export site-wide, leaving
	// every other user's request pending forever.
	activeKey := "log_export:" + exportTask.TaskID
	_, err = model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeLogExport, LogExportPayload{ExportTaskID: exportTask.TaskID}, nil, &activeKey)
	if err != nil {
		_ = model.FailExportTask(exportTask.TaskID, "failed to enqueue export task")
		return nil, err
	}
	notifySystemTaskRunner()

	return exportTask, nil
}

func runLogExportTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	var payload LogExportPayload
	if err := task.DecodePayload(&payload); err != nil {
		logger.LogError(ctx, fmt.Sprintf("log export decode payload failed: %v", err))
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
		return
	}

	exportTask, err := model.GetExportTaskByTaskID(payload.ExportTaskID)
	if err != nil {
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
		return
	}
	if exportTask == nil {
		logger.LogWarn(ctx, fmt.Sprintf("log export task not found: %s", payload.ExportTaskID))
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, "")
		return
	}

	if err := model.MarkExportTaskRunning(exportTask.TaskID); err != nil {
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
		return
	}

	var filters LogExportFilters
	if err := common.Unmarshal([]byte(exportTask.Filters), &filters); err != nil {
		_ = model.FailExportTask(exportTask.TaskID, "invalid filters")
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
		return
	}

	ossKey, fileSize, err := exportUserLogsCSV(ctx, exportTask.UserID, exportTask.FileName, filters, exportTask.TaskID)
	if err != nil {
		errMsg := err.Error()
		if len(errMsg) > 500 {
			errMsg = errMsg[:500]
		}
		_ = model.FailExportTask(exportTask.TaskID, errMsg)
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, errMsg)
		return
	}

	if err := model.FinishExportTask(exportTask.TaskID, ossKey, fileSize, logExportFileExpireDays); err != nil {
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
		return
	}

	_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, "")
	logger.LogInfo(ctx, fmt.Sprintf("log export completed: task=%s file=%s size=%d", exportTask.TaskID, exportTask.FileName, fileSize))
}

// exportUserLogsCSV writes the user's filtered logs to a gzip-compressed CSV
// and uploads it. Logs compress ~3.5x, so a ten-million-row export drops from
// roughly 2 GB to about 600 MB. The download URL is presigned per download
// instead of stored, so it cannot outlive its link.
func exportUserLogsCSV(ctx context.Context, userID int, fileName string, filters LogExportFilters, taskID string) (string, int64, error) {
	// Users only ever see each request's final result on the usage-logs page,
	// so exports hide retried failures the same way.
	hideRetriedErrors := true
	total, err := model.CountUserLogs(userID, filters.LogType, filters.StartTimestamp, filters.EndTimestamp,
		filters.ModelName, filters.TokenName, filters.Group, filters.RequestID, filters.UpstreamRequestID,
		filters.searchFilter(), hideRetriedErrors)
	if err != nil {
		return "", 0, fmt.Errorf("count logs failed: %w", err)
	}

	tempFile := filepath.Join(os.TempDir(), fmt.Sprintf("export_%s_%d.csv.gz", taskID, time.Now().UnixMilli()))
	file, err := os.Create(tempFile)
	if err != nil {
		return "", 0, fmt.Errorf("create export file failed: %w", err)
	}
	defer func() {
		_ = file.Close()
		_ = os.Remove(tempFile)
	}()

	// Spreadsheet apps open .csv.gz directly and the smaller payload also
	// shortens the download itself on slow client links.
	gzipWriter, err := gzip.NewWriterLevel(file, gzip.BestSpeed)
	if err != nil {
		return "", 0, fmt.Errorf("init gzip writer failed: %w", err)
	}
	gzipWriter.Name = strings.TrimSuffix(fileName, ".gz")

	fetch := func(cursor model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error) {
		return model.GetUserLogsPage(userID, filters.LogType, filters.StartTimestamp, filters.EndTimestamp,
			filters.ModelName, filters.TokenName, filters.Group, filters.RequestID, filters.UpstreamRequestID,
			filters.searchFilter(), hideRetriedErrors, cursor, logExportBatchSize)
	}
	// Progress covers reading rows (0-90) and compressing/uploading (90-95);
	// the last 5 is the upload.
	if _, err := writeLogsCSV(ctx, total, fetch, gzipWriter, func(progress int) {
		_ = model.UpdateExportTaskProgress(taskID, progress)
	}); err != nil {
		return "", 0, err
	}
	if err := gzipWriter.Close(); err != nil {
		return "", 0, fmt.Errorf("finish gzip stream failed: %w", err)
	}
	_ = model.UpdateExportTaskProgress(taskID, 95)

	if err := file.Close(); err != nil {
		return "", 0, fmt.Errorf("close export file failed: %w", err)
	}
	storage := GetAssetStorage()
	if storage == nil {
		return "", 0, ErrAssetStorageDisabled
	}

	info, err := os.Stat(tempFile)
	if err != nil {
		return "", 0, err
	}
	ossKey := fmt.Sprintf("exports/%d/%s", userID, fileName)
	if err := putFileToStorage(ctx, storage, tempFile, ossKey); err != nil {
		return "", 0, fmt.Errorf("upload to OSS failed: %w", err)
	}
	return ossKey, info.Size(), nil
}

// writeLogsCSV streams every page of logs into w as CSV with a UTF-8 BOM so
// Excel opens the Chinese headers correctly. Rows are written batch by batch,
// so memory stays flat regardless of how many rows a user has; progress maps
// rows written onto 0-90, leaving the last 10 for upload.
func writeLogsCSV(ctx context.Context, total int64, fetch func(cursor model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error), w io.Writer, onProgress func(int)) (int64, error) {
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return 0, err
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(logExportCSVHeader); err != nil {
		return 0, err
	}

	var written int64
	var cursor model.LogExportCursor
	lastProgress := -1
	for {
		if err := ctx.Err(); err != nil {
			return written, fmt.Errorf("export cancelled: %w", err)
		}
		logs, next, err := fetch(cursor)
		if err != nil {
			return written, err
		}
		if len(logs) == 0 {
			break
		}
		for _, log := range logs {
			if err := writer.Write(logExportRow(log)); err != nil {
				return written, err
			}
		}
		cursor = next
		written += int64(len(logs))

		progress := 90
		if total > 0 {
			progress = int(written * 90 / total)
			if progress > 90 {
				progress = 90
			}
		}
		// 每批都写一次进度会让大导出产生上万次 UPDATE；进度是整数百分比，
		// 只在变化时写。
		if onProgress != nil && progress != lastProgress {
			lastProgress = progress
			onProgress(progress)
		}

		if len(logs) < logExportBatchSize {
			break
		}
		// Rate limit: let the log database breathe between page reads.
		time.Sleep(logExportBatchDelayMs * time.Millisecond)
	}
	writer.Flush()
	return written, writer.Error()
}

func logExportRow(log *model.Log) []string {
	cacheRead, cacheWrite := model.LogCacheTokens(log.Other)
	return []string{
		strconv.Itoa(log.Id),
		strconv.FormatInt(log.CreatedAt, 10),
		time.Unix(log.CreatedAt, 0).Format("2006-01-02 15:04:05"),
		strconv.Itoa(log.Type),
		LogTypeLabel(log.Type),
		log.Username,
		log.TokenName,
		log.ModelName,
		log.Group,
		strconv.FormatFloat(float64(log.Quota)/common.QuotaPerUnit, 'f', 4, 64),
		strconv.Itoa(log.PromptTokens),
		strconv.Itoa(log.CompletionTokens),
		strconv.FormatInt(cacheRead, 10),
		strconv.FormatInt(cacheWrite, 10),
		strconv.Itoa(log.UseTime),
		strconv.FormatBool(log.IsStream),
		log.Ip,
		log.RequestId,
		log.UpstreamRequestId,
		log.Content,
		model.LogUserAgent(log.Other),
	}
}

// LogTypeLabel is the Chinese name of a log type shown to users.
func LogTypeLabel(t int) string {
	switch t {
	case model.LogTypeTopup:
		return "充值"
	case model.LogTypeConsume:
		return "消费"
	case model.LogTypeManage:
		return "管理"
	case model.LogTypeSystem:
		return "系统"
	case model.LogTypeError:
		return "错误"
	case model.LogTypeRefund:
		return "退款"
	case model.LogTypeLogin:
		return "登录"
	default:
		return "未知"
	}
}

func putFileToStorage(ctx context.Context, storage AssetStorage, localPath, key string) error {
	file, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	return storage.Put(ctx, key, file, info.Size(), "application/gzip")
}

// logExportCleanupHandler expires finished exports past their retention and
// removes their objects, so the download center never shows a "completed" row
// whose file is already gone.
type logExportCleanupHandler struct{}

func (logExportCleanupHandler) Type() string { return model.SystemTaskTypeLogExportCleanup }

func (logExportCleanupHandler) Enabled() bool { return true }

func (logExportCleanupHandler) Interval() time.Duration { return time.Hour }

func (logExportCleanupHandler) NewPayload() any { return nil }

func (logExportCleanupHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	expired, err := model.MarkExpiredExportTasks()
	if err != nil {
		_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
		return
	}

	storage := GetAssetStorage()
	cleaned := 0
	if storage != nil {
		tasks, err := model.FindExpiredExportTasksForCleanup(logExportCleanupBatchSize)
		if err != nil {
			_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusFailed, nil, err.Error())
			return
		}
		for _, exportTask := range tasks {
			if err := storage.DeletePrefix(ctx, exportTask.OssKey); err != nil {
				logger.LogWarn(ctx, fmt.Sprintf("log export cleanup delete failed: task=%s err=%v", exportTask.TaskID, err))
				continue
			}
			if err := model.ClearExportTaskOss(exportTask.ID); err != nil {
				logger.LogWarn(ctx, fmt.Sprintf("log export cleanup clear failed: task=%s err=%v", exportTask.TaskID, err))
				continue
			}
			cleaned++
		}
	}

	result := map[string]any{"expired": expired, "files_deleted": cleaned}
	_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, "")
}
