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
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { directPayNavigator } from '../../lib/direct-pay'
import type { TopupInfo } from '../../types'
import { useDirectPayment, useDirectPayReturn } from '../use-direct-payment'

const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1'

const topupInfo: TopupInfo = {
  enable_online_topup: false,
  enable_stripe_topup: false,
  pay_methods: [{ name: '微信', type: 'wxpay' }],
  min_topup: 1,
  stripe_min_topup: 1,
  amount_options: [],
  discount: {},
  enable_wechat_direct_pay: true,
  enable_wechat_direct_h5: true,
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('useDirectPayment', () => {
  test('desktop top-up posts the QR scene and keeps the order for the dialog', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        message: 'success',
        data: {
          trade_no: 'USR1NOa',
          money: '1.00',
          expire_at: 1,
          payment_method: 'wxpay',
          scene: 'qr',
          code_url: 'weixin://x',
        },
      },
    })
    const { result } = renderHook(() => useDirectPayment())
    await act(async () => {
      await result.current.start({
        kind: 'topup',
        paymentType: 'wxpay',
        topupInfo,
        amount: 10,
      })
    })
    expect(post).toHaveBeenCalledWith(
      '/api/user/wxpay/pay',
      { amount: 10, scene: 'qr' },
      expect.anything()
    )
    expect(result.current.active?.order.code_url).toBe('weixin://x')
  })

  test('phone with H5 on redirects to the provider page instead of showing a QR', async () => {
    vi.stubGlobal('navigator', { userAgent: IPHONE })
    const go = vi.spyOn(directPayNavigator, 'go').mockImplementation(() => {})
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: true,
        data: {
          trade_no: 'SUBUSR1NOa',
          money: '19.90',
          expire_at: 1,
          payment_method: 'wxpay',
          scene: 'mobile',
          pay_url: 'https://wx.tenpay.com/h5',
        },
      },
    })
    const { result } = renderHook(() => useDirectPayment())
    await act(async () => {
      await result.current.start({
        kind: 'subscription',
        paymentType: 'wxpay',
        topupInfo,
        planId: 7,
      })
    })
    expect(post).toHaveBeenCalledWith(
      '/api/subscription/wxpay/pay',
      { plan_id: 7, scene: 'mobile' },
      expect.anything()
    )
    expect(go).toHaveBeenCalledWith('https://wx.tenpay.com/h5')
    expect(result.current.active).toBeNull()
  })

  test('a failed order request keeps no active order', async () => {
    vi.spyOn(api, 'post').mockResolvedValue({
      data: { message: 'error', data: '微信支付未启用' },
    })
    const { result } = renderHook(() => useDirectPayment())
    let ok = true
    await act(async () => {
      ok = await result.current.start({
        kind: 'topup',
        paymentType: 'wxpay',
        topupInfo,
        amount: 10,
      })
    })
    expect(ok).toBe(false)
    expect(result.current.active).toBeNull()
  })
})

describe('useDirectPayReturn', () => {
  test('returning from a mobile payment confirms the order and refreshes once', async () => {
    window.history.replaceState({}, '', '/wallet?direct_trade_no=USR1NOa')
    vi.spyOn(api, 'get')
      .mockResolvedValueOnce({
        data: {
          success: true,
          data: { trade_no: 'USR1NOa', status: 'pending', kind: 'topup' },
        },
      })
      .mockResolvedValue({
        data: {
          success: true,
          data: { trade_no: 'USR1NOa', status: 'success', kind: 'topup' },
        },
      })
    const onPaid = vi.fn()
    renderHook(() => useDirectPayReturn('USR1NOa', onPaid, 10))

    await waitFor(() => expect(onPaid).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(window.location.search).toBe(''))
  })
})
