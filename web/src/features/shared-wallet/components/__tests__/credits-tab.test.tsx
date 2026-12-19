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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { CreditsTab } from '../credits-tab'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function credit(id: number) {
  return {
    id,
    owner_id: 1,
    user_id: 2,
    username: `member-${id}`,
    quota: 1000,
    source: 'epay',
    created_at: 1_797_600_000,
  }
}

function renderTab() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <CreditsTab />
    </QueryClientProvider>
  )
}

function requestedPages(get: { mock: { calls: unknown[][] } }): number[] {
  return get.mock.calls.map(
    (call) => (call[1] as { params: { p: number } }).params.p
  )
}

describe('CreditsTab', () => {
  test('falls back to the last page when the list shrinks below the current page', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockImplementation(async (_url, config) => {
        const page = (config as { params: { p: number } }).params.p
        if (page === 1) {
          return {
            data: { success: true, data: { items: [credit(1)], total: 25 } },
          }
        }
        // While the owner was on page 2 the total dropped to a single page.
        return { data: { success: true, data: { items: [], total: 15 } } }
      })
    renderTab()

    await screen.findByText('member-1')
    await userEvent.click(
      screen.getAllByRole('button', { name: 'Go to next page' })[0]
    )

    await waitFor(() => expect(requestedPages(get)).toContain(2))
    await waitFor(() => expect(requestedPages(get).at(-1)).toBe(1))
    expect(await screen.findByText('member-1')).toBeInTheDocument()
  })

  test('a failed load shows an error state with retry', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockRejectedValueOnce(new Error('network'))
      .mockResolvedValue({
        data: { success: true, data: { items: [credit(3)], total: 1 } },
      })
    renderTab()

    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('member-3')).toBeInTheDocument()
    expect(get).toHaveBeenCalledTimes(2)
  })
})
