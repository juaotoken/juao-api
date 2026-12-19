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
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  getCoreRowModel,
  useReactTable,
  type PaginationState,
} from '@tanstack/react-table'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getWalletMemberCredits } from '../api'
import type { WalletCreditItem } from '../types'

const PAGE_SIZE = 20

export function CreditsTab() {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: PAGE_SIZE,
  })
  const query = useQuery({
    queryKey: [
      'wallet-members',
      'credits',
      pagination.pageIndex,
      pagination.pageSize,
    ],
    queryFn: async () =>
      requireServerSuccess(
        await getWalletMemberCredits({
          page: pagination.pageIndex + 1,
          pageSize: pagination.pageSize,
        })
      ).data,
    placeholderData: keepPreviousData,
  })
  const items = query.data?.items ?? []
  const total = query.data?.total ?? 0
  const lastPageIndex = Math.max(0, Math.ceil(total / pagination.pageSize) - 1)

  // The list can shrink while the owner is on a later page; step back to the
  // last page that still has rows instead of showing an empty page.
  useEffect(() => {
    if (query.isPlaceholderData || pagination.pageIndex <= lastPageIndex) return
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setPagination((current) => ({ ...current, pageIndex: lastPageIndex }))
  }, [lastPageIndex, pagination.pageIndex, query.isPlaceholderData])

  const table = useReactTable({
    data: items,
    columns: [],
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: total,
    state: { pagination },
    onPaginationChange: setPagination,
  })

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

  if (query.isError) {
    return (
      <ErrorState
        title={t('Failed to load member top-ups')}
        onRetry={() => void query.refetch()}
      />
    )
  }

  return (
    <div className='space-y-3'>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Members cannot top up. Records here are orders a member placed before joining the shared wallet that were paid afterwards.'
        )}
      </p>
      <StaticDataTable
        columns={columns}
        data={items}
        getRowKey={(c) => c.id}
        empty={!query.isLoading && items.length === 0}
        emptyContent={query.isLoading ? t('Loading...') : t('No data')}
      />
      {total > pagination.pageSize && <DataTablePagination table={table} />}
    </div>
  )
}
