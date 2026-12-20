package model

import (
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// setupTaskCallbackTestDB runs on SQLite by default; TEST_ARK_DIALECT selects
// mysql or postgres as for the Ark task list tests.
func setupTaskCallbackTestDB(t *testing.T) {
	t.Helper()
	previousDB, previousType, previousLogType := DB, common.MainDatabaseType(), common.LogDatabaseType()
	var driver gorm.Dialector
	dbType := common.DatabaseTypeSQLite
	switch dialect := os.Getenv("TEST_ARK_DIALECT"); dialect {
	case "", "sqlite":
		driver = sqlite.Open(t.TempDir() + "/callback.db")
	case "mysql":
		driver, dbType = mysql.Open(os.Getenv("TEST_MYSQL_DSN")), common.DatabaseTypeMySQL
	case "postgres":
		driver, dbType = postgres.Open(os.Getenv("TEST_POSTGRES_DSN")), common.DatabaseTypePostgreSQL
	default:
		t.Fatalf("unsupported TEST_ARK_DIALECT %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Migrator().DropTable(&TaskCallback{}))
	require.NoError(t, db.AutoMigrate(&TaskCallback{}))
	require.NoError(t, db.AutoMigrate(&TaskCallback{}), "a second migration is a no-op")
	DB = db
	common.SetDatabaseTypes(dbType, dbType)
	t.Cleanup(func() {
		_ = db.Migrator().DropTable(&TaskCallback{})
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		DB = previousDB
		common.SetDatabaseTypes(previousType, previousLogType)
	})
}

func queueCallback(t *testing.T, taskID, status string) *TaskCallback {
	t.Helper()
	callback := &TaskCallback{TaskID: taskID, UserId: 1, URL: "https://hooks.example.com/x", Format: TaskCallbackFormatArk, Status: status, Payload: `{}`, MaxAttempts: 3}
	require.NoError(t, CreateTaskCallback(callback))
	return callback
}

func reloadCallback(t *testing.T, id int64) TaskCallback {
	t.Helper()
	var callback TaskCallback
	require.NoError(t, DB.First(&callback, id).Error)
	return callback
}

func TestCreateTaskCallbackIsDueImmediately(t *testing.T) {
	setupTaskCallbackTestDB(t)
	callback := queueCallback(t, "task_1", "succeeded")

	stored := reloadCallback(t, callback.ID)

	assert.Equal(t, TaskCallbackPending, stored.State)
	assert.LessOrEqual(t, stored.NextAttemptAt, time.Now().Unix())
	assert.Zero(t, stored.Attempts)
}

func TestClaimDueTaskCallbacksClaimsEachRowOnce(t *testing.T) {
	setupTaskCallbackTestDB(t)
	first := queueCallback(t, "task_1", "running")
	second := queueCallback(t, "task_1", "succeeded")
	now := time.Now().Unix()

	claimed, err := ClaimDueTaskCallbacks(now, now+30, 10)
	require.NoError(t, err)
	require.Len(t, claimed, 2)
	assert.Equal(t, first.ID, claimed[0].ID, "oldest first")
	assert.Equal(t, TaskCallbackSending, reloadCallback(t, second.ID).State)

	again, err := ClaimDueTaskCallbacks(now, now+30, 10)
	require.NoError(t, err)
	assert.Empty(t, again, "a leased notification is not claimed twice")

	reclaimed, err := ClaimDueTaskCallbacks(now+31, now+60, 10)
	require.NoError(t, err)
	assert.Len(t, reclaimed, 2, "an expired lease (sender crashed) is claimed again")
}

func TestClaimDueTaskCallbacksSkipsFutureRetries(t *testing.T) {
	setupTaskCallbackTestDB(t)
	callback := queueCallback(t, "task_1", "succeeded")
	now := time.Now().Unix()
	require.NoError(t, FinishTaskCallbackAttempt(callback.ID, false, 500, "boom", now+60))

	claimed, err := ClaimDueTaskCallbacks(now, now+30, 10)
	require.NoError(t, err)
	assert.Empty(t, claimed)

	claimed, err = ClaimDueTaskCallbacks(now+60, now+90, 10)
	require.NoError(t, err)
	assert.Len(t, claimed, 1)
}

func TestFinishTaskCallbackAttemptRecordsTheOutcome(t *testing.T) {
	setupTaskCallbackTestDB(t)
	delivered := queueCallback(t, "task_1", "succeeded")
	retry := queueCallback(t, "task_2", "succeeded")
	failed := queueCallback(t, "task_3", "running")

	require.NoError(t, FinishTaskCallbackAttempt(delivered.ID, true, 204, "", 0))
	require.NoError(t, FinishTaskCallbackAttempt(retry.ID, false, 502, "bad gateway", time.Now().Unix()+10))
	require.NoError(t, FinishTaskCallbackAttempt(failed.ID, false, 0, "connection refused", 0))

	got := reloadCallback(t, delivered.ID)
	assert.Equal(t, TaskCallbackDelivered, got.State)
	assert.Equal(t, 1, got.Attempts)
	assert.Equal(t, 204, got.LastHTTPStatus)

	got = reloadCallback(t, retry.ID)
	assert.Equal(t, TaskCallbackPending, got.State)
	assert.Equal(t, 1, got.Attempts)
	assert.Equal(t, "bad gateway", got.LastError)

	got = reloadCallback(t, failed.ID)
	assert.Equal(t, TaskCallbackFailed, got.State)
	assert.Equal(t, "connection refused", got.LastError)
}

func TestListAndCleanupTaskCallbacks(t *testing.T) {
	setupTaskCallbackTestDB(t)
	old := queueCallback(t, "task_1", "running")
	recent := queueCallback(t, "task_1", "succeeded")
	pending := queueCallback(t, "task_2", "succeeded")
	require.NoError(t, FinishTaskCallbackAttempt(old.ID, true, 200, "", 0))
	require.NoError(t, FinishTaskCallbackAttempt(recent.ID, true, 200, "", 0))
	require.NoError(t, DB.Model(&TaskCallback{}).Where("id IN ?", []int64{old.ID, pending.ID}).Update("created_at", 1).Error)

	listed, err := ListTaskCallbacks("task_1")
	require.NoError(t, err)
	assert.Len(t, listed, 2)

	deleted, err := DeleteFinishedTaskCallbacksBefore(time.Now().Unix()-3600, 100)
	require.NoError(t, err)
	assert.Equal(t, int64(1), deleted, "only finished notifications older than the cutoff")
	var remaining int64
	require.NoError(t, DB.Model(&TaskCallback{}).Count(&remaining).Error)
	assert.Equal(t, int64(2), remaining, "a pending notification is kept however old")
}
