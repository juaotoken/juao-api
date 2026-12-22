package controller

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// Customer usage API (/v1/usage/*): sk- token access to the caller's own
// account usage. Limits follow the published API document.
const (
	usageAPIRecentDays    = 90
	usageReportMaxDays    = 31
	usageLogsMaxDays      = 7
	usageExportMaxDays    = 31
	usageLogsDefaultLimit = 100
	usageLogsMaxLimit     = 1000
	// Day buckets start at Beijing midnight.
	usageBucketOffsetSeconds = 8 * 3600
	// Seconds-precision timestamps stay below this until year 5138; anything
	// larger is a millisecond timestamp sent by mistake.
	usageMaxSecondsTimestamp = 99_999_999_999
)

func usageAPIFail(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"success": false, "message": message})
}

func usageAPISucceed(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "message": "", "data": data})
}

// parseUsageTimestamp reads a seconds timestamp parameter.
func parseUsageTimestamp(raw string, name string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s 必须是秒级整数时间戳", name)
	}
	return value, nil
}

// validateUsageRange checks an inclusive [start, end] range in unix seconds.
// Both ends are inclusive, so the range covers end-start+1 seconds and a
// span of N days ends at start + N*86400 - 1. action names the operation in
// messages (查询 / 导出).
func validateUsageRange(start, end int64, maxDays int, now int64, action string) error {
	if start <= 0 {
		return errors.New("start_time is required")
	}
	if end <= 0 {
		return errors.New("end_time is required")
	}
	if start > usageMaxSecondsTimestamp || end > usageMaxSecondsTimestamp {
		return errors.New("时间参数应为秒级 Unix 时间戳")
	}
	if end < start {
		return errors.New("end_time 不能早于 start_time")
	}
	if end-start+1 > int64(maxDays)*86400 {
		return fmt.Errorf("%s时间跨度不能超过 %d 天", action, maxDays)
	}
	if start < now-usageAPIRecentDays*86400 {
		return fmt.Errorf("仅支持%s近 %d 天内的数据", action, usageAPIRecentDays)
	}
	return nil
}

// parseUsageRange reads and validates start_time / end_time query parameters.
func parseUsageRange(c *gin.Context, maxDays int) (int64, int64, error) {
	start, err := parseUsageTimestamp(c.Query("start_time"), "start_time")
	if err != nil {
		return 0, 0, err
	}
	end, err := parseUsageTimestamp(c.Query("end_time"), "end_time")
	if err != nil {
		return 0, 0, err
	}
	return start, end, validateUsageRange(start, end, maxDays, common.GetTimestamp(), "查询")
}

// parseUsageLogType reads log_type, defaulting to consumption.
func parseUsageLogType(raw string) (int, error) {
	if raw == "" {
		return model.LogTypeConsume, nil
	}
	logType, err := strconv.Atoi(raw)
	if err != nil || !slices.Contains([]int{model.LogTypeTopup, model.LogTypeConsume, model.LogTypeError, model.LogTypeRefund}, logType) {
		return 0, errors.New("log_type 只能是 1（充值）、2（消费）、5（错误）、6（退款）")
	}
	return logType, nil
}

func validateUsageQuotaFilter(value string) error {
	if value == "" || value == model.LogZeroFilterZero || value == model.LogZeroFilterNonZero {
		return nil
	}
	return errors.New("quota_filter 只能是 zero 或 nonzero")
}

// checkUsageModelAccess enforces the token's model allow-list on a model
// filter. A token limited to some models cannot filter on others, nor use a
// wildcard that could match them; without a model filter the whole account
// is visible, as with any token.
func checkUsageModelAccess(c *gin.Context, modelName string) error {
	limits, limited := c.Get(middleware.UsageAPIModelLimitsKey)
	if !limited || modelName == "" {
		return nil
	}
	allowed, _ := limits.([]string)
	if strings.Contains(modelName, "%") || !slices.Contains(allowed, modelName) {
		return fmt.Errorf("该令牌无权访问模型 %s", modelName)
	}
	return nil
}

func usageAmountCNY(quota int64) string {
	return strconv.FormatFloat(float64(quota)/common.QuotaPerUnit, 'f', 4, 64)
}

