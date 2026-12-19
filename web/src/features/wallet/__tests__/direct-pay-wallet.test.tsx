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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { Wallet } from '..'

const user = {
  id: 2,
  username: 'alice',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  aff_quota: 0,
  aff_history_quota: 0,
  aff_count: 0,
  group: 'default',
}

let directWeChat = false
let post: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  useAuthStore.getState().auth.setUser({ id: 2, username: 'alice', role: 1 })
  vi.spyOn(api, 'get').mockImplementation(async (url: string) => {
    if (url === '/api/user/self') return { data: { success: true, data: user } }
    if (url === '/api/user/topup/info') {
      return {
        data: {
          success: true,
          data: {
            enable_online_topup: true,
            enable_stripe_topup: false,
            pay_methods: [
              { name: 'Alipay', type: 'alipay' },
              { name: 'WeChat', type: 'wxpay' },
            ],
            min_topup: 1,
            stripe_min_topup: 1,
            amount_options: [],
            discount: {},
            enable_wechat_direct_pay: directWeChat,
          },
        },
      }
    }
    if (url === '/api/user/direct-pay/status') {
      return {
        data: {
          success: true,
          data: { trade_no: 'USR2NOa', status: 'pending', kind: 'topup' },
        },
      }
    }
    return { data: { success: true, data: null } }
  })
  post = vi.spyOn(api, 'post').mockImplementation(async (url: string) => {
    if (url === '/api/user/amount') {
      return { data: { message: 'success', data: '7.30' } }
    }
    if (url === '/api/user/wxpay/pay') {
      return {
        data: {
          message: 'success',
          data: {
            trade_no: 'USR2NOa',
            money: '7.30',
            expire_at: Math.floor(Date.now() / 1000) + 900,
            payment_method: 'wxpay',
            scene: 'qr',
            code_url: 'weixin://wxpay/bizpayurl?pr=a',
          },
        },
      }
    }
    return {
      data: {
        message: 'success',
        data: {},
        url: 'https://epay.example/submit',
      },
    }
  })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
  directWeChat = false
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

async function payWithWeChat() {
  await userEvent.click(await screen.findByRole('button', { name: 'WeChat' }))
  await userEvent.click(
    await screen.findByRole('button', { name: 'Confirm Payment' })
  )
}

describe('wallet top-up with WeChat', () => {
  test('official WeChat Pay on: shows the QR dialog instead of epay', async () => {
    directWeChat = true
    await renderWallet()
    await payWithWeChat()

    expect(await screen.findByTestId('direct-pay-qr')).toBeInTheDocument()
    expect(post).toHaveBeenCalledWith(
      '/api/user/wxpay/pay',
      expect.objectContaining({ scene: 'qr' }),
      expect.anything()
    )
    expect(post).not.toHaveBeenCalledWith(
      '/api/user/pay',
      expect.anything(),
      expect.anything()
    )
  })

  test('official WeChat Pay off: keeps using epay', async () => {
    const submit = vi
      .spyOn(HTMLFormElement.prototype, 'submit')
      .mockImplementation(() => {})
    await renderWallet()
    await payWithWeChat()

    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(
        '/api/user/pay',
        expect.objectContaining({ payment_method: 'wxpay' }),
        expect.anything()
      )
    )
    expect(submit).toHaveBeenCalled()
    expect(screen.queryByTestId('direct-pay-qr')).not.toBeInTheDocument()
  })
})
