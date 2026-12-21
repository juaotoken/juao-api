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
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { UsageTab } from '../usage-tab'

const rows = [
  {
    bucket: '2026-12-01',
    user_id: 2,
    username: 'alice',
    is_owner: false,
    model_name: 'gpt',
    requests: 1,
    tokens: 10,
    quota: 100,
    input_tokens: 8,
    output_tokens: 2,
    cache_read_tokens: 4,
    cache_write_tokens: 0,
  },
  {
    bucket: '2026-12-02',
    user_id: 2,
    username: 'alice',
    is_owner: false,
    model_name: 'kimi',
    requests: 2,
    tokens: 20,
    quota: 400,
    input_tokens: 18,
    output_tokens: 2,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
  },
  {
    bucket: '2026-12-02',
    user_id: 3,
    username: 'bob',
    is_owner: false,
    model_name: 'gpt',
    requests: 1,
    tokens: 10,
    quota: 200,
    input_tokens: 0,
    output_tokens: 0,
    cache_read_tokens: 0,
    cache_write_tokens: 0,
  },
]

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: rows },
  })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderTab() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <UsageTab />
    </QueryClientProvider>
  )
}

function bodyRows() {
  return screen.getAllByRole('row').slice(1)
}

describe('UsageTab', () => {
  test('defaults to one total row per account, largest spender first', async () => {
    renderTab()
    expect(await screen.findByText('alice')).toBeInTheDocument()
    const lines = bodyRows()
    expect(lines).toHaveLength(2)
    expect(within(lines[0]).getByText('alice')).toBeInTheDocument()
    expect(within(lines[1]).getByText('bob')).toBeInTheDocument()
    expect(
      screen.queryByRole('columnheader', { name: 'Date' })
    ).not.toBeInTheDocument()
  })

  test('switching to by model totals each model across accounts', async () => {
    renderTab()
    await screen.findByText('alice')
    await userEvent.click(screen.getByRole('button', { name: 'By model' }))
    const lines = bodyRows()
    expect(lines).toHaveLength(2)
    expect(within(lines[0]).getByText('kimi')).toBeInTheDocument()
    expect(within(lines[1]).getByText('gpt')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'By model' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
  })

  test('shows the token breakdown and cache hit rate instead of a single token total', async () => {
    renderTab()
    await screen.findByText('alice')
    for (const name of [
      'Input tokens',
      'Output tokens',
      'Cache read tokens',
      'Cache write tokens',
      'Cache hit rate',
    ]) {
      expect(screen.getByRole('columnheader', { name })).toBeInTheDocument()
    }
    expect(
      screen.queryByRole('columnheader', { name: 'Tokens' })
    ).not.toBeInTheDocument()
    // bob only has usage recorded before the breakdown existed
    const bobRow = bodyRows().find((r) => within(r).queryByText('bob'))
    expect(bobRow && within(bobRow).getAllByText('—')).toHaveLength(5)
  })

  test('details keep one row per day, account and model', async () => {
    renderTab()
    await screen.findByText('alice')
    await userEvent.click(screen.getByRole('button', { name: 'Details' }))
    expect(bodyRows()).toHaveLength(3)
    expect(
      screen.getByRole('columnheader', { name: 'Date' })
    ).toBeInTheDocument()
  })
})
