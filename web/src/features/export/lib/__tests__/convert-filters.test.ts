import { describe, expect, test } from 'vitest'

import type { CommonLogFilters } from '@/features/usage-logs/types'

import { convertToExportFilters } from '../convert-filters'

function makeFilters(
  overrides: Partial<CommonLogFilters> = {}
): CommonLogFilters {
  return {
    startTime: new Date('2026-12-01T00:00:00Z'),
    endTime: new Date('2026-12-02T12:00:00Z'),
    ...overrides,
  } as CommonLogFilters
}

describe('convertToExportFilters', () => {
  test('把时间转成秒级时间戳，其余筛选字段逐项透传', () => {
    const result = convertToExportFilters(
      makeFilters({
        model: 'gpt-4o',
        token: 'tk1',
        group: 'vip',
        requestId: 'req-1',
        upstreamRequestId: 'up-1',
        quota: 'zero',
        output: 'nonzero',
        ip: '1.2.3.4',
        userAgent: 'curl',
      }),
      '2'
    )

    expect(result).toEqual({
      log_type: 2,
      start_timestamp: Math.floor(
        new Date('2026-12-01T00:00:00Z').getTime() / 1000
      ),
      end_timestamp: Math.floor(
        new Date('2026-12-02T12:00:00Z').getTime() / 1000
      ),
      model_name: 'gpt-4o',
      token_name: 'tk1',
      group: 'vip',
      request_id: 'req-1',
      upstream_request_id: 'up-1',
      quota_filter: 'zero',
      output_filter: 'nonzero',
      ip: '1.2.3.4',
      user_agent: 'curl',
    })
  })

  test('「全部类型」的 0 原样传给后端作为哨兵值', () => {
    expect(convertToExportFilters(makeFilters(), '0').log_type).toBe(0)
  })

  test('缺少时间时传 0，由后端判定为必填错误', () => {
    const result = convertToExportFilters({} as CommonLogFilters, '0')
    expect(result.start_timestamp).toBe(0)
    expect(result.end_timestamp).toBe(0)
  })

  test('未填写的筛选项保持 undefined，不带空字符串条件', () => {
    const result = convertToExportFilters(makeFilters(), '0')
    expect(result.model_name).toBeUndefined()
    expect(result.token_name).toBeUndefined()
    expect(result.group).toBeUndefined()
    expect(result.quota_filter).toBeUndefined()
  })
})