type usageReportResult struct {
	ModelName        *string `json:"model_name,omitempty"`
	TokenName        *string `json:"token_name,omitempty"`
	Group            *string `json:"group,omitempty"`
	Requests         int64   `json:"requests"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Quota            int64   `json:"quota"`
	AmountCNY        string  `json:"amount_cny"`
}

type usageReportBucket struct {
	BucketStartTime int64               `json:"bucket_start_time"`
	Results         []usageReportResult `json:"results"`
}

// GetUsageReport handles GET /v1/usage/report: the caller's usage summed per
// time bucket and per requested dimensions. Every bucket in the range is
// returned, empty ones with no results.
func GetUsageReport(c *gin.Context) {
	start, end, err := parseUsageRange(c, usageReportMaxDays)
	if err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	logType, err := parseUsageLogType(c.Query("log_type"))
	if err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	bucketWidth := c.DefaultQuery("bucket_width", "1d")
	widthSeconds := map[string]int64{"1h": 3600, "1d": 86400}[bucketWidth]
	if widthSeconds == 0 {
		usageAPIFail(c, http.StatusBadRequest, "bucket_width 只能是 1h 或 1d")
		return
	}
	var dimensions []model.UsageReportDimension
	for raw := range strings.SplitSeq(c.DefaultQuery("group_by", "model"), ",") {
		dimension := model.UsageReportDimension(strings.TrimSpace(raw))
		if !slices.Contains([]model.UsageReportDimension{model.UsageReportByModel, model.UsageReportByTokenName, model.UsageReportByGroup}, dimension) {
			usageAPIFail(c, http.StatusBadRequest, "group_by 只能由 model、token_name、group 组合")
			return
		}
		if !slices.Contains(dimensions, dimension) {
			dimensions = append(dimensions, dimension)
		}
	}

	rows, err := model.AggregateUserLogs(model.UsageReportQuery{
		UserID:       c.GetInt("id"),
		LogType:      logType,
		Start:        start,
		End:          end,
		BucketWidth:  widthSeconds,
		BucketOffset: usageBucketOffsetSeconds,
		Dimensions:   dimensions,
	})
	if err != nil {
		usageAPIFail(c, http.StatusInternalServerError, err.Error())
		return
	}

	firstBucket := start - (start+usageBucketOffsetSeconds)%widthSeconds
	buckets := []usageReportBucket{}
	index := map[int64]int{}
	for bucketStart := firstBucket; bucketStart <= end; bucketStart += widthSeconds {
		index[bucketStart] = len(buckets)
		buckets = append(buckets, usageReportBucket{BucketStartTime: bucketStart, Results: []usageReportResult{}})
	}
	for _, row := range rows {
		result := usageReportResult{
			Requests:         row.Requests,
			InputTokens:      row.InputTokens,
			OutputTokens:     row.OutputTokens,
			CacheReadTokens:  row.CacheReadTokens,
			CacheWriteTokens: row.CacheWriteTokens,
			Quota:            row.Quota,
			AmountCNY:        usageAmountCNY(row.Quota),
		}
		for _, dimension := range dimensions {
			switch dimension {
			case model.UsageReportByModel:
				result.ModelName = &row.ModelName
			case model.UsageReportByTokenName:
				result.TokenName = &row.TokenName
			case model.UsageReportByGroup:
				result.Group = &row.Group
			}
		}
		position, ok := index[row.BucketStart]
		if !ok {
			continue
		}
		buckets[position].Results = append(buckets[position].Results, result)
	}

	usageAPISucceed(c, http.StatusOK, gin.H{
		"object":       "usage_report",
		"start_time":   start,
		"end_time":     end,
		"bucket_width": bucketWidth,
		"next_page":    nil,
		"data":         buckets,
	})
}

type usageLogItem struct {
	ID                int    `json:"id"`
	CreatedAt         int64  `json:"created_at"`
	Type              int    `json:"type"`
	TypeName          string `json:"type_name"`
	TokenName         string `json:"token_name"`
	ModelName         string `json:"model_name"`
	Group             string `json:"group"`
	Quota             int    `json:"quota"`
	AmountCNY         string `json:"amount_cny"`
	PromptTokens      int    `json:"prompt_tokens"`
	CompletionTokens  int    `json:"completion_tokens"`
	CacheReadTokens   int64  `json:"cache_read_tokens"`
	CacheWriteTokens  int64  `json:"cache_write_tokens"`
	UseTime           int    `json:"use_time"`
	IsStream          bool   `json:"is_stream"`
	RequestID         string `json:"request_id"`
	UpstreamRequestID string `json:"upstream_request_id"`
	Content           string `json:"content"`
}

// GetUsageLogs handles GET /v1/usage/logs: the caller's log rows, newest
// first, paged by an id cursor. IP and channel fields are never returned.
func GetUsageLogs(c *gin.Context) {
	start, end, err := parseUsageRange(c, usageLogsMaxDays)
	if err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	logType, err := parseUsageLogType(c.Query("log_type"))
	if err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	quotaFilter := c.Query("quota_filter")
	if err := validateUsageQuotaFilter(quotaFilter); err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	limit := usageLogsDefaultLimit
	if raw := c.Query("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > usageLogsMaxLimit {
			usageAPIFail(c, http.StatusBadRequest, fmt.Sprintf("limit 必须是 1 到 %d 之间的整数", usageLogsMaxLimit))
			return
		}
	}
	var afterID int64
	if raw := strings.TrimSpace(c.Query("after_id")); raw != "" {
		afterID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || afterID <= 0 {
			usageAPIFail(c, http.StatusBadRequest, "after_id 必须是正整数，请直接使用上一页返回的 next_after_id")
			return
		}
	}
	modelName := c.Query("model_name")
	if err := checkUsageModelAccess(c, modelName); err != nil {
		usageAPIFail(c, http.StatusForbidden, err.Error())
		return
	}

	// ClickHouse has no auto id; its cursor is a row offset.
	cursor := model.LogExportCursor{AfterID: afterID}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		cursor = model.LogExportCursor{Offset: int(afterID)}
	}
	logs, next, err := model.GetUserLogsPage(c.GetInt("id"), logType, start, end, modelName,
		c.Query("token_name"), c.Query("group"), c.Query("request_id"), c.Query("upstream_request_id"),
		model.LogSearchFilter{Quota: quotaFilter}, true, cursor, limit+1)
	if err != nil {
		usageAPIFail(c, http.StatusInternalServerError, err.Error())
		return
	}
	hasMore := len(logs) > limit
	if hasMore {
		logs = logs[:limit]
	}
	items := make([]usageLogItem, 0, len(logs))
	for _, log := range logs {
		cacheRead, cacheWrite := model.LogCacheTokens(log.Other)
		items = append(items, usageLogItem{
			ID:                log.Id,
			CreatedAt:         log.CreatedAt,
			Type:              log.Type,
			TypeName:          service.LogTypeLabel(log.Type),
			TokenName:         log.TokenName,
			ModelName:         log.ModelName,
			Group:             log.Group,
			Quota:             log.Quota,
			AmountCNY:         usageAmountCNY(int64(log.Quota)),
			PromptTokens:      log.PromptTokens,
			CompletionTokens:  log.CompletionTokens,
			CacheReadTokens:   cacheRead,
			CacheWriteTokens:  cacheWrite,
			UseTime:           log.UseTime,
			IsStream:          log.IsStream,
			RequestID:         log.RequestId,
			UpstreamRequestID: log.UpstreamRequestId,
			Content:           log.Content,
		})
	}
	var nextAfterID any
	if hasMore {
		nextAfterID = int64(logs[len(logs)-1].Id)
		if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
			nextAfterID = int64(next.Offset - 1) // the extra probe row was read but not returned
		}
	}
	usageAPISucceed(c, http.StatusOK, gin.H{
		"object":        "list",
		"data":          items,
		"has_more":      hasMore,
		"next_after_id": nextAfterID,
	})
}

type usageExportRequest struct {
	StartTime         int64  `json:"start_time"`
	EndTime           int64  `json:"end_time"`
	LogType           *int   `json:"log_type"`
	ModelName         string `json:"model_name"`
	TokenName         string `json:"token_name"`
	Group             string `json:"group"`
	RequestID         string `json:"request_id"`
	UpstreamRequestID string `json:"upstream_request_id"`
	QuotaFilter       string `json:"quota_filter"`
}

// usageExportView is the API shape of an export task. A finished file past
// its expiry is reported as expired even before the hourly cleanup marks it.
func usageExportView(task *model.ExportTask) gin.H {
	status := task.Status
	if status == model.ExportTaskStatusSuccess && task.ExpireAt > 0 && task.ExpireAt < common.GetTimestamp() {
		status = model.ExportTaskStatusExpired
	}
	return gin.H{
		"task_id":    task.TaskID,
		"status":     status,
		"progress":   task.Progress,
		"file_name":  task.FileName,
		"file_size":  task.FileSize,
		"error_msg":  task.ErrorMsg,
		"created_at": task.CreatedAt,
		"expire_at":  task.ExpireAt,
	}
}

// CreateUsageExport handles POST /v1/usage/export.
func CreateUsageExport(c *gin.Context) {
	var request usageExportRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		usageAPIFail(c, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	logType := model.LogTypeConsume
	if request.LogType != nil {
		var err error
		if logType, err = parseUsageLogType(strconv.Itoa(*request.LogType)); err != nil {
			usageAPIFail(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := validateUsageQuotaFilter(request.QuotaFilter); err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateUsageRange(request.StartTime, request.EndTime, usageExportMaxDays, common.GetTimestamp(), "导出"); err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := checkUsageModelAccess(c, request.ModelName); err != nil {
		usageAPIFail(c, http.StatusForbidden, err.Error())
		return
	}
	filters := service.LogExportFilters{
		LogType:           logType,
		StartTimestamp:    request.StartTime,
		EndTimestamp:      request.EndTime,
		ModelName:         request.ModelName,
		TokenName:         request.TokenName,
		Group:             request.Group,
		RequestID:         request.RequestID,
		UpstreamRequestID: request.UpstreamRequestID,
		QuotaFilter:       request.QuotaFilter,
	}
	if err := service.ValidateLogExportFilters(filters, common.GetTimestamp()); err != nil {
		usageAPIFail(c, http.StatusBadRequest, err.Error())
		return
	}
	task, err := service.CreateLogExportTask(c.GetInt("id"), filters)
	if err != nil {
		if errors.Is(err, service.ErrLogExportQueueFull) {
			usageAPIFail(c, http.StatusTooManyRequests, err.Error())
			return
		}
		common.SysError("usage API export submit failed: " + err.Error())
		usageAPIFail(c, http.StatusInternalServerError, "提交导出失败")
		return
	}
	usageAPISucceed(c, http.StatusAccepted, usageExportView(task))
}

// findUsageExport loads the caller's export task, answering 404 otherwise.
func findUsageExport(c *gin.Context) *model.ExportTask {
	task, err := model.GetExportTaskByTaskID(c.Param("task_id"))
	if err != nil {
		usageAPIFail(c, http.StatusInternalServerError, "查询导出任务失败")
		return nil
	}
	if task == nil || task.UserID != c.GetInt("id") {
		usageAPIFail(c, http.StatusNotFound, "task not found")
		return nil
	}
	return task
}

// GetUsageExport handles GET /v1/usage/export/{task_id}.
func GetUsageExport(c *gin.Context) {
	if task := findUsageExport(c); task != nil {
		usageAPISucceed(c, http.StatusOK, usageExportView(task))
	}
}

// DownloadUsageExport handles GET /v1/usage/export/{task_id}/download: a 302
// to a freshly presigned link, or the link as JSON with redirect=0.
func DownloadUsageExport(c *gin.Context) {
	task := findUsageExport(c)
	if task == nil {
		return
	}
	view := usageExportView(task)
	if view["status"] == model.ExportTaskStatusExpired {
		usageAPIFail(c, http.StatusBadRequest, "导出文件已过期")
		return
	}
	if task.Status != model.ExportTaskStatusSuccess || task.OssKey == "" {
		usageAPIFail(c, http.StatusBadRequest, "导出文件不可下载")
		return
	}
	storage := service.GetAssetStorage()
	if storage == nil {
		usageAPIFail(c, http.StatusServiceUnavailable, service.ErrAssetStorageDisabled.Error())
		return
	}
	ttl := service.LogExportDownloadTTL()
	url, err := storage.PresignGet(c.Request.Context(), task.OssKey, ttl)
	if err != nil {
		common.SysError("usage API export presign failed: " + err.Error())
		usageAPIFail(c, http.StatusInternalServerError, "生成下载链接失败")
		return
	}
	if c.Query("redirect") == "0" {
		usageAPISucceed(c, http.StatusOK, gin.H{
			"url":        url,
			"file_name":  task.FileName,
			"file_size":  task.FileSize,
			"expires_in": int64(ttl.Seconds()),
		})
		return
	}
	c.Redirect(http.StatusFound, url)
}

// GetUsageBalance returns the remaining wallet balance of the account that
// owns the sk- token. It reports the account, not the token, so a token with
// unlimited quota (such as the one the creative-center app creates) still
// shows what the customer can actually spend. A shared-wallet member gets the
// smaller of the shared balance and its own remaining limits.
func GetUsageBalance(c *gin.Context) {
	balance, err := model.WalletBalanceOf(c.GetInt("id"))
	if err != nil {
		common.SysError("usage API balance query failed: " + err.Error())
		usageAPIFail(c, http.StatusInternalServerError, "查询余额失败")
		return
	}
	if !balance.Member {
		usageAPISucceed(c, http.StatusOK, gin.H{
			"object":     "balance",
			"quota":      balance.Quota,
			"amount_cny": usageAmountCNY(balance.Quota),
		})
		return
	}
	// 共享钱包成员看不到主账号钱包余额：只给自己的剩余额度与已用金额。
	var amount any
	if !balance.Unlimited {
		amount = usageAmountCNY(balance.Quota)
	}
	usageAPISucceed(c, http.StatusOK, gin.H{
		"object":        "balance",
		"shared_wallet": true,
		"unlimited":     balance.Unlimited,
		"quota":         balance.Quota,
		"amount_cny":    amount,
		"used_quota":    balance.Used,
		"used_cny":      usageAmountCNY(balance.Used),
	})
}
