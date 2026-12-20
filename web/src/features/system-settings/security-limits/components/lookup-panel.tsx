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

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { useLookupSubject, useUnblockSubject } from '../hooks'
import type { LimitState, LookupResult } from '../types'
import { LimitStatesTable } from './limit-states-table'
import { SessionsDialog } from './sessions-dialog'

type LookupPanelProps = {
  canUnblock: boolean
}

function unblockBody(result: LookupResult, marks?: string[]) {
  if (result.type === 'ip') return { ip: result.ip, marks }
  return { user_id: result.user.id, marks }
}

export function LookupPanel(props: LookupPanelProps) {
  const { t } = useTranslation()
  const [input, setInput] = useState('')
  const [query, setQuery] = useState('')
  const [sessionsOpen, setSessionsOpen] = useState(false)
  const lookup = useLookupSubject(query)
  const unblock = useUnblockSubject()
  const result = lookup.data

  const anyCounted = result?.states.some((state) => state.count > 0) ?? false

  return (
    <section className='flex flex-col gap-3 rounded-lg border p-4'>
      <h3 className='text-base font-semibold'>{t('Find an IP or user')}</h3>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Enter an IP address or a username to see its state under every limit, for example when a customer cannot log in.'
        )}
      </p>
      <form
        className='flex flex-wrap gap-2'
        onSubmit={(event) => {
          event.preventDefault()
          setQuery(input.trim())
        }}
      >
        <Input
          className='max-w-sm'
          aria-label={t('IP address or username')}
          placeholder={t('IP address or username')}
          value={input}
          onChange={(event) => setInput(event.target.value)}
        />
        <Button type='submit' disabled={input.trim() === ''}>
          {t('Search')}
        </Button>
      </form>
      {lookup.isFetching && (
        <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
      )}
      {result && (
        <div className='flex flex-col gap-3'>
          <div className='flex flex-wrap items-center justify-between gap-2 text-sm'>
            {result.type === 'ip' ? (
              <span>
                {t('IP {{ip}}', { ip: result.ip })}
                {result.users && result.users.length > 0 && (
                  <span className='text-muted-foreground'>
                    {' · '}
                    {t('Signed in recently: {{users}}', {
                      users: result.users.join(', '),
                    })}
                  </span>
                )}
              </span>
            ) : (
              <span>
                {t('User {{name}} (ID {{id}})', {
                  name: result.user.username,
                  id: result.user.id,
                })}
                {' · '}
                {t('Active sessions {{active}} / {{limit}}', {
                  active: result.sessions.active,
                  limit: result.sessions.active_limit,
                })}
                {' · '}
                {t('Issued {{issued}} / {{limit}}', {
                  issued: result.sessions.issued,
                  limit: result.sessions.issuance_limit,
                })}
              </span>
            )}
            <div className='flex gap-2'>
              {result.type === 'user' && (
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => setSessionsOpen(true)}
                >
                  {t('Manage sessions')}
                </Button>
              )}
              <Button
                size='sm'
                disabled={!props.canUnblock || !anyCounted || unblock.isPending}
                onClick={() => unblock.mutate(unblockBody(result))}
              >
                {t('Clear all')}
              </Button>
            </div>
          </div>
          <LimitStatesTable
            states={result.states}
            rowLabel='mark'
            canUnblock={props.canUnblock}
            pending={unblock.isPending}
            onUnblock={(state: LimitState) =>
              unblock.mutate(unblockBody(result, [state.mark]))
            }
          />
          {result.type === 'user' && sessionsOpen && (
            <SessionsDialog
              userId={result.user.id}
              username={result.user.username}
              canRevoke={props.canUnblock}
              open={sessionsOpen}
              onOpenChange={setSessionsOpen}
            />
          )}
        </div>
      )}
    </section>
  )
}
