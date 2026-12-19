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
import i18next from 'i18next'
import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'

import { handleServerError } from '@/lib/handle-server-error'

import {
  getDirectPayStatus,
  isApiSuccess,
  requestDirectSubscription,
  requestDirectTopUp,
} from '../api'
import {
  chooseDirectPayScene,
  currentUserAgent,
  directPayNavigator,
} from '../lib/direct-pay'
import type { DirectPayKind, DirectPayOrder, TopupInfo } from '../types'

export interface DirectPayStartArgs {
  kind: DirectPayKind
  paymentType: string
  topupInfo: TopupInfo | null | undefined
  /** Top-up amount (kind topup) */
  amount?: number
  /** Plan id (kind subscription) */
  planId?: number
}

export interface ActiveDirectPay {
  order: DirectPayOrder
  args: DirectPayStartArgs
}

/**
 * Start an official WeChat Pay / Alipay payment. QR scene: keeps the order so
 * the caller shows DirectPayDialog. Mobile scene: opens the provider's page.
 */
export function useDirectPayment() {
  const [active, setActive] = useState<ActiveDirectPay | null>(null)
  const [starting, setStarting] = useState(false)

  const start = useCallback(async (args: DirectPayStartArgs) => {
    const scene = chooseDirectPayScene(
      args.topupInfo,
      args.paymentType,
      currentUserAgent()
    )
    setStarting(true)
    try {
      const response =
        args.kind === 'subscription'
          ? await requestDirectSubscription(args.paymentType, {
              plan_id: args.planId ?? 0,
              scene,
            })
          : await requestDirectTopUp(args.paymentType, {
              amount: Math.floor(args.amount ?? 0),
              scene,
            })
      if (!isApiSuccess(response) || !response.data) {
        handleServerError(response, i18next.t('Payment request failed'))
        return false
      }
      const order = response.data
      if (order.pay_url) {
        toast.success(i18next.t('Redirecting to payment page...'))
        directPayNavigator.go(order.pay_url)
        return true
      }
      if (order.code_url) {
        setActive({ order, args })
        return true
      }
      handleServerError(response, i18next.t('Payment request failed'))
      return false
    } catch (error) {
      handleServerError(error, i18next.t('Payment request failed'))
      return false
    } finally {
      setStarting(false)
    }
  }, [])

  const close = useCallback(() => setActive(null), [])

  /** Create a fresh order with the same arguments (after expiry). */
  const retry = useCallback(async () => {
    if (!active) return false
    const args = active.args
    setActive(null)
    return start(args)
  }, [active, start])

  return { active, starting, start, close, retry }
}

const RETURN_POLL_ATTEMPTS = 8

/**
 * After a mobile payment the provider sends the browser back to
 * /wallet?direct_trade_no=...; confirm the order a few times, report the
 * result, then drop the query parameter.
 */
export function useDirectPayReturn(
  tradeNo: string | undefined,
  onPaid: () => void,
  pollIntervalMs = 2500
) {
  const handled = useRef<string | null>(null)
  const onPaidRef = useRef(onPaid)
  onPaidRef.current = onPaid

  useEffect(() => {
    if (!tradeNo || handled.current === tradeNo) return
    handled.current = tradeNo
    let cancelled = false

    const run = async () => {
      for (let attempt = 0; attempt < RETURN_POLL_ATTEMPTS; attempt++) {
        if (cancelled) return
        try {
          const response = await getDirectPayStatus(tradeNo)
          const status = response.data?.status
          if (status === 'success') {
            toast.success(
              response.data?.kind === 'subscription'
                ? i18next.t('Subscription purchased successfully')
                : i18next.t('Payment successful')
            )
            onPaidRef.current()
            return
          }
          if (status === 'failed' || status === 'expired') {
            toast.error(i18next.t('Payment was not completed'))
            return
          }
        } catch {
          // keep trying; the final message below covers persistent errors
        }
        await new Promise((resolve) => setTimeout(resolve, pollIntervalMs))
      }
      if (!cancelled) {
        toast.info(
          i18next.t(
            'Payment is still being confirmed. Your balance will update automatically once it completes.'
          )
        )
      }
    }

    void run().finally(() => {
      if (typeof window !== 'undefined') {
        const url = new URL(window.location.href)
        url.searchParams.delete('direct_trade_no')
        window.history.replaceState({}, '', url.pathname + url.search)
      }
    })
    return () => {
      cancelled = true
    }
  }, [tradeNo, pollIntervalMs])
}
