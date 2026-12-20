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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatTimestamp } from '@/lib/format'

import { useRevokeUserSessions, useUserSessions } from '../hooks'

type SessionsDialogProps = {
  userId: number
  username: string
  canRevoke: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function SessionsDialog(props: SessionsDialogProps) {
  const { t } = useTranslation()
  const sessions = useUserSessions(props.userId, props.open)
  const revoke = useRevokeUserSessions(props.userId)
  const [selected, setSelected] = useState<string[]>([])
  const [keep, setKeep] = useState('5')
  const rows = sessions.data ?? []
  const keepValue = Number(keep)
  const keepValid = Number.isInteger(keepValue) && keepValue >= 0

  const toggle = (sid: string, checked: boolean) =>
    setSelected(
      checked ? [...selected, sid] : selected.filter((item) => item !== sid)
    )

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Sessions of {{user}}', { user: props.username })}
      description={t(
        'Sessions that count towards the active session cap, most recently used first.'
      )}
      contentClassName='sm:max-w-4xl'
    >
      <div className='flex flex-wrap items-end gap-2'>
        <div className='flex flex-col gap-1.5'>
          <Label htmlFor='keep-latest'>{t('Keep the latest')}</Label>
          <Input
            id='keep-latest'
            type='number'
            className='w-24'
            value={keep}
            aria-invalid={!keepValid}
            onChange={(event) => setKeep(event.target.value)}
          />
        </div>
        <Button
          variant='outline'
          disabled={!props.canRevoke || !keepValid || revoke.isPending}
          onClick={() =>
            revoke.mutate(
              { keep_latest: keepValue },
              { onSuccess: () => setSelected([]) }
            )
          }
        >
          {t('Revoke the rest')}
        </Button>
        <Button
          variant='destructive'
          disabled={
            !props.canRevoke || selected.length === 0 || revoke.isPending
          }
          onClick={() =>
            revoke.mutate(
              { sids: selected },
              { onSuccess: () => setSelected([]) }
            )
          }
        >
          {t('Revoke selected ({{count}})', { count: selected.length })}
        </Button>
      </div>
      {!sessions.isLoading && rows.length === 0 && (
        <EmptyState title={t('No active sessions')} />
      )}
      {rows.length > 0 && (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className='w-8' />
              <TableHead>{t('IP address')}</TableHead>
              <TableHead>{t('Device')}</TableHead>
              <TableHead>{t('Signed in')}</TableHead>
              <TableHead>{t('Last active')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((session) => (
              <TableRow key={session.sid}>
                <TableCell>
                  <Checkbox
                    aria-label={t('Select session from {{ip}}', {
                      ip: session.ip,
                    })}
                    checked={selected.includes(session.sid)}
                    onCheckedChange={(checked) =>
                      toggle(session.sid, checked === true)
                    }
                  />
                </TableCell>
                <TableCell className='font-mono'>{session.ip}</TableCell>
                <TableCell
                  className='max-w-64 truncate'
                  title={session.user_agent}
                >
                  {session.user_agent}
                </TableCell>
                <TableCell>{formatTimestamp(session.created_at)}</TableCell>
                <TableCell>{formatTimestamp(session.last_active_at)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Dialog>
  )
}
