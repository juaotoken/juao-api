package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"io"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 大用户（千万行级）导出的体积与下载速度靠 gzip：文本日志约 3.5 倍压缩。
// 这里钉住「产出是合法 gzip 流，解压后是带 BOM 的完整 CSV」。
func TestWriteGzipLogsCSVProducesDecompressibleArchive(t *testing.T) {
	const total = 5
	fetch := func(cursor model.LogExportCursor) ([]*model.Log, model.LogExportCursor, error) {
		if cursor.AfterID != 0 {
			return nil, cursor, nil
		}
		logs := make([]*model.Log, 0, total)
		for id := total; id >= 1; id-- {
			logs = append(logs, &model.Log{
				Id:        id,
				CreatedAt: 1_800_000_000,
				Type:      model.LogTypeConsume,
				Username:  "u1",
				ModelName: "gpt",
				Quota:     500000,
			})
		}
		return logs, model.LogExportCursor{AfterID: int64(logs[len(logs)-1].Id)}, nil
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	rows, err := writeLogsCSV(context.Background(), total, fetch, gz, nil)
	require.NoError(t, err)
	require.NoError(t, gz.Close())
	assert.Equal(t, int64(total), rows)

	reader, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	plain, err := io.ReadAll(reader)
	require.NoError(t, err)

	require.True(t, strings.HasPrefix(string(plain), "\xEF\xBB\xBF"))
	records, err := csv.NewReader(bytes.NewReader(plain)).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, total+1)
	assert.Equal(t, "5", records[1][0])
	assert.Equal(t, "1", records[total][0])
}
