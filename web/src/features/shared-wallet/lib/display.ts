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
import { t } from 'i18next'

import { formatQuota } from '@/lib/format'

import type { WalletMember } from '../types'

/** "¥12.00 / ¥50.00" style used / limit text; unlimited shows "Unlimited". */
export function formatUsedOfLimit(used: number, limit: number): string {
  if (limit < 0) return `${formatQuota(used)} / ${t('Unlimited')}`
  return `${formatQuota(used)} / ${formatQuota(limit)}`
}

export function periodLabel(member: Pick<WalletMember, 'period_type'>): string {
  if (member.period_type === 'day') return t('Today')
  if (member.period_type === 'month') return t('Current month')
  return t('No period limit')
}

/** Remaining amount, or "Unlimited" when -1. */
export function formatRemaining(remaining: number): string {
  return remaining < 0 ? t('Unlimited') : formatQuota(remaining)
}

/**
 * A member's own remaining allowance: the smaller of the total and period
 * remainders, or null when neither is limited. Members never see the shared
 * wallet balance itself.
 */
export function memberRemaining(
  member: Pick<WalletMember, 'total_remaining' | 'period_remaining'>
): number | null {
  const limited = [member.total_remaining, member.period_remaining].filter(
    (value) => value >= 0
  )
  return limited.length > 0 ? Math.min(...limited) : null
}

interface BalanceHolder {
  quota?: number
  shared_wallet?: Pick<
    WalletMember,
    'total_remaining' | 'period_remaining'
  > | null
}

/**
 * Label, value and hint for the "balance" stat. Shared-wallet members see
 * their own remaining allowance (or "Unlimited"); everyone else sees their
 * wallet balance.
 */
export function balanceStat(user: BalanceHolder | null | undefined): {
  label: string
  value: string
  description: string
} {
  if (user?.shared_wallet) {
    const remaining = memberRemaining(user.shared_wallet)
    return {
      label: t('Remaining quota'),
      value: remaining === null ? t('Unlimited') : formatQuota(remaining),
      description: t('Your own allowance; the primary account pays'),
    }
  }
  return {
    label: t('Current Balance'),
    value: formatQuota(user?.quota ?? 0),
    description: t('Remaining quota'),
  }
}
