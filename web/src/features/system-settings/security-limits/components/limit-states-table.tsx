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

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import { MARK_LABELS } from '../lib/limits'
import type { LimitState } from '../types'

type LimitStatesTableProps = {
  states: LimitState[]
  /** Which column names the row: the limit (lookup) or the subject (blocked list). */
  rowLabel: 'mark' | 'subject'
  canUnblock: boolean
  pending: boolean
  onUnblock: (state: LimitState) => void
}

export function LimitStatesTable(props: LimitStatesTableProps) {
  const { t } = useTranslation()
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>
            {props.rowLabel === 'mark' ? t('Limit') : t('IP address')}
          </TableHead>
          <TableHead>{t('Used / limit')}</TableHead>
          <TableHead>{t('Resets in (seconds)')}</TableHead>
          <TableHead>{t('Status')}</TableHead>
          <TableHead className='text-end'>{t('Actions')}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.states.map((state) => (
          <TableRow key={`${state.mark}-${state.subject}`}>
            <TableCell>
              {props.rowLabel === 'mark' ? (
                t(MARK_LABELS[state.mark] ?? state.mark)
              ) : (
                <div className='flex flex-col'>
                  <span className='font-mono'>{state.subject}</span>
                  {state.users && state.users.length > 0 && (
                    <span className='text-muted-foreground text-xs'>
                      {t('Signed in recently: {{users}}', {
                        users: state.users.join(', '),
                      })}
                    </span>
                  )}
                </div>
              )}
            </TableCell>
            <TableCell>
              {state.count} / {state.max}
            </TableCell>
            <TableCell>{state.count > 0 ? state.reset_in : '-'}</TableCell>
            <TableCell>
              {state.blocked ? (
                <Badge variant='destructive'>{t('Limited')}</Badge>
              ) : (
                <Badge variant='outline'>{t('Normal')}</Badge>
              )}
            </TableCell>
            <TableCell className='text-end'>
              <Button
                size='sm'
                variant='outline'
                disabled={
                  !props.canUnblock || props.pending || state.count === 0
                }
                onClick={() => props.onUnblock(state)}
              >
                {t('Clear')}
              </Button>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}
