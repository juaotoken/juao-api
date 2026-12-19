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
import { describe, expect, test } from 'vitest'

import type { TopupInfo } from '../../types'
import {
  chooseDirectPayScene,
  hasDirectPay,
  isDirectPayMethod,
  isMobileUserAgent,
  usablePayMethods,
} from '../direct-pay'

const IPHONE_SAFARI =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1'
const ANDROID_WECHAT =
  'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36 MicroMessenger/8.0.47'
const DESKTOP_CHROME =
  'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36'

function info(flags: Partial<TopupInfo>): TopupInfo {
  return {
    enable_online_topup: false,
    enable_stripe_topup: false,
    pay_methods: [],
    min_topup: 1,
    stripe_min_topup: 1,
    amount_options: [],
    discount: {},
    ...flags,
  }
}

describe('isDirectPayMethod', () => {
  test('uses the direct channel only when its switch is on', () => {
    expect(isDirectPayMethod(info({}), 'wxpay')).toBe(false)
    expect(
      isDirectPayMethod(info({ enable_wechat_direct_pay: true }), 'wxpay')
    ).toBe(true)
    expect(
      isDirectPayMethod(info({ enable_wechat_direct_pay: true }), 'alipay')
    ).toBe(false)
    expect(
      isDirectPayMethod(info({ enable_alipay_direct_pay: true }), 'alipay')
    ).toBe(true)
  })

  test('other payment types never use the direct channel', () => {
    const all = info({
      enable_wechat_direct_pay: true,
      enable_alipay_direct_pay: true,
    })
    expect(isDirectPayMethod(all, 'stripe')).toBe(false)
    expect(isDirectPayMethod(all, 'custom1')).toBe(false)
    expect(isDirectPayMethod(null, 'wxpay')).toBe(false)
  })
})

describe('hasDirectPay', () => {
  test('true when either direct channel is on', () => {
    expect(hasDirectPay(info({}))).toBe(false)
    expect(hasDirectPay(info({ enable_alipay_direct_pay: true }))).toBe(true)
    expect(hasDirectPay(null)).toBe(false)
  })
})

describe('isMobileUserAgent', () => {
  test('detects phones but not desktop browsers', () => {
    expect(isMobileUserAgent(IPHONE_SAFARI)).toBe(true)
    expect(isMobileUserAgent(ANDROID_WECHAT)).toBe(true)
    expect(isMobileUserAgent(DESKTOP_CHROME)).toBe(false)
  })
})

describe('chooseDirectPayScene', () => {
  const allOn = info({
    enable_wechat_direct_pay: true,
    enable_wechat_direct_h5: true,
    enable_alipay_direct_pay: true,
    enable_alipay_direct_wap: true,
  })

  test('desktop always uses the QR code', () => {
    expect(chooseDirectPayScene(allOn, 'wxpay', DESKTOP_CHROME)).toBe('qr')
    expect(chooseDirectPayScene(allOn, 'alipay', DESKTOP_CHROME)).toBe('qr')
  })

  test('phone uses mobile payment when its switch is on', () => {
    expect(chooseDirectPayScene(allOn, 'wxpay', IPHONE_SAFARI)).toBe('mobile')
    expect(chooseDirectPayScene(allOn, 'alipay', IPHONE_SAFARI)).toBe('mobile')
  })

  test('phone falls back to the QR code when mobile payment is off', () => {
    const qrOnly = info({
      enable_wechat_direct_pay: true,
      enable_alipay_direct_pay: true,
    })
    expect(chooseDirectPayScene(qrOnly, 'wxpay', IPHONE_SAFARI)).toBe('qr')
    expect(chooseDirectPayScene(qrOnly, 'alipay', IPHONE_SAFARI)).toBe('qr')
  })

  test('WeChat H5 is not used inside the WeChat in-app browser', () => {
    expect(chooseDirectPayScene(allOn, 'wxpay', ANDROID_WECHAT)).toBe('qr')
    expect(chooseDirectPayScene(allOn, 'alipay', ANDROID_WECHAT)).toBe('mobile')
  })
})

describe('usablePayMethods', () => {
  const methods = [
    { name: '支付宝', type: 'alipay' },
    { name: '微信', type: 'wxpay' },
    { name: '自定义1', type: 'custom1' },
    { name: 'Stripe', type: 'stripe' },
  ]

  test('with epay on, every method is offered', () => {
    expect(
      usablePayMethods(
        info({ enable_online_topup: true, pay_methods: methods })
      )
    ).toHaveLength(4)
  })

  test('with epay off, only direct channels and non-epay gateways remain', () => {
    const result = usablePayMethods(
      info({ pay_methods: methods, enable_wechat_direct_pay: true })
    )
    expect(result.map((m) => m.type)).toEqual(['wxpay', 'stripe'])
  })
})
