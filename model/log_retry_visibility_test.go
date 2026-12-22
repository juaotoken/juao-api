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

// useRetryVisibilityLogDB 把 LOG_DB 切到指定方言的库并建好 logs 表。
// mysql / postgres 需要 TEST_MYSQL_DSN / TEST_POSTGRES_DSN，未配置时跳过。
func useRetryVisibilityLogDB(t *testing.T, dialect string) {
	t.Helper()
	var driver gorm.Dialector
	dbType := common.DatabaseTypeSQLite
	switch dialect {
	case "sqlite":
		driver = sqlite.Open(":memory:")
	case "mysql":
		dsn := os.Getenv("TEST_MYSQL_DSN")
		if dsn == "" {
			t.Skip("TEST_MYSQL_DSN is not configured")
		}
		driver, dbType = mysql.Open(dsn), common.DatabaseTypeMySQL
	case "postgres":
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN is not configured")
		}
		driver, dbType = postgres.Open(dsn), common.DatabaseTypePostgreSQL
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.Migrator().DropTable(&Log{}))
	require.NoError(t, db.AutoMigrate(&Log{}))

	previousLogDB, previousMain, previousLog := LOG_DB, common.MainDatabaseType(), common.LogDatabaseType()
	LOG_DB = db
	common.SetDatabaseTypes(previousMain, dbType)
	initCol()
	t.Cleanup(func() {
		_ = db.Migrator().DropTable(&Log{})
		_ = sqlDB.Close()
		LOG_DB = previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		initCol()
	})
}

// 线上两个真实请求的形态：
//   - req-retry-ok：一次 503 失败 → 重试成功（1 条错误 + 1 条消费）
//   - req-retry-fail：重试 2 次全部失败（3 条错误，常落在同一秒）
//
// 普通用户只能看到每个请求的最终结果；管理员看全部尝试。
func TestGetUserLogsHidesRetriedErrorAttempts(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useRetryVisibilityLogDB(t, dialect)
			const userId, otherUserId, tokenId = 50, 51, 9
			rows := []Log{
				{UserId: userId, TokenId: tokenId, Type: LogTypeError, CreatedAt: 100, RequestId: "req-retry-fail", Content: "status_code=400, first"},
				{UserId: userId, TokenId: tokenId, Type: LogTypeError, CreatedAt: 113, RequestId: "req-retry-fail", Content: "status_code=400, second"},
				{UserId: userId, TokenId: tokenId, Type: LogTypeError, CreatedAt: 113, RequestId: "req-retry-fail", Content: "status_code=400, final"},
				{UserId: userId, TokenId: tokenId, Type: LogTypeError, CreatedAt: 200, RequestId: "req-retry-ok", Content: "status_code=503, retried"},
				{UserId: userId, TokenId: tokenId, Type: LogTypeConsume, CreatedAt: 262, RequestId: "req-retry-ok", Content: "consume"},
				{UserId: userId, TokenId: tokenId, Type: LogTypeError, CreatedAt: 300, RequestId: "req-single-fail", Content: "status_code=500, only"},
				// 他人的同 request_id 日志不能把本用户的失败「挤掉」。
				{UserId: otherUserId, Type: LogTypeConsume, CreatedAt: 301, RequestId: "req-single-fail", Content: "other user"},
				{UserId: userId, TokenId: tokenId, Type: LogTypeTopup, CreatedAt: 400, Content: "topup"},
			}
			for i := range rows {
				require.NoError(t, LOG_DB.Create(&rows[i]).Error)
			}
			contents := func(logs []*Log) []string {
				result := make([]string, 0, len(logs))
				for _, log := range logs {
					result = append(result, log.Content)
				}
				return result
			}

			userLogs, total, err := GetUserLogs(userId, LogTypeUnknown, 0, 0, "", "", 0, 50, "", "", "", LogSearchFilter{}, true)
			require.NoError(t, err)
			assert.Equal(t, []string{"topup", "status_code=500, only", "consume", "status_code=400, final"}, contents(userLogs))
			assert.EqualValues(t, 4, total, "分页总数必须与过滤后的行数一致")

			errorLogs, total, err := GetUserLogs(userId, LogTypeError, 0, 0, "", "", 0, 50, "", "", "", LogSearchFilter{}, true)
			require.NoError(t, err)
			assert.Equal(t, []string{"status_code=500, only", "status_code=400, final"}, contents(errorLogs))
			assert.EqualValues(t, 2, total)

			byRequest, _, err := GetUserLogs(userId, LogTypeUnknown, 0, 0, "", "", 0, 50, "", "req-retry-ok", "", LogSearchFilter{}, true)
			require.NoError(t, err)
			assert.Equal(t, []string{"consume"}, contents(byRequest), "按 request_id 查也只看到重试后的成功日志")

			adminView, total, err := GetUserLogs(userId, LogTypeError, 0, 0, "", "", 0, 50, "", "", "", LogSearchFilter{}, false)
			require.NoError(t, err)
			assert.Len(t, adminView, 5, "管理员看到全部失败尝试")
			assert.EqualValues(t, 5, total)

			tokenLogs, err := GetLogByTokenId(tokenId)
			require.NoError(t, err)
			assert.Equal(t, []string{"topup", "status_code=500, only", "consume", "status_code=400, final"}, contents(tokenLogs))
		})
	}
}

