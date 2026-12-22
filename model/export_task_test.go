package model

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// setupExportTaskTestDB runs on SQLite by default. Set TEST_EXPORT_DIALECT to
// "mysql" or "postgres" (with TEST_MYSQL_DSN / TEST_POSTGRES_DSN pointing at a
// throwaway loopback instance) to run the same cases on that engine.
func setupExportTaskTestDB(t *testing.T) {
	t.Helper()
	previousDB := DB
	previousLogDB := LOG_DB
	previousType := common.MainDatabaseType()
	previousLogType := common.LogDatabaseType()
	dialect := os.Getenv("TEST_EXPORT_DIALECT")
	var driver gorm.Dialector
	dbType := common.DatabaseTypeSQLite
	switch dialect {
	case "", "sqlite":
		driver = sqlite.Open(t.TempDir() + "/export.db")
	case "mysql":
		driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
		dbType = common.DatabaseTypeMySQL
	case "postgres":
		driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
		dbType = common.DatabaseTypePostgreSQL
	default:
		t.Fatalf("unsupported TEST_EXPORT_DIALECT %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	tables := []any{&ExportTask{}, &SystemTask{}, &SystemTaskLock{}, &Log{}}
	require.NoError(t, db.Migrator().DropTable(tables...))
	require.NoError(t, db.AutoMigrate(tables...))
	// A second AutoMigrate must be a no-op (no repeated ALTERs on restart).
	require.NoError(t, db.AutoMigrate(tables...))
	DB = db
	LOG_DB = db
	common.SetMainDatabaseType(dbType)
	common.SetLogDatabaseType(dbType)
	t.Cleanup(func() {
		_ = db.Migrator().DropTable(tables...)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		DB = previousDB
		LOG_DB = previousLogDB
		common.SetMainDatabaseType(previousType)
		common.SetLogDatabaseType(previousLogType)
	})
}

func insertExportLog(t *testing.T, id, userID, logType int, createdAt int64) {
	t.Helper()
	require.NoError(t, LOG_DB.Create(&Log{
		Id:        id,
		UserId:    userID,
		CreatedAt: createdAt,
		Type:      logType,
		Username:  "u",
	}).Error)
}

// 导出必须走 keyset 分页：大用户有上千万行日志，深 offset 会让生产库
// 扫过整段索引。这里钉住「按 id 递减、每页接着上一页最后一条」的契约。
func TestGetUserLogsPagePagesByKeyset(t *testing.T) {
	setupExportTaskTestDB(t)
	for id := 1; id <= 5; id++ {
		insertExportLog(t, id, 1, LogTypeConsume, int64(1_800_000_000+id))
	}
	insertExportLog(t, 6, 2, LogTypeConsume, 1_800_000_100) // 其他用户不可见

	const start, end = 1_799_999_000, 1_800_001_000
	page1, cur1, err := GetUserLogsPage(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{}, true, LogExportCursor{}, 2)
	require.NoError(t, err)
	require.Len(t, page1, 2)
	assert.Equal(t, 5, page1[0].Id)
	assert.Equal(t, 4, page1[1].Id)

	page2, cur2, err := GetUserLogsPage(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{}, true, cur1, 2)
	require.NoError(t, err)
	require.Len(t, page2, 2)
	assert.Equal(t, 3, page2[0].Id)
	assert.Equal(t, 2, page2[1].Id)

	page3, _, err := GetUserLogsPage(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{}, true, cur2, 2)
	require.NoError(t, err)
	require.Len(t, page3, 1)
	assert.Equal(t, 1, page3[0].Id)

	total, err := CountUserLogs(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{}, true)
	require.NoError(t, err)
	assert.Equal(t, int64(5), total)
}

func TestCountUserLogsAppliesSameFiltersAsList(t *testing.T) {
	setupExportTaskTestDB(t)
	insertExportLog(t, 1, 1, LogTypeConsume, 1_800_000_001)
	insertExportLog(t, 2, 1, LogTypeError, 1_800_000_002)
	insertExportLog(t, 3, 1, LogTypeError, 1_800_000_003)

	const start, end = 1_799_999_000, 1_800_001_000
	all, err := CountUserLogs(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{}, true)
	require.NoError(t, err)
	assert.Equal(t, int64(3), all)

	errorsOnly, err := CountUserLogs(1, LogTypeError, start, end, "", "", "", "", "", LogSearchFilter{}, true)
	require.NoError(t, err)
	assert.Equal(t, int64(2), errorsOnly)

	// 零额度过滤会把集合限定到消费/错误日志，再按 quota = 0 过滤。
	zeroQuota, err := CountUserLogs(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{Quota: LogZeroFilterZero}, true)
	require.NoError(t, err)
	assert.Equal(t, int64(3), zeroQuota)

	nonZeroQuota, err := CountUserLogs(1, LogTypeUnknown, start, end, "", "", "", "", "", LogSearchFilter{Quota: LogZeroFilterNonZero}, true)
	require.NoError(t, err)
	assert.Equal(t, int64(0), nonZeroQuota)
}

// 每个导出任务必须有自己的 active_key，否则同一时刻全站只允许一个导出任务，
// 其他用户的任务会永远停在 pending。
func TestCreateSystemTaskWithActiveKeyAllowsIndependentTasks(t *testing.T) {
	setupExportTaskTestDB(t)

	key1 := "log_export:task1"
	key2 := "log_export:task2"
	_, err := CreateSystemTaskWithActiveKey(SystemTaskTypeLogExport, nil, nil, &key1)
	require.NoError(t, err)
	_, err = CreateSystemTaskWithActiveKey(SystemTaskTypeLogExport, nil, nil, &key2)
	require.NoError(t, err)

	// 相同的 active_key 仍然被唯一索引去重（防重复入队）。
	_, err = CreateSystemTaskWithActiveKey(SystemTaskTypeLogExport, nil, nil, &key1)
	require.Error(t, err)

	var count int64
	require.NoError(t, DB.Model(&SystemTask{}).Where("type = ?", SystemTaskTypeLogExport).Count(&count).Error)
	assert.Equal(t, int64(2), count)
}

// 下载中心需要按状态与创建时间过滤任务。
func TestListExportTasksFiltersByStatusAndCreatedRange(t *testing.T) {
	setupExportTaskTestDB(t)
	base := int64(1_800_000_000)
	rows := []*ExportTask{
		{TaskID: "s1", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusSuccess, CreatedAt: base, UpdatedAt: base},
		{TaskID: "s2", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusSuccess, CreatedAt: base + 1000, UpdatedAt: base + 1000},
		{TaskID: "f1", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusFailed, CreatedAt: base + 2000, UpdatedAt: base + 2000},
		{TaskID: "r1", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusRunning, CreatedAt: base + 3000, UpdatedAt: base + 3000},
		{TaskID: "other", UserID: 2, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusSuccess, CreatedAt: base, UpdatedAt: base},
	}
	for _, row := range rows {
		// BeforeCreate 会把 CreatedAt 改成当前时间，所以先记下期望值再做插入。
		createdAt, updatedAt := row.CreatedAt, row.UpdatedAt
		require.NoError(t, DB.Create(row).Error)
		require.NoError(t, DB.Exec("UPDATE export_tasks SET created_at = ?, updated_at = ? WHERE id = ?",
			createdAt, updatedAt, row.ID).Error)
	}

	all, total, err := ListExportTasks(1, ExportTaskFilter{}, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(4), total)
	require.Len(t, all, 4)
	// 新的在前，便于用户先看到刚提交的任务。
	assert.Equal(t, "r1", all[0].TaskID)

	success, total, err := ListExportTasks(1, ExportTaskFilter{Status: ExportTaskStatusSuccess}, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Len(t, success, 2)

	inRange, total, err := ListExportTasks(1, ExportTaskFilter{StartTime: base + 500, EndTime: base + 2500}, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Equal(t, []string{"f1", "s2"}, []string{inRange[0].TaskID, inRange[1].TaskID})

	combined, total, err := ListExportTasks(1, ExportTaskFilter{Status: ExportTaskStatusSuccess, StartTime: base + 500}, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	assert.Equal(t, "s2", combined[0].TaskID)

	// 非法状态直接拒绝，避免拼出意外查询。
	_, _, err = ListExportTasks(1, ExportTaskFilter{Status: "bogus"}, 0, 20)
	require.Error(t, err)
}

func TestMarkExpiredExportTasksOnlyExpiresFinishedPastDue(t *testing.T) {
	setupExportTaskTestDB(t)
	now := common.GetTimestamp()
	rows := []*ExportTask{
		{TaskID: "a", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusSuccess, OssKey: "exports/1/a.csv", ExpireAt: now - 10},
		{TaskID: "b", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusSuccess, OssKey: "exports/1/b.csv", ExpireAt: now + 3600},
		{TaskID: "c", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusRunning},
		{TaskID: "d", UserID: 1, Type: ExportTaskTypeUsageLogs, Status: ExportTaskStatusFailed},
	}
	for _, row := range rows {
		require.NoError(t, DB.Create(row).Error)
	}

	affected, err := MarkExpiredExportTasks()
	require.NoError(t, err)
	assert.Equal(t, int64(1), affected)

	cleanup, err := FindExpiredExportTasksForCleanup(10)
	require.NoError(t, err)
	require.Len(t, cleanup, 1)
	assert.Equal(t, "a", cleanup[0].TaskID)
}
