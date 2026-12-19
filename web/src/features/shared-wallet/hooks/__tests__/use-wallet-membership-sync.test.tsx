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
import { cleanup, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { useWalletMembershipSync } from '../use-wallet-membership-sync'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

function wrapper(props: { children: ReactNode }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return (
    <QueryClientProvider client={client}>{props.children}</QueryClientProvider>
  )
}

describe('useWalletMembershipSync', () => {
  test('an account bound as a primary account after login gets its member count without re-login', async () => {
    useAuthStore
      .getState()
      .auth.setUser({
        id: 5,
        username: 'owner',
        role: 1,
        wallet_member_count: 0,
      })
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          id: 5,
          username: 'owner',
          role: 1,
          wallet_member_count: 2,
          company_name: 'Acme',
        },
      },
    })

    renderHook(() => useWalletMembershipSync(), { wrapper })

    await waitFor(() =>
      expect(useAuthStore.getState().auth.user?.wallet_member_count).toBe(2)
    )
    expect(useAuthStore.getState().auth.user?.company_name).toBe('Acme')
    expect(useAuthStore.getState().auth.user?.username).toBe('owner')
  })

  test('a response for another user does not overwrite the signed-in user', async () => {
    useAuthStore
      .getState()
      .auth.setUser({
        id: 5,
        username: 'owner',
        role: 1,
        wallet_member_count: 0,
      })
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { id: 6, username: 'other', role: 1, wallet_member_count: 3 },
      },
    })

    renderHook(() => useWalletMembershipSync(), { wrapper })

    await waitFor(() => expect(get).toHaveBeenCalled())
    expect(useAuthStore.getState().auth.user?.wallet_member_count).toBe(0)
  })
})