func TestErrorLogRawRequestBodyLimitOption(t *testing.T) {
	previousLimit, previousMap := common.ErrorLogRawRequestBodyLimit, common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.ErrorLogRawRequestBodyLimit, common.OptionMap = previousLimit, previousMap })

	for _, value := range []string{"0", "1000", "5000", "1000000"} {
		assert.NoError(t, validateOptionValue("ErrorLogRawRequestBodyLimit", value), value)
	}
	for _, value := range []string{"-1", "1000001", "abc", ""} {
		assert.Error(t, validateOptionValue("ErrorLogRawRequestBodyLimit", value), value)
	}

	require.NoError(t, updateOptionMap("ErrorLogRawRequestBodyLimit", "5000"))
	assert.Equal(t, 5000, common.ErrorLogRawRequestBodyLimit)
}

// 费用过滤：所有类型 + 为 0 → 消费为 0 的日志和错误日志；指定类型时只在该类型内过滤。
func TestLogQuotaFilter(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useRetryVisibilityLogDB(t, dialect)
			const userId = 60
			rows := []Log{
				{UserId: userId, Type: LogTypeConsume, Quota: 0, CreatedAt: 100, RequestId: "r1", Content: "consume-free"},
				{UserId: userId, Type: LogTypeConsume, Quota: 1500, CreatedAt: 101, RequestId: "r2", Content: "consume-paid"},
				{UserId: userId, Type: LogTypeError, Quota: 0, CreatedAt: 102, RequestId: "r3", Content: "error"},
				{UserId: userId, Type: LogTypeTopup, Quota: 500000, CreatedAt: 103, Content: "topup"},
				{UserId: userId, Type: LogTypeSystem, Quota: 0, CreatedAt: 104, Content: "system"},
			}
			for i := range rows {
				require.NoError(t, LOG_DB.Create(&rows[i]).Error)
			}
			contents := func(logs []*Log) []string {
				result := make([]string, 0, len(logs))
				for _, log := range logs {
					result = append(result, log.Content)
				}
				return result
			}
			for _, tc := range []struct {
				logType int
				filter  string
				want    []string
			}{
				{LogTypeUnknown, LogZeroFilterZero, []string{"error", "consume-free"}},
				{LogTypeUnknown, LogZeroFilterNonZero, []string{"consume-paid"}},
				{LogTypeConsume, LogZeroFilterZero, []string{"consume-free"}},
				{LogTypeConsume, LogZeroFilterNonZero, []string{"consume-paid"}},
				{LogTypeError, LogZeroFilterZero, []string{"error"}},
				{LogTypeUnknown, "", []string{"system", "topup", "error", "consume-paid", "consume-free"}},
			} {
				userLogs, total, err := GetUserLogs(userId, tc.logType, 0, 0, "", "", 0, 50, "", "", "", LogSearchFilter{Quota: tc.filter}, false)
				require.NoError(t, err)
				assert.Equal(t, tc.want, contents(userLogs), "user type=%d filter=%q", tc.logType, tc.filter)
				assert.EqualValues(t, len(tc.want), total)

				adminLogs, total, err := GetAllLogs(tc.logType, 0, 0, "", "", "", 0, 50, 0, "", "", "", LogSearchFilter{Quota: tc.filter})
				require.NoError(t, err)
				assert.Equal(t, tc.want, contents(adminLogs), "admin type=%d filter=%q", tc.logType, tc.filter)
				assert.EqualValues(t, len(tc.want), total)
			}
		})
	}
}

