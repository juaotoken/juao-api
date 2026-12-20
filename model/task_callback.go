package model

import (
	"time"

	"gorm.io/gorm"
)

// Task callback formats: the shape of the callback body, chosen by the API the
// client submitted the task through.
const (
	// TaskCallbackFormatArk is the Ark task object, for tasks submitted on
	// /api/v3/contents/generations/tasks.
	TaskCallbackFormatArk = "ark"
	// TaskCallbackFormatTask is the gateway task response returned by GET
	// /v1/video/generations/{id}, for tasks submitted on /v1/video/generations.
	TaskCallbackFormatTask = "task"
)

// TaskCallbackTarget is where and how the gateway notifies the client of task
// status changes. It lives in the task's private data: the client's callback
// URL is never sent upstream, so no vendor can call the client directly.
type TaskCallbackTarget struct {
	URL    string `json:"url"`
	Format string `json:"format"`
}

// Task callback delivery states.
const (
	TaskCallbackPending   = "pending"
	TaskCallbackSending   = "sending"
	TaskCallbackDelivered = "delivered"
	TaskCallbackFailed    = "failed"
)

// TaskCallback is one notification in the callback outbox: written when a
// task's status changes, delivered by the callback worker, retried on failure
// and kept for troubleshooting.
type TaskCallback struct {
	ID             int64  `json:"id" gorm:"primaryKey"`
	TaskID         string `json:"task_id" gorm:"type:varchar(191);index"`
	UserId         int    `json:"user_id" gorm:"index"`
	URL            string `json:"url" gorm:"type:text"`
	Format         string `json:"format" gorm:"type:varchar(16)"`
	Status         string `json:"status" gorm:"type:varchar(20)"` // the task status this notification reports
	Payload        string `json:"payload" gorm:"type:text"`
	Attempts       int    `json:"attempts"`
	MaxAttempts    int    `json:"max_attempts"`
	State          string `json:"state" gorm:"type:varchar(16);index"`
	NextAttemptAt  int64  `json:"next_attempt_at" gorm:"bigint;index"`
	LockedUntil    int64  `json:"locked_until" gorm:"bigint"`
	LastHTTPStatus int    `json:"last_http_status"`
	LastError      string `json:"last_error" gorm:"type:varchar(512)"`
	CreatedAt      int64  `json:"created_at" gorm:"bigint;index"`
	UpdatedAt      int64  `json:"updated_at" gorm:"bigint"`
}

// CreateTaskCallback queues a notification for immediate delivery.
func CreateTaskCallback(callback *TaskCallback) error {
	now := time.Now().Unix()
	callback.State = TaskCallbackPending
	callback.NextAttemptAt = now
	callback.CreatedAt, callback.UpdatedAt = now, now
	return DB.Create(callback).Error
}

// ClaimDueTaskCallbacks claims up to limit notifications that are due (or
// whose previous sender's lease expired) until lockUntil. Each row is claimed
// with a conditional update, so nodes running the worker concurrently never
// deliver the same notification twice at once.
func ClaimDueTaskCallbacks(now, lockUntil int64, limit int) ([]*TaskCallback, error) {
	var candidates []*TaskCallback
	err := DB.Where("(state = ? AND next_attempt_at <= ?) OR (state = ? AND locked_until < ?)",
		TaskCallbackPending, now, TaskCallbackSending, now).
		Order("next_attempt_at asc, id asc").Limit(limit).Find(&candidates).Error
	if err != nil {
		return nil, err
	}
	claimed := make([]*TaskCallback, 0, len(candidates))
	for _, callback := range candidates {
		result := DB.Model(&TaskCallback{}).
			Where("id = ? AND ((state = ? AND next_attempt_at <= ?) OR (state = ? AND locked_until < ?))",
				callback.ID, TaskCallbackPending, now, TaskCallbackSending, now).
			Updates(map[string]any{"state": TaskCallbackSending, "locked_until": lockUntil, "updated_at": now})
		if result.Error != nil {
			return claimed, result.Error
		}
		if result.RowsAffected == 1 {
			callback.State, callback.LockedUntil = TaskCallbackSending, lockUntil
			claimed = append(claimed, callback)
		}
	}
	return claimed, nil
}

// FinishTaskCallbackAttempt records the outcome of one delivery attempt:
// delivered, scheduled for retry at nextAttemptAt, or failed for good when
// nextAttemptAt is 0.
func FinishTaskCallbackAttempt(id int64, delivered bool, httpStatus int, errorMessage string, nextAttemptAt int64) error {
	now := time.Now().Unix()
	state := TaskCallbackFailed
	switch {
	case delivered:
		state = TaskCallbackDelivered
	case nextAttemptAt > 0:
		state = TaskCallbackPending
	}
	if len(errorMessage) > 500 {
		errorMessage = errorMessage[:500]
	}
	return DB.Model(&TaskCallback{}).Where("id = ?", id).Updates(map[string]any{
		"state":            state,
		"attempts":         gorm.Expr("attempts + 1"),
		"last_http_status": httpStatus,
		"last_error":       errorMessage,
		"next_attempt_at":  nextAttemptAt,
		"locked_until":     0,
		"updated_at":       now,
	}).Error
}

// ListTaskCallbacks returns the notifications of a task, oldest first.
func ListTaskCallbacks(taskID string) ([]*TaskCallback, error) {
	var callbacks []*TaskCallback
	err := DB.Where("task_id = ?", taskID).Order("id asc").Find(&callbacks).Error
	return callbacks, err
}

// DeleteFinishedTaskCallbacksBefore removes delivered and failed
// notifications created before cutoff, at most limit rows per call.
func DeleteFinishedTaskCallbacksBefore(cutoff int64, limit int) (int64, error) {
	var ids []int64
	if err := DB.Model(&TaskCallback{}).
		Where("state IN ? AND created_at < ?", []string{TaskCallbackDelivered, TaskCallbackFailed}, cutoff).
		Limit(limit).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return 0, err
	}
	result := DB.Where("id IN ?", ids).Delete(&TaskCallback{})
	return result.RowsAffected, result.Error
}
