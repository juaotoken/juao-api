package model

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// LogCacheTokens reads the cache usage recorded in a log's `other` JSON.
//
//   - read:  cache_tokens (input tokens served from the cache)
//   - write: cache_write_tokens when recorded; older rows only carry
//     cache_creation_tokens and/or the Claude 5m/1h split, so the larger of
//     the total and the split sum is used, matching how cache_write_tokens is
//     derived when it is written.
//
// Malformed or empty JSON yields zeros.
func LogCacheTokens(other string) (read int64, write int64) {
	if other == "" {
		return 0, 0
	}
	var values struct {
		CacheTokens      *float64 `json:"cache_tokens"`
		CacheWriteTokens *float64 `json:"cache_write_tokens"`
		CacheCreation    *float64 `json:"cache_creation_tokens"`
		CacheCreation5m  *float64 `json:"cache_creation_tokens_5m"`
		CacheCreation1h  *float64 `json:"cache_creation_tokens_1h"`
	}
	if err := common.UnmarshalJsonStr(other, &values); err != nil {
		return 0, 0
	}
	number := func(value *float64) int64 {
		if value == nil {
			return 0
		}
		return int64(*value)
	}
	read = number(values.CacheTokens)
	if values.CacheWriteTokens != nil {
		return read, number(values.CacheWriteTokens)
	}
	return read, max(number(values.CacheCreation), number(values.CacheCreation5m)+number(values.CacheCreation1h))
}

// LogTokenBreakdown splits a consume log's tokens for usage summaries.
// input is the total input including cache reads and writes, so the cache
// hit rate is read / input: OpenAI-style prompt_tokens already count cached
// tokens, while Claude-style input_tokens (other.claude or
// usage_semantic=anthropic) exclude them.
func LogTokenBreakdown(promptTokens int, completionTokens int, other string) (input, output, read, write int64) {
	read, write = LogCacheTokens(other)
	input, output = int64(promptTokens), int64(completionTokens)
	if other == "" {
		return input, output, read, write
	}
	var semantic struct {
		Claude        bool   `json:"claude"`
		UsageSemantic string `json:"usage_semantic"`
	}
	if common.UnmarshalJsonStr(other, &semantic) == nil && (semantic.Claude || semantic.UsageSemantic == "anthropic") {
		input += read + write
	}
	return input, output, read, write
}

// logOtherIntExpr extracts an integer key from logs.other in SQL, yielding 0
// when the key is missing or the column is not a JSON object. Each dialect
// needs its own JSON function; none of them may raise on malformed text,
// since a single bad row would otherwise fail the whole report.
func logOtherIntExpr(key string) string {
	switch {
	case common.UsingLogDatabase(common.DatabaseTypeMySQL):
		return fmt.Sprintf("(CASE WHEN JSON_VALID(logs.other) THEN COALESCE(CAST(JSON_EXTRACT(logs.other, '$.%s') AS SIGNED), 0) ELSE 0 END)", key)
	case common.UsingLogDatabase(common.DatabaseTypePostgreSQL):
		// PostgreSQL before 16 has no JSON validity test; rows are written by
		// this program as JSON objects, so a leading brace is the guard.
		return fmt.Sprintf("(CASE WHEN logs.other LIKE '{%%' THEN COALESCE(CAST(CAST(logs.other AS json)->>'%s' AS numeric), 0) ELSE 0 END)", key)
	case common.UsingLogDatabase(common.DatabaseTypeClickHouse):
		return fmt.Sprintf("JSONExtractInt(logs.other, '%s')", key)
	default:
		return fmt.Sprintf("(CASE WHEN json_valid(logs.other) THEN COALESCE(CAST(json_extract(logs.other, '$.%s') AS INTEGER), 0) ELSE 0 END)", key)
	}
}

// logOtherHasKeyExpr is 1 when logs.other carries key, else 0. The validity
// test sits in a CASE because AND does not guarantee short-circuiting, and the
// JSON functions raise on malformed text. (PostgreSQL's jsonb `?` operator is
// avoided: GORM would read it as a bind placeholder.)
func logOtherHasKeyExpr(key string) string {
	switch {
	case common.UsingLogDatabase(common.DatabaseTypeMySQL):
		return fmt.Sprintf("(CASE WHEN JSON_VALID(logs.other) THEN JSON_CONTAINS_PATH(logs.other, 'one', '$.%s') ELSE 0 END)", key)
	case common.UsingLogDatabase(common.DatabaseTypePostgreSQL):
		return fmt.Sprintf("(CASE WHEN logs.other LIKE '{%%' THEN CAST(jsonb_exists(CAST(logs.other AS jsonb), '%s') AS integer) ELSE 0 END)", key)
	case common.UsingLogDatabase(common.DatabaseTypeClickHouse):
		return fmt.Sprintf("JSONHas(logs.other, '%s')", key)
	default:
		return fmt.Sprintf("(CASE WHEN json_valid(logs.other) THEN json_type(logs.other, '$.%s') IS NOT NULL ELSE 0 END)", key)
	}
}