func TestLogSearchFilterByIPUserAgentAndOutput(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			useRetryVisibilityLogDB(t, dialect)
			const userId = 61
			ua := func(value string) string { return `{"admin_info":{"user_agent":"` + value + `"},"model":"curl-model"}` }
			rows := []Log{
				{UserId: userId, Username: "u", Type: LogTypeConsume, CompletionTokens: 5, CreatedAt: 100, RequestId: "r1", Content: "claude", Ip: "1.2.3.4", Other: ua("claude-cli/2.1 (external)")},
				{UserId: userId, Username: "u", Type: LogTypeConsume, CompletionTokens: 0, CreatedAt: 101, RequestId: "r2", Content: "curl", Ip: "1.2.3.40", Other: ua("curl/8_7 100% ext")},
				{UserId: userId, Username: "u", Type: LogTypeError, CreatedAt: 102, RequestId: "r3", Content: "error", Ip: "1.2.3.4", Other: ""},
				{UserId: userId, Username: "u", Type: LogTypeConsume, CompletionTokens: 9, CreatedAt: 103, RequestId: "r4", Content: "no-ua", Other: `{"model":"claude-cli"}`},
				{UserId: userId, Username: "u", Type: LogTypeTopup, CreatedAt: 104, Content: "topup", Other: "not json"},
			}
			for i := range rows {
				require.NoError(t, LOG_DB.Create(&rows[i]).Error)
			}
			contents := func(logs []*Log) []string {
				result := make([]string, 0, len(logs))
				for _, log := range logs {
					result = append(result, log.Content)
				}
				return result
			}
			for _, tc := range []struct {
				name   string
				filter LogSearchFilter
				want   []string
			}{
				{"IP matches exactly, not by prefix", LogSearchFilter{IP: " 1.2.3.4 "}, []string{"error", "claude"}},
				{"IP takes no wildcard", LogSearchFilter{IP: "1.2.3.%"}, []string{}},
				{"UA matches a part in any case", LogSearchFilter{UserAgent: "CLAUDE-cli"}, []string{"claude"}},
				{"UA ignores other metadata", LogSearchFilter{UserAgent: "curl-model"}, []string{}},
				{"UA wildcards are literal", LogSearchFilter{UserAgent: "8_7 100%"}, []string{"curl"}},
				{"UA underscore is not a wildcard", LogSearchFilter{UserAgent: "claude_cli"}, []string{}},
				{"zero output covers consume and error", LogSearchFilter{Output: LogZeroFilterZero}, []string{"error", "curl"}},
				{"non-zero output", LogSearchFilter{Output: LogZeroFilterNonZero}, []string{"no-ua", "claude"}},
				{"filters combine", LogSearchFilter{IP: "1.2.3.4", UserAgent: "claude", Output: LogZeroFilterNonZero}, []string{"claude"}},
			} {
				userLogs, total, err := GetUserLogs(userId, LogTypeUnknown, 1, 200, "", "", 0, 50, "", "", "", tc.filter, false)
				require.NoError(t, err, tc.name)
				assert.Equal(t, tc.want, contents(userLogs), "user: "+tc.name)
				assert.EqualValues(t, len(tc.want), total, tc.name)

				adminLogs, total, err := GetAllLogs(LogTypeUnknown, 1, 200, "", "", "", 0, 50, 0, "", "", "", tc.filter)
				require.NoError(t, err, tc.name)
				assert.Equal(t, tc.want, contents(adminLogs), "admin: "+tc.name)
				assert.EqualValues(t, len(tc.want), total, tc.name)

				count, err := CountUserLogs(userId, LogTypeUnknown, 1, 200, "", "", "", "", "", tc.filter, false)
				require.NoError(t, err, tc.name)
				assert.EqualValues(t, len(tc.want), count, "export: "+tc.name)
			}

			// Paging keeps the full total.
			page, total, err := GetAllLogs(LogTypeUnknown, 1, 200, "", "", "", 1, 1, 0, "", "", "", LogSearchFilter{UserAgent: "cl"})
			require.NoError(t, err)
			assert.EqualValues(t, 1, total)
			assert.Empty(t, page)
			page, total, err = GetAllLogs(LogTypeUnknown, 1, 200, "", "", "", 1, 1, 0, "", "", "", LogSearchFilter{UserAgent: "ext"})
			require.NoError(t, err)
			assert.EqualValues(t, 2, total)
			assert.Equal(t, []string{"claude"}, contents(page))
		})
	}
}

// A User-Agent search has no index to use, so its time range is bounded.
func TestUserAgentSearchRangeLimit(t *testing.T) {
	useRetryVisibilityLogDB(t, "sqlite")
	const day, start = int64(86400), int64(1_700_000_000)
	admin := func(end int64, username string, filter LogSearchFilter) error {
		_, _, err := GetAllLogs(LogTypeUnknown, start, end, "", username, "", 0, 10, 0, "", "", "", filter)
		return err
	}
	ua := LogSearchFilter{UserAgent: "curl"}
	assert.NoError(t, admin(start+day+3600, "", ua), "today's default range ends one hour ahead")
	assert.Error(t, admin(start+2*day, "", ua))
	assert.NoError(t, admin(start+7*day, "alice", ua))
	assert.Error(t, admin(start+7*day, "%ali%", ua), "a fuzzy username does not narrow the scan")
	assert.NoError(t, admin(start+7*day, "", LogSearchFilter{UserAgent: "curl", IP: "1.1.1.1"}))
	assert.Error(t, admin(start+9*day, "alice", ua))
	assert.Error(t, admin(0, "alice", ua), "an open range is unbounded")
	assert.Error(t, admin(start+day, "", LogSearchFilter{UserAgent: "c"}), "one character matches almost everything")
	assert.NoError(t, admin(start+90*day, "", LogSearchFilter{IP: "1.1.1.1"}), "IP is indexed")

	_, _, err := GetUserLogs(1, LogTypeUnknown, start, start+7*day, "", "", 0, 10, "", "", "", ua, true)
	assert.NoError(t, err)
	_, _, err = GetUserLogs(1, LogTypeUnknown, start, start+9*day, "", "", 0, 10, "", "", "", ua, true)
	assert.Error(t, err)
}
