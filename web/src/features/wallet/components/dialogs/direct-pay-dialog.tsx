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
import { useQuery } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getDirectPayStatus } from '../../api'
import { PAYMENT_TYPES } from '../../constants'
import type { DirectPayKind, DirectPayOrder } from '../../types'

export const DIRECT_PAY_POLL_MS = 2500

interface DirectPayDialogProps {
  /** Open while an order is set */
  order: DirectPayOrder | null
  kind: DirectPayKind
  onOpenChange: (open: boolean) => void
  /** Called once when the order is confirmed paid */
  onPaid: (kind: DirectPayKind) => void
  /** Create a new order after expiry or failure */
  onRetry?: () => void
  pollIntervalMs?: number
}

function formatCountdown(seconds: number): string {
  const safe = Math.max(0, seconds)
  const minutes = Math.floor(safe / 60)
  const rest = safe % 60
  return `${String(minutes).padStart(2, '0')}:${String(rest).padStart(2, '0')}`
}

/**
 * QR code payment for the official WeChat Pay / Alipay channels. Polls the
 * order while open; the server also asks the provider, so a lost payment
 * notification still completes here.
 */
export function DirectPayDialog(props: DirectPayDialogProps) {
  const { t } = useTranslation()
  const order = props.order
  const open = order !== null
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000))
  const paidHandled = useRef<string | null>(null)

  const statusQuery = useQuery({
    queryKey: ['direct-pay-status', order?.trade_no],
    enabled: open,
    queryFn: async () =>
      requireServerSuccess(await getDirectPayStatus(order?.trade_no ?? ''))
        .data,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === undefined || status === 'pending'
        ? (props.pollIntervalMs ?? DIRECT_PAY_POLL_MS)
        : false
    },
    meta: { errorToast: false },
  })
  const status = statusQuery.data?.status ?? 'pending'

  useEffect(() => {
    if (!open) return
    const timer = window.setInterval(
      () => setNow(Math.floor(Date.now() / 1000)),
      1000
    )
    return () => window.clearInterval(timer)
  }, [open])

  useEffect(() => {
    if (!order || status !== 'success') return
    if (paidHandled.current === order.trade_no) return
    paidHandled.current = order.trade_no
    toast.success(
      props.kind === 'subscription'
        ? t('Subscription purchased successfully')
        : t('Payment successful')
    )
    props.onPaid(props.kind)
    props.onOpenChange(false)
  }, [order, status, props, t])

  if (!order) return null

  const isWeChat = order.payment_method === PAYMENT_TYPES.WECHAT
  const remaining = order.expire_at - now
  const ended =
    status === 'expired' ||
    status === 'failed' ||
    (status === 'pending' && remaining <= 0)

  return (
    <Dialog
      open={open}
      onOpenChange={props.onOpenChange}
      title={isWeChat ? t('WeChat Pay') : t('Alipay')}
      contentClassName='sm:max-w-sm'
      contentHeight='auto'
      bodyClassName='flex flex-col items-center gap-4'
    >
      <div className='text-center'>
        <div className='text-muted-foreground text-sm'>{t('Amount due')}</div>
        <div className='text-primary text-2xl font-bold'>¥{order.money}</div>
      </div>

      {ended ? (
        <Alert variant='destructive'>
          <AlertDescription>
            {status === 'failed'
              ? t('Payment failed. Please try again.')
              : t('This order has expired. Please create a new one.')}
          </AlertDescription>
        </Alert>
      ) : (
        <>
          <div
            className='rounded-lg border bg-white p-3'
            data-testid='direct-pay-qr'
          >
            <QRCodeSVG value={order.code_url ?? ''} size={200} />
          </div>
          <p className='text-muted-foreground text-center text-sm'>
            {isWeChat
              ? t('Open WeChat and scan the QR code to pay')
              : t('Open Alipay and scan the QR code to pay')}
          </p>
          <p className='text-muted-foreground text-xs' aria-live='polite'>
            {t('Expires in {{time}}', { time: formatCountdown(remaining) })}
          </p>
        </>
      )}

      {ended && props.onRetry && (
        <Button onClick={props.onRetry}>{t('Pay again')}</Button>
      )}
    </Dialog>
  )
}
