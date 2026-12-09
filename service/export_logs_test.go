package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 导出是用户可见的长期任务：进度必须真实反映已导出行数占比，
// CSV 内容必须与筛选结果逐行一致，且分页必须按 id 走 keyset
// （不能深 offset，否则大用户导出会把生产库拖死）。
func TestWriteLogsCSVStreamsAllBatchesWithRealProgress(t *testing.T) {
	// 两整批 + 半批：验证翻页游标、进度百分比和 CSV 行数。
	const total = 2*logExportBatchSize + 3
	var cursors []model.LogExportCursor
	fetch := func(cursor model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error) {
		cursors = append(cursors, cursor)
		remaining := int64(total) - int64(len(cursors)-1)*logExportBatchSize
		n := int(min(remaining, logExportBatchSize))
		if n <= 0 {
			return nil, cursor, nil
		}
		logs := make([]*model.Log, 0, n)
		nextID := cursor.AfterID
		if nextID == 0 {
			nextID = int64(total) + 1
		}
		for i := 0; i < n; i++ {
			nextID--
			logs = append(logs, &model.Log{
				Id:        int(nextID),
				CreatedAt: 1_800_000_000,
				Type:      model.LogTypeConsume,
				Username:  "u1",
				ModelName: "gpt",
				Quota:     500000,
			})
		}
		return logs, model.LogExportCursor{AfterID: int64(logs[len(logs)-1].Id)}, nil
	}
	var progress []int

	var buf bytes.Buffer
	rows, err := writeLogsCSV(context.Background(), total, fetch, &buf, func(p int) {
		progress = append(progress, p)
	})
	require.NoError(t, err)
	assert.Equal(t, int64(total), rows)

	// 第一次不带游标，之后必须用上一批最后一条的 id 作为游标（keyset），
	// 而不是累加 offset。
	require.Len(t, cursors, 3)
	assert.Zero(t, cursors[0].AfterID)
	assert.Equal(t, int64(total-logExportBatchSize+1), cursors[1].AfterID)
	assert.Equal(t, int64(total-2*logExportBatchSize+1), cursors[2].AfterID)

	// 进度必须与已导出行数成比例，且封顶 90（最后 10 留给上传）。
	// 分母是 2003：1000 → 44%，2000 → 89%，2003 → 90%。
	require.Equal(t, []int{44, 89, 90}, progress)

	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, total+1) // header + rows
	// Excel 靠 UTF-8 BOM 才能正确识别中文表头。
	require.True(t, strings.HasPrefix(buf.String(), "\xEF\xBB\xBF"))
	assert.Equal(t, logExportCSVHeader[1:], records[0][1:])
	assert.Equal(t, "消费", records[1][4])
	assert.Equal(t, "1.0000", records[1][9]) // 500000 quota = 1 元
}

func TestLogExportRowFormatsEachColumn(t *testing.T) {
	log := &model.Log{
		Id:                42,
		CreatedAt:         1_800_000_000,
		Type:              model.LogTypeError,
		Username:          "u1",
		TokenName:         "t1",
		ModelName:         "gpt",
		Group:             "vip",
		Quota:             250000,
		PromptTokens:      10,
		CompletionTokens:  20,
		UseTime:           3,
		IsStream:          true,
		Ip:                "1.2.3.4",
		RequestId:         "req",
		UpstreamRequestId: "up",
		Content:           "boom",
	}
	assert.Equal(t, []string{
		"42", "1800000000", "2027-01-15 16:00:00", "5", "错误", "u1", "t1", "gpt",
		"vip", "0.5000", "10", "20", "3", "true", "1.2.3.4", "req", "up", "boom",
	}, logExportRow(log))
}

// 下载链接有效期是用户可见承诺，钉住为 60 分钟，避免被无意改短。
func TestLogExportDownloadTTLIsOneHour(t *testing.T) {
	assert.Equal(t, 60*time.Minute, LogExportDownloadTTL())
}

func TestWriteLogsCSVStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := writeLogsCSV(ctx, 10, func(model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error) {
		return []*model.Log{{Id: 1}}, model.LogExportCursor{}, nil
	}, &bytes.Buffer{}, func(int) {})
	assert.Error(t, err)
}

func TestWriteLogsCSVPropagatesQueryError(t *testing.T) {
	_, err := writeLogsCSV(context.Background(), 10, func(model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error) {
		return nil, model.LogExportCursor{}, errors.New("db down")
	}, &bytes.Buffer{}, func(int) {})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "db down")
}

func TestWriteLogsCSVEmptyResultStillWritesHeader(t *testing.T) {
	var buf bytes.Buffer
	rows, err := writeLogsCSV(context.Background(), 0, func(model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error) {
		return nil, model.LogExportCursor{}, nil
	}, &buf, func(int) {})
	require.NoError(t, err)
	assert.Zero(t, rows)
	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, logExportCSVHeader[1:], records[0][1:])
}

func TestValidateLogExportFilters(t *testing.T) {
	now := int64(1_800_000_000)
	const day = int64(86400)

	valid := LogExportFilters{StartTimestamp: now - 10*day, EndTimestamp: now}
	require.NoError(t, validateLogExportFilters(valid, now))

	cases := []struct {
		name    string
		filters LogExportFilters
		want    string
	}{
		{"缺开始时间", LogExportFilters{EndTimestamp: now}, "start_timestamp"},
		{"缺结束时间", LogExportFilters{StartTimestamp: now - day}, "end_timestamp"},
		{"区间倒置", LogExportFilters{StartTimestamp: now, EndTimestamp: now - day}, "end_timestamp"},
		{"跨度超 31 天", LogExportFilters{StartTimestamp: now - 32*day, EndTimestamp: now}, "31"},
		{"早于 90 天", LogExportFilters{StartTimestamp: now - 91*day, EndTimestamp: now - 80*day}, "90"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateLogExportFilters(tc.filters, now)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	// 正好 31 天、正好卡在 90 天边界都允许。
	require.NoError(t, validateLogExportFilters(LogExportFilters{StartTimestamp: now - 31*day, EndTimestamp: now}, now))
	require.NoError(t, validateLogExportFilters(LogExportFilters{StartTimestamp: now - 90*day, EndTimestamp: now - 89*day}, now))
}
