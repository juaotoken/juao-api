export const EXPORT_STATUS = {
  PENDING: 'pending',
  RUNNING: 'running',
  SUCCESS: 'success',
  FAILED: 'failed',
  EXPIRED: 'expired',
} as const

export type ExportStatus = (typeof EXPORT_STATUS)[keyof typeof EXPORT_STATUS]

export const EXPORT_STATUS_LABEL_KEY: Record<ExportStatus, string> = {
  [EXPORT_STATUS.PENDING]: 'Export pending',
  [EXPORT_STATUS.RUNNING]: 'Exporting',
  [EXPORT_STATUS.SUCCESS]: 'Completed',
  [EXPORT_STATUS.FAILED]: 'Failed',
  [EXPORT_STATUS.EXPIRED]: 'Expired',
}

export const EXPORT_TYPE = {
  USAGE_LOGS: 'usage_logs',
} as const

export const EXPORT_TYPE_LABEL_KEY: Record<string, string> = {
  [EXPORT_TYPE.USAGE_LOGS]: 'Usage Logs',
}

export const PAGE_SIZE = 20
export const POLLING_INTERVAL_MS = 3000
export const STALE_TIME_MS = 2000

// 「全部状态」的哨兵值；不会作为 status 查询参数发给后端。
export const STATUS_FILTER_ALL = 'all'

export const STATUS_FILTER_OPTIONS: { value: ExportStatus; labelKey: string }[] =
  Object.values(EXPORT_STATUS).map((status) => ({
    value: status,
    labelKey: EXPORT_STATUS_LABEL_KEY[status],
  }))

// 导出仅支持近 90 天（约一个月）的数据，与后端 logExportRecentDaysLimit 一致。
export const EXPORT_RECENT_DAYS_LIMIT = 90
// 单次导出最大时间跨度，与后端 logExportMaxDaysSpan 一致。
export const EXPORT_MAX_DAYS_SPAN = 31
