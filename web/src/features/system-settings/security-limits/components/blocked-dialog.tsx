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
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'

import { useBlockedSubjects, useUnblockSubject } from '../hooks'
import { LimitStatesTable } from './limit-states-table'

type BlockedDialogProps = {
  limit: string
  title: string
  canUnblock: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function BlockedDialog(props: BlockedDialogProps) {
  const { t } = useTranslation()
  const blocked = useBlockedSubjects(props.limit, props.open)
  const unblock = useUnblockSubject()
  const rows = blocked.data ?? []

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Limited now: {{name}}', { name: props.title })}
      description={t(
        'IPs that used up this limit in the current window. Usernames that signed in from the IP in the last 24 hours help tell customers from attackers.'
      )}
      contentClassName='sm:max-w-3xl'
    >
      {blocked.isLoading && (
        <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
      )}
      {!blocked.isLoading && rows.length === 0 && (
        <EmptyState title={t('No one is limited right now')} />
      )}
      {rows.length > 0 && (
        <LimitStatesTable
          states={rows}
          rowLabel='subject'
          canUnblock={props.canUnblock}
          pending={unblock.isPending}
          onUnblock={(state) =>
            unblock.mutate({ ip: state.subject, marks: [state.mark] })
          }
        />
      )}
    </Dialog>
  )
}
