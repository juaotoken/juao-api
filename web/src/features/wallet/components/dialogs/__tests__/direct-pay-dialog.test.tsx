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

import type { DirectPayOrder } from '../../../types'
import { DirectPayDialog } from '../direct-pay-dialog'

const order: DirectPayOrder = {
  trade_no: 'USR1NOabc',
  money: '12.34',
  expire_at: Math.floor(Date.now() / 1000) + 900,
  payment_method: 'wxpay',
  scene: 'qr',
  code_url: 'weixin://wxpay/bizpayurl?pr=abc',
}

function statusResponse(status: string) {
  return {
    data: {
      success: true,
      data: { trade_no: order.trade_no, status, kind: 'topup' },
    },
  }
}

function renderDialog(props: {
  onPaid: () => void
  onOpenChange: (open: boolean) => void
  onRetry?: () => void
}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <DirectPayDialog
        order={order}
        kind='topup'
        pollIntervalMs={20}
        onPaid={props.onPaid}
        onOpenChange={props.onOpenChange}
        onRetry={props.onRetry}
      />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('DirectPayDialog', () => {
  test('shows the QR code and amount, then reports success once the order is paid', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockResolvedValueOnce(statusResponse('pending'))
      .mockResolvedValue(statusResponse('success'))
    const onPaid = vi.fn()
    const onOpenChange = vi.fn()
    renderDialog({ onPaid, onOpenChange })

    expect(screen.getByText(/12\.34/)).toBeInTheDocument()
    expect(screen.getByTestId('direct-pay-qr')).toBeInTheDocument()

    await waitFor(() => expect(onPaid).toHaveBeenCalledTimes(1))
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(get).toHaveBeenCalledWith('/api/user/direct-pay/status', {
      params: { trade_no: 'USR1NOabc' },
    })
  })

  test('an expired order stops polling and offers a retry', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockResolvedValue(statusResponse('expired'))
    const onRetry = vi.fn()
    renderDialog({ onPaid: vi.fn(), onOpenChange: vi.fn(), onRetry })

    const retry = await screen.findByRole('button', { name: 'Pay again' })
    const callsAfterExpired = get.mock.calls.length
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(get.mock.calls.length).toBe(callsAfterExpired)

    await userEvent.click(retry)
    expect(onRetry).toHaveBeenCalledTimes(1)
  })
})
