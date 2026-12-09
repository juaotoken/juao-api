package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type ExportTask struct {
	ID        int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	TaskID    string `json:"task_id" gorm:"type:varchar(64);uniqueIndex:idx_export_task_id;not null"`
	UserID    int    `json:"user_id" gorm:"index:idx_export_user_created;not null"`
	Type      string `json:"type" gorm:"type:varchar(32);not null"` // usage_logs
	Filters   string `json:"filters" gorm:"type:text"`              // JSON snapshot of the query filters
	FileName  string `json:"file_name" gorm:"type:varchar(255)"`
	FileSize  int64  `json:"file_size" gorm:"default:0"`
	OssKey    string `json:"-" gorm:"type:varchar(512)"`                                // internal object key; download links are presigned on demand
	Status    string `json:"status" gorm:"type:varchar(32);not null;default:'pending'"` // pending/running/success/failed/expired
	Progress  int    `json:"progress" gorm:"default:0"`                                 // 0-100
	ErrorMsg  string `json:"error_msg" gorm:"type:text"`
	CreatedAt int64  `json:"created_at" gorm:"bigint;index:idx_export_user_created;not null"`
	UpdatedAt int64  `json:"updated_at" gorm:"bigint;not null"`
	ExpireAt  int64  `json:"expire_at" gorm:"bigint;index"` // 0 until success; file removed once past this
	Deleted   bool   `json:"-" gorm:"default:false"`
}

const (
	ExportTaskTypeUsageLogs = "usage_logs"

	ExportTaskStatusPending = "pending"
	ExportTaskStatusRunning = "running"
	ExportTaskStatusSuccess = "success"
	ExportTaskStatusFailed  = "failed"
	ExportTaskStatusExpired = "expired"
)

func (task *ExportTask) BeforeCreate(_ *gorm.DB) error {
	now := common.GetTimestamp()
	task.CreatedAt = now
	task.UpdatedAt = now
	return nil
}

func CreateExportTask(userID int, taskType string, filters string, fileName string) (*ExportTask, error) {
	taskID := common.NewRequestId()
	task := &ExportTask{
		TaskID:   taskID,
		UserID:   userID,
		Type:     taskType,
		Filters:  filters,
		FileName: fileName,
		Status:   ExportTaskStatusPending,
	}
	if err := DB.Create(task).Error; err != nil {
		return nil, err
	}
	return task, nil
}

func GetExportTaskByID(id int64, userID int) (*ExportTask, error) {
	var task ExportTask
	err := DB.Where("id = ? AND user_id = ? AND deleted = ?", id, userID, false).First(&task).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &task, nil
}

func GetExportTaskByTaskID(taskID string) (*ExportTask, error) {
	var task ExportTask
	err := DB.Where("task_id = ? AND deleted = ?", taskID, false).First(&task).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &task, nil
}

// ExportTaskFilter narrows a user's export task list. Empty fields do not
// filter. Status must be one of the ExportTaskStatus* values.
type ExportTaskFilter struct {
	Status    string
	StartTime int64
	EndTime   int64
}

func (filter ExportTaskFilter) apply(tx *gorm.DB) (*gorm.DB, error) {
	if filter.Status != "" && !isExportTaskStatus(filter.Status) {
		return nil, errors.New("invalid status")
	}
	if filter.Status != "" {
		tx = tx.Where("status = ?", filter.Status)
	}
	if filter.StartTime > 0 {
		tx = tx.Where("created_at >= ?", filter.StartTime)
	}
	if filter.EndTime > 0 {
		tx = tx.Where("created_at <= ?", filter.EndTime)
	}
	return tx, nil
}

func isExportTaskStatus(status string) bool {
	switch status {
	case ExportTaskStatusPending, ExportTaskStatusRunning, ExportTaskStatusSuccess,
		ExportTaskStatusFailed, ExportTaskStatusExpired:
		return true
	default:
		return false
	}
}

func ListExportTasks(userID int, filter ExportTaskFilter, offset, limit int) ([]*ExportTask, int64, error) {
	var tasks []*ExportTask
	var total int64
	tx, err := filter.apply(DB.Where("user_id = ? AND deleted = ?", userID, false))
	if err != nil {
		return nil, 0, err
	}
	if err := tx.Model(&ExportTask{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err = tx.Order("created_at desc, id desc").Offset(offset).Limit(limit).Find(&tasks).Error
	return tasks, total, err
}

func CountRunningExportTasks(userID int) (int64, error) {
	var count int64
	err := DB.Model(&ExportTask{}).
		Where("user_id = ? AND status IN ? AND deleted = ?",
			userID, []string{ExportTaskStatusPending, ExportTaskStatusRunning}, false).
		Count(&count).Error
	return count, err
}

func UpdateExportTaskProgress(taskID string, progress int) error {
	return DB.Model(&ExportTask{}).Where("task_id = ?", taskID).Updates(map[string]any{
		"progress":   progress,
		"updated_at": common.GetTimestamp(),
	}).Error
}

func FinishExportTask(taskID string, ossKey string, fileSize int64, expireDays int) error {
	now := common.GetTimestamp()
	return DB.Model(&ExportTask{}).Where("task_id = ?", taskID).Updates(map[string]any{
		"status":     ExportTaskStatusSuccess,
		"oss_key":    ossKey,
		"file_size":  fileSize,
		"progress":   100,
		"expire_at":  now + int64(expireDays*86400),
		"updated_at": now,
	}).Error
}

func FailExportTask(taskID string, errorMsg string) error {
	return DB.Model(&ExportTask{}).Where("task_id = ?", taskID).Updates(map[string]any{
		"status":     ExportTaskStatusFailed,
		"error_msg":  errorMsg,
		"updated_at": common.GetTimestamp(),
	}).Error
}

func MarkExportTaskRunning(taskID string) error {
	return DB.Model(&ExportTask{}).Where("task_id = ? AND status = ?", taskID, ExportTaskStatusPending).Updates(map[string]any{
		"status":     ExportTaskStatusRunning,
		"updated_at": common.GetTimestamp(),
	}).Error
}

func MarkExpiredExportTasks() (int64, error) {
	now := common.GetTimestamp()
	result := DB.Model(&ExportTask{}).
		Where("status = ? AND expire_at > 0 AND expire_at <= ?", ExportTaskStatusSuccess, now).
		Update("status", ExportTaskStatusExpired)
	return result.RowsAffected, result.Error
}

func FindExpiredExportTasksForCleanup(limit int) ([]*ExportTask, error) {
	var tasks []*ExportTask
	err := DB.Where("status = ? AND oss_key != ''", ExportTaskStatusExpired).
		Limit(limit).Find(&tasks).Error
	return tasks, err
}

func ClearExportTaskOss(id int64) error {
	return DB.Model(&ExportTask{}).Where("id = ?", id).Updates(map[string]any{
		"oss_key":    "",
		"updated_at": common.GetTimestamp(),
	}).Error
}

func DeleteExportTask(id int64, userID int) error {
	return DB.Model(&ExportTask{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{
			"deleted":    true,
			"updated_at": common.GetTimestamp(),
		}).Error
}
