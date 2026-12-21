/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toIntlLocale } from '@/i18n/languages'
import { getCurrencyLabel } from '@/lib/currency'
import { formatNumber, formatQuota, quotaUnitsToDollars } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getWalletMemberUsage } from '../api'
import { usageToCsv } from '../lib/csv'
import { beijingDate, beijingDayRange, type DayRangeError } from '../lib/range'
import {
  cacheHitRate,
  hasTokenBreakdown,
  summarizeUsage,
  type UsageView,
} from '../lib/summary'
import type { WalletUsageItem } from '../types'

type Granularity = 'day' | 'month'

function rangeErrorMessage(t: TFunction, error: DayRangeError): string {
  if (error === 'end-before-start') {
    return t('End date must not be earlier than start date')
  }
  if (error === 'too-long') return t('The date range cannot exceed 366 days')
  return t('Please pick a valid start and end date')
}

function downloadCsv(filename: string, content: string) {
  const blob = new Blob([`\uFEFF${content}`], {
    type: 'text/csv;charset=utf-8',
  })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

export function UsageTab() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // Dates are Beijing calendar days, matching how the backend buckets usage.
  const [startDate, setStartDate] = useState(
    () => `${beijingDate(new Date()).slice(0, 8)}01`
  )
  const [endDate, setEndDate] = useState(() => beijingDate(new Date()))
  const [granularity, setGranularity] = useState<Granularity>('day')
  const [view, setView] = useState<UsageView>('member')

  const range = useMemo(
    () => beijingDayRange(startDate, endDate),
    [startDate, endDate]
  )
  const rangeError = 'error' in range ? range.error : null
  const start = 'error' in range ? 0 : range.start
  const end = 'error' in range ? 0 : range.end

  const query = useQuery({
    queryKey: ['wallet-members', 'usage', start, end, granularity],
    enabled: rangeError === null,
    queryFn: async () =>
      requireServerSuccess(
        await getWalletMemberUsage({ start, end, granularity })
      ).data,
  })
  const items = useMemo(() => {
    const rows = rangeError === null ? (query.data ?? []) : []
    return view === 'detail' ? rows : summarizeUsage(rows, view)
  }, [query.data, rangeError, view])
  const totalQuota = items.reduce((sum, item) => sum + item.quota, 0)

  const bucketColumn: StaticDataTableColumn<WalletUsageItem> = {
    id: 'bucket',
    header: t('Date'),
    cell: (i) => i.bucket,
  }
  const memberColumn: StaticDataTableColumn<WalletUsageItem> = {
    id: 'member',
    header: t('Account'),
    cell: (i) =>
      i.is_owner ? `${i.username} (${t('Primary account')})` : i.username,
  }
  const modelColumn: StaticDataTableColumn<WalletUsageItem> = {
    id: 'model',
    header: t('Model'),
    cell: (i) => i.model_name,
  }
  const keyColumns = {
    member: [memberColumn],
    model: [modelColumn],
    detail: [bucketColumn, memberColumn, modelColumn],
  }[view]
  const columns: StaticDataTableColumn<WalletUsageItem>[] = [
    ...keyColumns,
    {
      id: 'requests',
      header: t('Requests'),
      cell: (i) => formatNumber(i.requests, locale),
    },
    ...(
      [
        ['input', t('Input tokens'), (i) => i.input_tokens],
        ['output', t('Output tokens'), (i) => i.output_tokens],
        ['cache-read', t('Cache read tokens'), (i) => i.cache_read_tokens],
        ['cache-write', t('Cache write tokens'), (i) => i.cache_write_tokens],
      ] as const satisfies readonly [
        string,
        string,
        (i: WalletUsageItem) => number,
      ][]
    ).map(
      ([id, header, value]): StaticDataTableColumn<WalletUsageItem> => ({
        id,
        header,
        cell: (i) =>
          hasTokenBreakdown(i) ? formatNumber(value(i), locale) : '—',
      })
    ),
    {
      id: 'hit-rate',
      header: t('Cache hit rate'),
      cell: (i) => {
        const rate = cacheHitRate(i)
        return rate === null ? '—' : `${(rate * 100).toFixed(1)}%`
      },
    },
    { id: 'quota', header: t('Amount'), cell: (i) => formatQuota(i.quota) },
    {
      id: 'share',
      header: t('Share'),
      cell: (i) =>
        totalQuota > 0 ? `${((i.quota / totalQuota) * 100).toFixed(1)}%` : '-',
    },
  ]

  const renderResult = () => {
    if (rangeError !== null) return null
    if (query.isError) {
      return (
        <ErrorState
          title={t('Failed to load consumption summary')}
          onRetry={() => void query.refetch()}
        />
      )
    }
    return (
      <StaticDataTable
        columns={columns}
        data={items}
        getRowKey={(i) => `${view}-${i.bucket}-${i.user_id}-${i.model_name}`}
        empty={!query.isLoading && items.length === 0}
        emptyContent={query.isLoading ? t('Loading...') : t('No data')}
      />
    )
  }

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-end gap-3'>
        <div className='space-y-1'>
          <Label htmlFor='wallet-usage-start'>{t('Start date')}</Label>
          <Input
            id='wallet-usage-start'
            type='date'
            value={startDate}
            aria-invalid={rangeError !== null ? true : undefined}
            aria-describedby={
              rangeError !== null ? 'wallet-usage-range-error' : undefined
            }
            onChange={(event) => setStartDate(event.target.value)}
          />
        </div>
        <div className='space-y-1'>
          <Label htmlFor='wallet-usage-end'>{t('End date')}</Label>
          <Input
            id='wallet-usage-end'
            type='date'
            value={endDate}
            aria-invalid={rangeError !== null ? true : undefined}
            aria-describedby={
              rangeError !== null ? 'wallet-usage-range-error' : undefined
            }
            onChange={(event) => setEndDate(event.target.value)}
          />
        </div>
        <div className='flex gap-1' role='group' aria-label={t('Summary view')}>
          {(
            [
              ['member', t('By account')],
              ['model', t('By model')],
              ['detail', t('Details')],
            ] as const
          ).map(([value, label]) => (
            <Button
              key={value}
              size='sm'
              variant={view === value ? 'default' : 'outline'}
              aria-pressed={view === value}
              onClick={() => setView(value)}
            >
              {label}
            </Button>
          ))}
        </div>
        {view === 'detail' && (
          <div className='flex gap-1' role='group' aria-label={t('Group by')}>
            {(['day', 'month'] as const).map((value) => (
              <Button
                key={value}
                size='sm'
                variant={granularity === value ? 'default' : 'outline'}
                aria-pressed={granularity === value}
                onClick={() => setGranularity(value)}
              >
                {value === 'day' ? t('By day') : t('By month')}
              </Button>
            ))}
          </div>
        )}
        <Button
          size='sm'
          variant='outline'
          disabled={items.length === 0}
          onClick={() =>
            downloadCsv(
              `member-usage-${view}-${startDate}-${endDate}.csv`,
              usageToCsv(items, {
                currency: getCurrencyLabel(),
                amountOf: quotaUnitsToDollars,
              })
            )
          }
        >
          {t('Export CSV')}
        </Button>
      </div>
      {rangeError !== null && (
        <p
          id='wallet-usage-range-error'
          role='alert'
          className='text-destructive text-sm'
        >
          {rangeErrorMessage(t, rangeError)}
        </p>
      )}
      <p className='text-muted-foreground text-xs'>
        {t(
          'Spending of you and your members by account, by model, or per day in Beijing time. Members’ API keys, request content, IPs and log details are not shown. Figures are refreshed about every 5 minutes.'
        )}
        {items.length > 0 && ` ${t('Total')}: ${formatQuota(totalQuota)}`}
      </p>
      {renderResult()}
    </div>
  )
}
