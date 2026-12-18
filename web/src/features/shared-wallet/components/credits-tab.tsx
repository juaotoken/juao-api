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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getWalletMemberCredits } from '../api'
import type { WalletCreditItem } from '../types'

const PAGE_SIZE = 20

export function CreditsTab() {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const query = useQuery({
    queryKey: ['wallet-members', 'credits', page],
    queryFn: async () =>
      requireServerSuccess(
        await getWalletMemberCredits({ page, pageSize: PAGE_SIZE })
      ).data,
  })
  const items = query.data?.items ?? []
  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const sourceLabel = (source: string) =>
    source === 'redemption' ? t('Redemption code') : t('Online top-up')

  const columns: StaticDataTableColumn<WalletCreditItem>[] = [
    {
      id: 'time',
      header: t('Time'),
      cell: (c) => formatTimestamp(c.created_at),
    },
    { id: 'member', header: t('Member'), cell: (c) => c.username },
    { id: 'source', header: t('Source'), cell: (c) => sourceLabel(c.source) },
    {
      id: 'quota',
      header: t('Amount credited'),
      cell: (c) => formatQuota(c.quota),
    },
  ]

  return (
    <div className='space-y-3'>
      <StaticDataTable
        columns={columns}
        data={items}
        getRowKey={(c) => c.id}
        empty={!query.isLoading && items.length === 0}
        emptyContent={query.isLoading ? t('Loading...') : t('No data')}
      />
      {total > PAGE_SIZE && (
        <div className='flex items-center justify-end gap-2 text-sm'>
          <Button
            size='sm'
            variant='outline'
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            {t('Previous')}
          </Button>
          <span>
            {page} / {pageCount}
          </span>
          <Button
            size='sm'
            variant='outline'
            disabled={page >= pageCount}
            onClick={() => setPage(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </div>
  )
}
