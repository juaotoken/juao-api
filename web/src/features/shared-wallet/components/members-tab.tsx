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
import { getResolvedColumnClassName } from '@/components/data-table/core/column-pinning'
import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getWalletMembers } from '../api'
import { formatRemaining, formatUsedOfLimit, periodLabel } from '../lib/display'
import type { WalletMember } from '../types'
import { MemberLimitsDialog } from './member-limits-dialog'

// Keep "Adjust limits" fully visible when the table scrolls sideways.
const pinnedClassName = getResolvedColumnClassName(undefined, [
  { columnId: 'actions', side: 'right' },
])

export function MembersTab() {
  const { t } = useTranslation()
  const [editing, setEditing] = useState<WalletMember | null>(null)
  const query = useQuery({
    queryKey: ['wallet-members'],
    queryFn: async () => requireServerSuccess(await getWalletMembers()).data,
  })

  const columns: StaticDataTableColumn<WalletMember>[] = [
    {
      id: 'username',
      header: t('Member'),
      cell: (m) =>
        m.display_name && m.display_name !== m.username
          ? `${m.username} (${m.display_name})`
          : m.username,
    },
    {
      id: 'total',
      header: t('Total used / limit'),
      cell: (m) => formatUsedOfLimit(m.total_used, m.total_limit),
    },
    {
      id: 'period',
      header: t('Period used / limit'),
      cell: (m) =>
        m.period_type === ''
          ? t('No period limit')
          : `${periodLabel(m)}: ${formatUsedOfLimit(m.period_used, m.period_limit)}`,
    },
    {
      id: 'remaining',
      header: t('Remaining this period'),
      cell: (m) =>
        m.period_type === '' ? '—' : formatRemaining(m.period_remaining),
    },
    {
      id: 'actions',
      header: '',
      className: pinnedClassName('actions', 'header'),
      cellClassName: pinnedClassName('actions', 'cell'),
      cell: (m) => (
        <Button size='sm' variant='outline' onClick={() => setEditing(m)}>
          {t('Adjust limits')}
        </Button>
      ),
    },
  ]

  if (query.isError) {
    return (
      <ErrorState
        title={t('Failed to load members')}
        onRetry={() => void query.refetch()}
      />
    )
  }

  return (
    <div className='space-y-3'>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Members spend from your wallet. You can adjust each member’s limits; members are added or removed by the administrator.'
        )}
      </p>
      <StaticDataTable
        columns={columns}
        data={query.data ?? []}
        getRowKey={(m) => m.user_id}
        getRowClassName={() => 'group'}
        empty={!query.isLoading && (query.data ?? []).length === 0}
        emptyContent={query.isLoading ? t('Loading...') : t('No members')}
      />
      <MemberLimitsDialog
        key={editing?.user_id ?? 'closed'}
        member={editing}
        onOpenChange={(open) => !open && setEditing(null)}
      />
    </div>
  )
}
