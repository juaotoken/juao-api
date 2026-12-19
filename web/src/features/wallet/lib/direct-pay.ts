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
import { PAYMENT_TYPES } from '../constants'
import type { DirectPayScene, PaymentMethod, TopupInfo } from '../types'

/**
 * Official WeChat Pay / Alipay (direct, without epay).
 *
 * When a channel's switch is on, choosing 微信 / 支付宝 uses it; otherwise
 * the existing epay flow is kept. Desktop pays by QR code; phones use the
 * mobile web payment when its switch is on, otherwise the QR code.
 */

/** True when choosing this payment type should use the direct channel. */
export function isDirectPayMethod(
  topupInfo: TopupInfo | null | undefined,
  paymentType: string
): boolean {
  if (!topupInfo) return false
  if (paymentType === PAYMENT_TYPES.WECHAT) {
    return topupInfo.enable_wechat_direct_pay === true
  }
  if (paymentType === PAYMENT_TYPES.ALIPAY) {
    return topupInfo.enable_alipay_direct_pay === true
  }
  return false
}

/** True when at least one direct channel is on. */
export function hasDirectPay(topupInfo: TopupInfo | null | undefined): boolean {
  return (
    topupInfo?.enable_wechat_direct_pay === true ||
    topupInfo?.enable_alipay_direct_pay === true
  )
}

/** Phones and tablets, judged by the user agent (not the window width). */
export function isMobileUserAgent(userAgent: string): boolean {
  return /Android|iPhone|iPad|iPod|Mobile|HarmonyOS/i.test(userAgent)
}

function isWeChatBrowser(userAgent: string): boolean {
  return /MicroMessenger/i.test(userAgent)
}

/**
 * Pick the payment scene. WeChat H5 payment does not work inside the WeChat
 * in-app browser, so the QR code is used there.
 */
export function chooseDirectPayScene(
  topupInfo: TopupInfo | null | undefined,
  paymentType: string,
  userAgent: string
): DirectPayScene {
  if (!isMobileUserAgent(userAgent)) return 'qr'
  if (paymentType === PAYMENT_TYPES.WECHAT) {
    if (isWeChatBrowser(userAgent)) return 'qr'
    return topupInfo?.enable_wechat_direct_h5 === true ? 'mobile' : 'qr'
  }
  return topupInfo?.enable_alipay_direct_wap === true ? 'mobile' : 'qr'
}

/** Current browser's user agent, empty outside the browser. */
export function currentUserAgent(): string {
  return typeof navigator === 'undefined' ? '' : navigator.userAgent
}

const NON_EPAY_TYPES = new Set<string>([
  PAYMENT_TYPES.STRIPE,
  PAYMENT_TYPES.CREEM,
  PAYMENT_TYPES.WAFFO,
  PAYMENT_TYPES.WAFFO_PANCAKE,
])

/**
 * Payment methods that can actually be used. With epay off, epay-only
 * methods (custom types, and 微信/支付宝 without their direct channel) are
 * hidden because they would fail at checkout.
 */
export function usablePayMethods(
  topupInfo: TopupInfo | null | undefined
): PaymentMethod[] {
  const methods = topupInfo?.pay_methods ?? []
  if (topupInfo?.enable_online_topup) return methods
  return methods.filter(
    (method) =>
      NON_EPAY_TYPES.has(method.type) ||
      isDirectPayMethod(topupInfo, method.type)
  )
}

/** Navigation indirection so tests can observe redirects. */
export const directPayNavigator = {
  go: (url: string) => {
    window.location.href = url
  },
}
