package model

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
)

// ArkTaskFilter narrows the Ark task list (GET /api/v3/contents/generations/tasks).
type ArkTaskFilter struct {
	// Statuses selects tasks in any of these statuses. nil means every
	// status; an empty, non-nil slice matches nothing.
	Statuses []TaskStatus
	// TaskIDs selects these platform task ids; empty means every task.
	TaskIDs []string
	// Model selects tasks submitted for exactly this client model name.
	Model string
}

// ListUserArkTasks returns one page of the user's tasks on platform, newest
// first, and the total matching the filter. The channel id is not loaded.
func ListUserArkTasks(userID int, platform constant.TaskPlatform, filter ArkTaskFilter, offset, limit int) ([]*Task, int64, error) {
	tasks := make([]*Task, 0)
	if filter.Statuses != nil && len(filter.Statuses) == 0 {
		return tasks, 0, nil
	}
	query := DB.Model(&Task{}).Where("user_id = ? AND platform = ?", userID, platform)
	if filter.Statuses != nil {
		statuses := make([]string, 0, len(filter.Statuses))
		for _, status := range filter.Statuses {
			statuses = append(statuses, string(status))
		}
		query = query.Where("status IN ?", statuses)
	}
	if len(filter.TaskIDs) > 0 {
		query = query.Where("task_id IN ?", filter.TaskIDs)
	}
	if modelName := strings.TrimSpace(filter.Model); modelName != "" {
		// The client model name lives in the properties JSON. MySQL normalizes
		// stored JSON with a space after each colon; SQLite and PostgreSQL keep
		// it as written, so both spellings are matched. The value is escaped
		// so LIKE wildcards in a model name stay literal.
		literal := escapeLikeLiteral(modelName)
		column := arkPropertiesText()
		query = query.Where(column+" LIKE ? ESCAPE '!' OR "+column+" LIKE ? ESCAPE '!'",
			`%"origin_model_name":"`+literal+`"%`, `%"origin_model_name": "`+literal+`"%`)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Omit("channel_id").Order("id desc").Offset(offset).Limit(limit).Find(&tasks).Error
	return tasks, total, err
}

// arkPropertiesText is the properties column as text for LIKE matching.
func arkPropertiesText() string {
	switch common.MainDatabaseType() {
	case common.DatabaseTypePostgreSQL:
		return "CAST(properties AS TEXT)"
	case common.DatabaseTypeMySQL:
		return "CAST(properties AS CHAR)"
	}
	return "properties"
}

// escapeLikeLiteral escapes LIKE wildcards with '!' (used with ESCAPE '!').
func escapeLikeLiteral(value string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(value)
}
