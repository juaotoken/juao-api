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
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

import { formatRemaining, formatUsedOfLimit, periodLabel } from '../lib/display'
import type { WalletMember } from '../types'

interface SharedWalletNoticeProps {
  sharedWallet: WalletMember | null | undefined
}

/** Shown on a member's wallet page: who pays, and the member's own limits. */
export function SharedWalletNotice(props: SharedWalletNoticeProps) {
  const { t } = useTranslation()
  const wallet = props.sharedWallet
  if (!wallet) return null

  return (
    <Alert>
      <AlertTitle>
        {wallet.owner_company
          ? t('Shared wallet of {{owner}} ({{company}})', {
              owner: wallet.owner_username,
              company: wallet.owner_company,
            })
          : t('Shared wallet of {{owner}}', { owner: wallet.owner_username })}
      </AlertTitle>
      <AlertDescription className='space-y-1'>
        <p>
          {t(
            'Your usage is paid from the primary account’s shared wallet, which it tops up and manages; its balance is not shown to members. You can keep using the service as long as the shared wallet has funds. If a request fails with “shared wallet balance is insufficient”, contact the primary account. The primary account can see your spending totals, but not your API keys, request content, IPs or logs.'
          )}
        </p>
        <p>
          {t('Total used')}:{' '}
          {formatUsedOfLimit(wallet.total_used, wallet.total_limit)}
          {' · '}
          {t('Total remaining')}: {formatRemaining(wallet.total_remaining)}
        </p>
        {wallet.period_type !== '' && (
          <p>
            {periodLabel(wallet)}:{' '}
            {formatUsedOfLimit(wallet.period_used, wallet.period_limit)}
            {' · '}
            {t('Remaining')}: {formatRemaining(wallet.period_remaining)}
          </p>
        )}
      </AlertDescription>
    </Alert>
  )
}
