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
import dayjs from 'dayjs'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getWalletMemberUsage } from '../api'
import { usageToCsv } from '../lib/csv'
import type { WalletUsageItem } from '../types'

type Granularity = 'day' | 'month'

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
  const [startDate, setStartDate] = useState(
    dayjs().startOf('month').format('YYYY-MM-DD')
  )
  const [endDate, setEndDate] = useState(dayjs().format('YYYY-MM-DD'))
  const [granularity, setGranularity] = useState<Granularity>('day')

  const range = useMemo(() => {
    const start = dayjs(startDate).startOf('day').unix()
    const end = dayjs(endDate).add(1, 'day').startOf('day').unix()
    return { start, end, valid: start > 0 && end > start }
  }, [startDate, endDate])

  const query = useQuery({
    queryKey: ['wallet-members', 'usage', range.start, range.end, granularity],
    enabled: range.valid,
    queryFn: async () =>
      requireServerSuccess(
        await getWalletMemberUsage({
          start: range.start,
          end: range.end,
          granularity,
        })
      ).data,
  })
  const items = query.data ?? []
  const totalQuota = items.reduce((sum, item) => sum + item.quota, 0)

  const columns: StaticDataTableColumn<WalletUsageItem>[] = [
    { id: 'bucket', header: t('Date'), cell: (i) => i.bucket },
    {
      id: 'member',
      header: t('Account'),
      cell: (i) =>
        i.is_owner ? `${i.username} (${t('Primary account')})` : i.username,
    },
    { id: 'model', header: t('Model'), cell: (i) => i.model_name },
    {
      id: 'requests',
      header: t('Requests'),
      cell: (i) => formatNumber(i.requests, locale),
    },
    {
      id: 'tokens',
      header: t('Tokens'),
      cell: (i) => formatNumber(i.tokens, locale),
    },
    { id: 'quota', header: t('Amount'), cell: (i) => formatQuota(i.quota) },
  ]

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-end gap-3'>
        <div className='space-y-1'>
          <Label htmlFor='wallet-usage-start'>{t('Start date')}</Label>
          <Input
            id='wallet-usage-start'
            type='date'
            value={startDate}
            onChange={(event) => setStartDate(event.target.value)}
          />
        </div>
        <div className='space-y-1'>
          <Label htmlFor='wallet-usage-end'>{t('End date')}</Label>
          <Input
            id='wallet-usage-end'
            type='date'
            value={endDate}
            onChange={(event) => setEndDate(event.target.value)}
          />
        </div>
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
        <Button
          size='sm'
          variant='outline'
          disabled={items.length === 0}
          onClick={() =>
            downloadCsv(
              `member-usage-${startDate}-${endDate}.csv`,
              usageToCsv(items, formatQuota)
            )
          }
        >
          {t('Export CSV')}
        </Button>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Totals per account (you and your members), model and date. Members’ API keys, request content, IPs and log details are not shown. Data may lag by a few minutes.'
        )}
        {items.length > 0 && ` ${t('Total')}: ${formatQuota(totalQuota)}`}
      </p>
      <StaticDataTable
        columns={columns}
        data={items}
        getRowKey={(i) => `${i.bucket}-${i.user_id}-${i.model_name}`}
        empty={!query.isLoading && items.length === 0}
        emptyContent={query.isLoading ? t('Loading...') : t('No data')}
      />
    </div>
  )
}