// logCacheWriteExpr mirrors LogCacheTokens' write rule in SQL.
func logCacheWriteExpr() string {
	greatest := "GREATEST"
	if common.UsingLogDatabase(common.DatabaseTypeSQLite) {
		greatest = "MAX" // SQLite's two-argument scalar max
	} else if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		greatest = "greatest"
	}
	legacy := fmt.Sprintf("%s(%s, %s + %s)", greatest,
		logOtherIntExpr("cache_creation_tokens"),
		logOtherIntExpr("cache_creation_tokens_5m"),
		logOtherIntExpr("cache_creation_tokens_1h"))
	return fmt.Sprintf("(CASE WHEN %s = 1 THEN %s ELSE %s END)",
		logOtherHasKeyExpr("cache_write_tokens"), logOtherIntExpr("cache_write_tokens"), legacy)
}

// UsageReportDimension is a group-by column of the usage report.
type UsageReportDimension string

const (
	UsageReportByModel     UsageReportDimension = "model"
	UsageReportByTokenName UsageReportDimension = "token_name"
	UsageReportByGroup     UsageReportDimension = "group"
)

// UsageReportQuery selects and buckets one user's logs. Times are unix
// seconds, both inclusive. Buckets start at BucketWidth multiples counted from
// BucketOffset seconds east of UTC, so 1d buckets begin at local midnight.
type UsageReportQuery struct {
	UserID       int
	LogType      int
	Start        int64
	End          int64
	BucketWidth  int64
	BucketOffset int64
	Dimensions   []UsageReportDimension
}

// UsageReportRow is the aggregate of one bucket and dimension combination;
// dimension fields not grouped on are empty.
type UsageReportRow struct {
	BucketStart      int64  `gorm:"column:bucket_start"`
	ModelName        string `gorm:"column:model_name"`
	TokenName        string `gorm:"column:token_name"`
	Group            string `gorm:"column:log_group"`
	Requests         int64  `gorm:"column:requests"`
	InputTokens      int64  `gorm:"column:input_tokens"`
	OutputTokens     int64  `gorm:"column:output_tokens"`
	CacheReadTokens  int64  `gorm:"column:cache_read_tokens"`
	CacheWriteTokens int64  `gorm:"column:cache_write_tokens"`
	Quota            int64  `gorm:"column:quota"`
}

// AggregateUserLogs sums a user's logs per time bucket and dimension, in SQL,
// with the same visibility rules as the user's usage-logs page.
func AggregateUserLogs(query UsageReportQuery) ([]UsageReportRow, error) {
	if query.BucketWidth <= 0 {
		return nil, fmt.Errorf("invalid bucket width %d", query.BucketWidth)
	}
	tx, err := applyUserLogConditions(LOG_DB, query.UserID, query.LogType, query.Start, query.End,
		"", "", "", "", "", LogSearchFilter{}, true)
	if err != nil {
		return nil, err
	}
	bucket := fmt.Sprintf("(logs.created_at - ((logs.created_at + %d) %% %d))", query.BucketOffset, query.BucketWidth)
	selects := []string{bucket + " AS bucket_start"}
	groups := []string{bucket}
	for _, dimension := range query.Dimensions {
		var column, alias string
		switch dimension {
		case UsageReportByModel:
			column, alias = "logs.model_name", "model_name"
		case UsageReportByTokenName:
			column, alias = "logs.token_name", "token_name"
		case UsageReportByGroup:
			column, alias = "logs."+logGroupCol, "log_group"
		default:
			return nil, fmt.Errorf("invalid dimension %q", dimension)
		}
		selects = append(selects, column+" AS "+alias)
		groups = append(groups, column)
	}
	selects = append(selects,
		"COUNT(*) AS requests",
		"COALESCE(SUM(logs.prompt_tokens), 0) AS input_tokens",
		"COALESCE(SUM(logs.completion_tokens), 0) AS output_tokens",
		"COALESCE(SUM("+logOtherIntExpr("cache_tokens")+"), 0) AS cache_read_tokens",
		"COALESCE(SUM("+logCacheWriteExpr()+"), 0) AS cache_write_tokens",
		"COALESCE(SUM(logs.quota), 0) AS quota",
	)
	var rows []UsageReportRow
	err = tx.Model(&Log{}).
		Select(strings.Join(selects, ", ")).
		Group(strings.Join(groups, ", ")).
		Order(strings.Join(groups, ", ")).
		Scan(&rows).Error
	if err != nil {
		common.SysError("failed to aggregate user logs: " + err.Error())
		return nil, fmt.Errorf("查询用量失败")
	}
	return rows, nil
}
