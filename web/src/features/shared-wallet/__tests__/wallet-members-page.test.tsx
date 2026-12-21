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
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { WalletMembers } from '..'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

function renderPage(memberCount: number) {
  useAuthStore.getState().auth.setUser({
    id: 5,
    username: 'owner',
    role: 1,
    wallet_member_count: memberCount,
  })
  vi.spyOn(api, 'get').mockImplementation(async (url: string) => {
    if (url === '/api/user/self') {
      return {
        data: {
          success: true,
          data: { id: 5, username: 'owner', wallet_member_count: memberCount },
        },
      }
    }
    return { data: { success: true, data: [] } }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <WalletMembers />
    </QueryClientProvider>
  )
}

describe('Member quotas page', () => {
  test('an account without members sees an explanation instead of empty tabs', async () => {
    renderPage(0)
    expect(
      await screen.findByText('You are not a paid primary account')
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('tab', { name: 'Members' })
    ).not.toBeInTheDocument()
  })

  test('a primary account sees the member tabs', async () => {
    renderPage(2)
    expect(
      await screen.findByRole('tab', { name: 'Members' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('tab', { name: 'Consumption summary' })
    ).toBeInTheDocument()
  })

  test('members cannot top up, so there is no member top-up tab', async () => {
    renderPage(2)
    await screen.findByRole('tab', { name: 'Members' })
    expect(
      screen.queryByRole('tab', { name: 'Member top-ups' })
    ).not.toBeInTheDocument()
  })
})
