package model

import (
	"strings"

	"gorm.io/gorm"
)

// 「费用」与「输出 token」过滤的取值。
const (
	LogZeroFilterZero    = "zero"
	LogZeroFilterNonZero = "nonzero"
)

// LogSearchFilter holds the usage-log filters beyond the basic columns.
type LogSearchFilter struct {
	Quota  string // LogZeroFilter*：费用是否为 0
	Output string // LogZeroFilter*：输出 token 是否为 0
	IP     string // 客户端 IP，精确匹配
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

func applyLogSearchFilter(tx *gorm.DB, logType int, filter LogSearchFilter) *gorm.DB {
	tx = applyLogZeroFilter(tx, logType, "logs.quota", filter.Quota)
	tx = applyLogZeroFilter(tx, logType, "logs.completion_tokens", filter.Output)
	if ip := strings.TrimSpace(filter.IP); ip != "" {
		tx = tx.Where("logs.ip = ?", ip)
	}
	return tx
}
