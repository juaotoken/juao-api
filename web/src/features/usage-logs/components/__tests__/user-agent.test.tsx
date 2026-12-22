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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, test } from 'vitest'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { DetailsDialog } from '../dialogs/details-dialog'
import { UsageLogsProvider } from '../usage-logs-provider'

const queryClients: QueryClient[] = []

function makeLog(other: LogOtherData): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 2,
    content: 'request rejected',
    username: 'user',
    token_name: 'token',
    model_name: 'gpt-test',
    quota: 0,
    prompt_tokens: 0,
    completion_tokens: 0,
    use_time: 0,
    is_stream: false,
    channel: 1,
    channel_name: 'channel',
    token_id: 1,
    group: 'default',
    ip: '',
    other: JSON.stringify(other),
    request_id: 'req-1',
    upstream_request_id: '',
  }
}

function renderDetails(other: LogOtherData, isAdmin: boolean): void {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  queryClients.push(queryClient)
  render(
    <QueryClientProvider client={queryClient}>
      <DetailsDialog
        log={makeLog(other)}
        isAdmin={isAdmin}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

afterEach(() => {
  for (const queryClient of queryClients) {
    queryClient.clear()
  }
  queryClients.length = 0
})

describe('usage log caller user agent', () => {
  test('the log owner sees the User-Agent of their own call', () => {
    renderDetails({ user_agent: 'seedance-cli/2.0' }, false)
    expect(screen.getByText('User Agent')).toBeInTheDocument()
    expect(screen.getByText('seedance-cli/2.0')).toBeInTheDocument()
  })

  test('admins see the User-Agent stored under admin_info', () => {
    renderDetails({ admin_info: { user_agent: 'curl/8.7.1' } }, true)
    expect(screen.getByText('curl/8.7.1')).toBeInTheDocument()
  })

  test('logs without a User-Agent show no empty row', () => {
    renderDetails({}, false)
    expect(screen.queryByText('User Agent')).toBeNull()
  })
})

function CallerColumns(props: { log: UsageLog; isAdmin: boolean }) {
  const table = useReactTable({
    data: [props.log],
    columns: useCommonLogsColumns(props.isAdmin, false),
    getCoreRowModel: getCoreRowModel(),
  })
  return table
    .getRowModel()
    .rows[0].getAllCells()
    .filter((cell) => ['ip', 'user_agent'].includes(cell.column.id))
    .map((cell) => (
      <div key={cell.id} data-testid={cell.column.id}>
        {flexRender(cell.column.columnDef.cell, cell.getContext())}
      </div>
    ))
}

function renderCallerColumns(log: UsageLog, isAdmin: boolean): void {
  render(
    <UsageLogsProvider>
      <CallerColumns log={log} isAdmin={isAdmin} />
    </UsageLogsProvider>
  )
}

describe('usage log IP and UA columns', () => {
  test('users see the IP and User-Agent of their own request in the list', () => {
    const log = { ...makeLog({ user_agent: 'curl/8.7.1' }), ip: '1.2.3.4' }
    renderCallerColumns(log, false)
    expect(screen.getByTestId('ip')).toHaveTextContent('1.2.3.4')
    expect(screen.getByTestId('user_agent')).toHaveTextContent('curl/8.7.1')
  })

  test('admins see the User-Agent stored under admin_info in the list', () => {
    renderCallerColumns(
      makeLog({ admin_info: { user_agent: 'codex/0.179' } }),
      true
    )
    expect(screen.getByTestId('user_agent')).toHaveTextContent('codex/0.179')
  })

  test("a management log does not show users the operator's IP", () => {
    renderCallerColumns({ ...makeLog({}), type: 3, ip: '9.9.9.9' }, false)
    expect(screen.getByTestId('ip')).toBeEmptyDOMElement()
  })
})
