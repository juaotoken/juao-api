package model

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// 「费用」与「输出 token」过滤的取值。
const (
	LogZeroFilterZero    = "zero"
	LogZeroFilterNonZero = "nonzero"
)

// LogSearchFilter holds the usage-log filters beyond the basic columns.
type LogSearchFilter struct {
	Quota     string // LogZeroFilter*：费用是否为 0
	Output    string // LogZeroFilter*：输出 token 是否为 0
	IP        string // 客户端 IP，精确匹配
	UserAgent string // 客户端 User-Agent，不区分大小写的包含匹配
}

const (
	logUserAgentMinRunes = 2
	// A User-Agent search reads every row of its time range: it lives inside
	// the other JSON and no index can serve a contains match. On production a
	// full day (1.2M rows) takes about 20 seconds, so the range is bounded.
	// The extra hour covers the page's default range, today until one hour
	// from now.
	logUserAgentRangeSlack     = int64(3600)
	logUserAgentMaxDays        = 1
	logUserAgentMaxDaysPerUser = 7
)

// scansRows reports whether the search has to read every row of its range, so
// callers should fetch the total and the page in one pass.
func (f LogSearchFilter) scansRows() bool {
	return strings.TrimSpace(f.UserAgent) != "" && !common.UsingLogDatabase(common.DatabaseTypeClickHouse)
}

// validateUserAgentSearchRange bounds the rows a User-Agent search reads.
// narrowed means the search is limited to one user or one IP.
func validateUserAgentSearchRange(filter LogSearchFilter, start int64, end int64, narrowed bool) error {
	if strings.TrimSpace(filter.UserAgent) == "" {
		return nil
	}
	days := int64(logUserAgentMaxDays)
	hint := "；填写完整用户名或 IP 后可查 " + fmt.Sprint(logUserAgentMaxDaysPerUser) + " 天"
	if narrowed {
		days, hint = logUserAgentMaxDaysPerUser, ""
	}
	if start <= 0 || end <= 0 || end-start > days*86400+logUserAgentRangeSlack {
		return fmt.Errorf("按 UA 搜索时，时间范围不能超过 %d 天%s", days, hint)
	}
	return nil
}

// applyLogZeroFilter 按某个数值列是否为 0 过滤日志。费用与输出 token 只对消费与错误
// 日志有意义：未指定日志类型时同时限定为这两类（错误日志两者恒为 0，选「为 0」时会
// 一并列出）；指定了类型时只在该类型内过滤。其他取值视为不过滤。
func applyLogZeroFilter(tx *gorm.DB, logType int, column string, value string) *gorm.DB {
	switch value {
	case LogZeroFilterZero:
		tx = tx.Where(column+" = ?", 0)
	case LogZeroFilterNonZero:
		tx = tx.Where(column+" <> ?", 0)
	default:
		return tx
	}
	if logType == LogTypeUnknown {
		tx = tx.Where("logs.type IN ?", []int{LogTypeConsume, LogTypeError})
	}
	return tx
}

func applyLogSearchFilter(tx *gorm.DB, logType int, filter LogSearchFilter) (*gorm.DB, error) {
	tx = applyLogZeroFilter(tx, logType, "logs.quota", filter.Quota)
	tx = applyLogZeroFilter(tx, logType, "logs.completion_tokens", filter.Output)
	if ip := strings.TrimSpace(filter.IP); ip != "" {
		tx = tx.Where("logs.ip = ?", ip)
	}
	userAgent := strings.TrimSpace(filter.UserAgent)
	if userAgent == "" {
		return tx, nil
	}
	if utf8.RuneCountInString(userAgent) < logUserAgentMinRunes {
		return nil, fmt.Errorf("按 UA 搜索时，关键词至少 %d 个字符", logUserAgentMinRunes)
	}
	return applyLogUserAgentFilter(tx, userAgent), nil
}

// applyLogUserAgentFilter matches admin_info.user_agent inside the other JSON,
// where the User-Agent of every existing log is stored. Rows whose other is
// empty or not JSON never match and never fail the query.
func applyLogUserAgentFilter(tx *gorm.DB, userAgent string) *gorm.DB {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return tx.Where("positionCaseInsensitiveUTF8(JSONExtractString(logs.other, 'admin_info', 'user_agent'), ?) > 0", userAgent)
	}
	var column string
	switch {
	case common.UsingLogDatabase(common.DatabaseTypePostgreSQL):
		// other is a text column; casting it to json would fail on bad rows.
		column = `substring(logs.other from '"user_agent":"([^"]*)"')`
	case common.UsingLogDatabase(common.DatabaseTypeMySQL):
		column = "CASE WHEN JSON_VALID(logs.other) THEN JSON_UNQUOTE(JSON_EXTRACT(logs.other, '$.admin_info.user_agent')) END"
	default:
		column = "CASE WHEN json_valid(logs.other) THEN json_extract(logs.other, '$.admin_info.user_agent') END"
	}
	pattern := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(userAgent))
	return tx.Where("LOWER("+column+") LIKE ? ESCAPE '!'", "%"+pattern+"%")
}

// findScannedLogPage reads the matching ids once and serves both the total
// (capped at logSearchCountLimit) and the requested page from them; a separate
// COUNT would read the whole range a second time.
func findScannedLogPage(tx *gorm.DB, order string, startIdx int, num int) ([]*Log, int64, error) {
	var ids []int64
	if err := tx.Model(&Log{}).Order(order).Limit(logSearchCountLimit).Pluck("logs.id", &ids).Error; err != nil {
		return nil, 0, err
	}
	logs := []*Log{}
	if startIdx < 0 || num <= 0 || startIdx >= len(ids) {
		return logs, int64(len(ids)), nil
	}
	page := ids[startIdx:min(startIdx+num, len(ids))]
	if err := LOG_DB.Where("logs.id IN ?", page).Order(order).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	return logs, int64(len(ids)), nil
}
