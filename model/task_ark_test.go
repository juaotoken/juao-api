package model

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// setupArkTaskTestDB runs on SQLite by default. Set TEST_ARK_DIALECT to
// "mysql" or "postgres" (with TEST_MYSQL_DSN / TEST_POSTGRES_DSN) to run the
// same assertions on the other databases.
func setupArkTaskTestDB(t *testing.T) {
	t.Helper()
	previousDB, previousType, previousLogType := DB, common.MainDatabaseType(), common.LogDatabaseType()
	var driver gorm.Dialector
	dbType := common.DatabaseTypeSQLite
	switch dialect := os.Getenv("TEST_ARK_DIALECT"); dialect {
	case "", "sqlite":
		driver = sqlite.Open(t.TempDir() + "/ark.db")
	case "mysql":
		driver, dbType = mysql.Open(os.Getenv("TEST_MYSQL_DSN")), common.DatabaseTypeMySQL
	case "postgres":
		driver, dbType = postgres.Open(os.Getenv("TEST_POSTGRES_DSN")), common.DatabaseTypePostgreSQL
	default:
		t.Fatalf("unsupported TEST_ARK_DIALECT %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Migrator().DropTable(&Task{}))
	require.NoError(t, db.AutoMigrate(&Task{}))
	DB = db
	common.SetDatabaseTypes(dbType, dbType)
	t.Cleanup(func() {
		_ = db.Migrator().DropTable(&Task{})
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		DB = previousDB
		common.SetDatabaseTypes(previousType, previousLogType)
	})
}

const arkTestPlatform = constant.TaskPlatform("500")

func seedArkTask(t *testing.T, userID int, taskID string, status TaskStatus, modelName string, platform constant.TaskPlatform) {
	t.Helper()
	task := &Task{TaskID: taskID, UserId: userID, Status: status, Platform: platform, ChannelId: 7, Data: []byte(`{}`), PrivateData: TaskPrivateData{}}
	task.Properties.OriginModelName = modelName
	require.NoError(t, DB.Create(task).Error)
}

func arkTaskIDs(tasks []*Task) []string {
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.TaskID)
	}
	return ids
}

func seedArkTasks(t *testing.T) {
	t.Helper()
	seedArkTask(t, 1, "task_a", TaskStatusSuccess, "doubao-seedance-2-5-260628", arkTestPlatform)
	seedArkTask(t, 1, "task_b", TaskStatusQueued, "doubao-seedance-2-6", arkTestPlatform)
	seedArkTask(t, 1, "task_c", TaskStatusFailure, "doubao-seedance-2-5-260628", arkTestPlatform)
	seedArkTask(t, 1, "task_d", TaskStatusInProgress, "doubao_seedance%x", arkTestPlatform)
	seedArkTask(t, 1, "task_other_platform", TaskStatusSuccess, "doubao-seedance-2-5-260628", constant.TaskPlatform("54"))
	seedArkTask(t, 2, "task_other_user", TaskStatusSuccess, "doubao-seedance-2-5-260628", arkTestPlatform)
}

func TestListUserArkTasksNewestFirstForTheCallerAndPlatformOnly(t *testing.T) {
	setupArkTaskTestDB(t)
	seedArkTasks(t)

	tasks, total, err := ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{}, 0, 10)

	require.NoError(t, err)
	assert.Equal(t, int64(4), total)
	assert.Equal(t, []string{"task_d", "task_c", "task_b", "task_a"}, arkTaskIDs(tasks))
	for _, task := range tasks {
		assert.Zero(t, task.ChannelId, "the channel is not exposed")
	}
}

func TestListUserArkTasksPages(t *testing.T) {
	setupArkTaskTestDB(t)
	seedArkTasks(t)

	tasks, total, err := ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{}, 1, 2)

	require.NoError(t, err)
	assert.Equal(t, int64(4), total)
	assert.Equal(t, []string{"task_c", "task_b"}, arkTaskIDs(tasks))
}

func TestListUserArkTasksFiltersByStatuses(t *testing.T) {
	setupArkTaskTestDB(t)
	seedArkTasks(t)

	tasks, total, err := ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{Statuses: []TaskStatus{TaskStatusSuccess, TaskStatusFailure}}, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Equal(t, []string{"task_c", "task_a"}, arkTaskIDs(tasks))

	tasks, total, err = ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{Statuses: []TaskStatus{}}, 0, 10)
	require.NoError(t, err)
	assert.Zero(t, total, "a status filter that selects nothing matches nothing")
	assert.Empty(t, tasks)
}

func TestListUserArkTasksFiltersByTaskIDs(t *testing.T) {
	setupArkTaskTestDB(t)
	seedArkTasks(t)

	tasks, total, err := ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{TaskIDs: []string{"task_a", "task_b", "task_other_user"}}, 0, 10)

	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Equal(t, []string{"task_b", "task_a"}, arkTaskIDs(tasks))
}

func TestListUserArkTasksFiltersByExactModel(t *testing.T) {
	setupArkTaskTestDB(t)
	seedArkTasks(t)

	tasks, total, err := ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{Model: "doubao-seedance-2-5-260628"}, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Equal(t, []string{"task_c", "task_a"}, arkTaskIDs(tasks))

	_, total, err = ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{Model: "doubao-seedance-2-5"}, 0, 10)
	require.NoError(t, err)
	assert.Zero(t, total, "a prefix is not a match")

	tasks, total, err = ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{Model: "doubao_seedance%x"}, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total, "LIKE wildcards in the model name are literal")
	assert.Equal(t, []string{"task_d"}, arkTaskIDs(tasks))

	_, total, err = ListUserArkTasks(1, arkTestPlatform, ArkTaskFilter{Model: "doubaoXseedance%x"}, 0, 10)
	require.NoError(t, err)
	assert.Zero(t, total)
}
