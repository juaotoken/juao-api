package model

import (
	"os"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 输入一律折算为「含缓存读写的总输入」：OpenAI 口径的 prompt_tokens 已包含缓存，
// Claude 口径（claude / usage_semantic=anthropic）的 input_tokens 不含缓存读写。
func TestLogTokenBreakdownNormalizesInputAcrossProviders(t *testing.T) {
	cases := []struct {
		name                       string
		prompt, completion         int
		other                      string
		input, output, read, write int64
	}{
		{"openai prompt already includes cached tokens", 100, 20, `{"cache_tokens":60}`, 100, 20, 60, 0},
		{"claude adds cache reads and writes", 10, 5, `{"claude":true,"cache_tokens":80,"cache_creation_tokens":30}`, 120, 5, 80, 30},
		{"anthropic semantic flag", 10, 5, `{"usage_semantic":"anthropic","cache_tokens":4}`, 14, 5, 4, 0},
		{"no other", 7, 3, ``, 7, 3, 0, 0},
	}
	for _, tc := range cases {
		input, output, read, write := LogTokenBreakdown(tc.prompt, tc.completion, tc.other)
		assert.Equal(t, []int64{tc.input, tc.output, tc.read, tc.write}, []int64{input, output, read, write}, tc.name)
	}
}

// 消费日志写入 quota_data 时带上输入/输出/缓存明细，跨批次累加。
func TestQuotaDataCarriesTokenBreakdown(t *testing.T) {
	truncateTables(t)
	previous := CacheQuotaData
	CacheQuotaData = make(map[string]*QuotaData)
	t.Cleanup(func() { CacheQuotaData = previous })

	params := QuotaDataLogParams{UserID: 1, Username: "u", ModelName: "m", CreatedAt: 7200, Quota: 10, TokenUsed: 120,
		InputTokens: 100, OutputTokens: 20, CacheReadTokens: 60, CacheWriteTokens: 5}
	LogQuotaData(params)
	LogQuotaData(params)
	SaveQuotaDataCache()
	LogQuotaData(params)
	SaveQuotaDataCache()

	var row QuotaData
	require.NoError(t, DB.Table("quota_data").Where("user_id = ?", 1).First(&row).Error)
	assert.Equal(t, 3, row.Count)
	assert.Equal(t, []int{300, 60, 180, 15, 360}, []int{row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheWriteTokens, row.TokenUsed})
}

// quota_data 升级：在旧表结构（无明细列）上迁移两次，旧数据保留、新列为 0、第二次无变化。
// 默认 SQLite；TEST_QUOTA_DATA_DIALECT=mysql|postgres 配合 TEST_MYSQL_DSN / TEST_POSTGRES_DSN。
func TestQuotaDataBreakdownColumnsMigrateOverOldTable(t *testing.T) {
	var driver gorm.Dialector
	switch os.Getenv("TEST_QUOTA_DATA_DIALECT") {
	case "", "sqlite":
		driver = sqlite.Open(t.TempDir() + "/qd.db")
	case "mysql":
		driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
	case "postgres":
		driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Migrator().DropTable("quota_data"))
	t.Cleanup(func() { _ = db.Migrator().DropTable("quota_data") })

	type legacyQuotaData struct {
		Id        int
		UserID    int    `gorm:"index"`
		Username  string `gorm:"index:idx_qdt_model_user_name,priority:2;size:64;default:''"`
		ModelName string `gorm:"index:idx_qdt_model_user_name,priority:1;size:64;default:''"`
		CreatedAt int64  `gorm:"bigint;index:idx_qdt_created_at,priority:2"`
		TokenUsed int    `gorm:"default:0"`
		Count     int    `gorm:"default:0"`
		Quota     int    `gorm:"default:0"`
	}
	require.NoError(t, db.Table("quota_data").AutoMigrate(&legacyQuotaData{}))
	require.NoError(t, db.Table("quota_data").Create(&legacyQuotaData{UserID: 5, Username: "old", ModelName: "m", CreatedAt: 3600, TokenUsed: 42, Count: 3, Quota: 99}).Error)

	require.NoError(t, db.AutoMigrate(&QuotaData{}))
	require.NoError(t, db.AutoMigrate(&QuotaData{}), "second migration is a no-op")

	var row QuotaData
	require.NoError(t, db.Table("quota_data").Where("user_id = ?", 5).First(&row).Error)
	assert.Equal(t, []int{42, 3, 99, 0, 0, 0, 0}, []int{row.TokenUsed, row.Count, row.Quota, row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheWriteTokens})
	require.NoError(t, db.Table("quota_data").Where("user_id = ?", 5).Updates(map[string]any{"input_tokens": gorm.Expr("input_tokens + ?", 7)}).Error)
	require.NoError(t, db.Table("quota_data").Where("user_id = ?", 5).First(&row).Error)
	assert.Equal(t, 7, row.InputTokens)
}
