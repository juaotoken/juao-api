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
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { Wallet } from '..'

const baseUser = {
  id: 2,
  username: 'alice',
  quota: 500_000,
  used_quota: 0,
  request_count: 0,
  aff_quota: 0,
  aff_history_quota: 0,
  aff_count: 0,
  group: 'default',
}

const sharedWallet = {
  user_id: 2,
  owner_id: 1,
  owner_username: 'acme-owner',
  owner_company: 'Acme',
  username: 'alice',
  display_name: '',
  total_limit: -1,
  total_used: 0,
  total_remaining: -1,
  period_type: '',
  period_limit: -1,
  period_used: 0,
  period_remaining: -1,
  period_start: 0,
  created_at: 0,
  updated_at: 0,
}

let selfResponse: Promise<unknown>
let topupInfoLoaded: Promise<void>

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  useAuthStore.getState().auth.setUser({ id: 2, username: 'alice', role: 1 })
  let markTopupInfoLoaded: () => void = () => {}
  topupInfoLoaded = new Promise((resolve) => {
    markTopupInfoLoaded = resolve
  })
  vi.spyOn(api, 'get').mockImplementation(async (url: string) => {
    if (url === '/api/user/self') return selfResponse
    if (url === '/api/user/topup/info') {
      queueMicrotask(markTopupInfoLoaded)
      return {
        data: {
          success: true,
          data: {
            enable_online_topup: true,
            enable_stripe_topup: false,
            pay_methods: [],
            min_topup: 1,
            stripe_min_topup: 1,
            amount_options: [],
            discount: {},
          },
        },
      }
    }
    return { data: { success: true, data: null } }
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: null },
  })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

async function renderWallet() {
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const wallet = createRoute({
    getParentRoute: () => auth,
    path: 'wallet/',
    component: () => (
      <TooltipProvider>
        <Wallet />
      </TooltipProvider>
    ),
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([wallet])]),
    history: createMemoryHistory({ initialEntries: ['/wallet/'] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

describe('wallet page purchase section', () => {
  test('a shared-wallet member never sees the add-funds card', async () => {
    selfResponse = Promise.resolve({
      data: {
        success: true,
        data: { ...baseUser, shared_wallet: sharedWallet },
      },
    })
    await renderWallet()

    expect(await screen.findByRole('alert')).toHaveTextContent('acme-owner')
    expect(screen.queryByText('Add Funds')).not.toBeInTheDocument()
    expect(screen.queryByText('Referral Program')).not.toBeInTheDocument()
  })

  test('a regular account keeps the referral program', async () => {
    selfResponse = Promise.resolve({ data: { success: true, data: baseUser } })
    await renderWallet()

    expect(await screen.findByText('Referral Program')).toBeInTheDocument()
  })

  test('the add-funds card waits for the user to load', async () => {
    let resolveSelf: (value: unknown) => void = () => {}
    selfResponse = new Promise((resolve) => {
      resolveSelf = resolve
    })
    await renderWallet()
    // Top-up info is ready while the user is still loading.
    await act(async () => {
      await topupInfoLoaded
    })

    expect(screen.queryByText('Add Funds')).not.toBeInTheDocument()
    resolveSelf({ data: { success: true, data: baseUser } })
    await waitFor(() =>
      expect(screen.getByText('Add Funds')).toBeInTheDocument()
    )
  })
})
