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
import { parseQuotaFromDollars, quotaUnitsToEditableAmount } from '@/lib/format'

import type { WalletMemberLimits, WalletPeriodType } from '../types'

/** Editable form state: amounts in the display currency, '' = unlimited. */
export interface WalletLimitsForm {
  total: string
  periodType: WalletPeriodType
  period: string
}

export const UNLIMITED = -1

/** Quota units → input text; unlimited (-1) becomes an empty field. */
export function limitToInput(limit: number): string {
  if (limit < 0) return ''
  return String(quotaUnitsToEditableAmount(limit))
}

/**
 * Input text → quota units. Empty means unlimited (-1).
 * Returns null for anything that is not a non-negative number.
 */
export function inputToLimit(value: string): number | null {
  const trimmed = value.trim()
  if (trimmed === '') return UNLIMITED
  if (!/^\d+(\.\d+)?$/.test(trimmed)) return null
  return parseQuotaFromDollars(Number(trimmed))
}

export function limitsToForm(limits: WalletMemberLimits): WalletLimitsForm {
  return {
    total: limitToInput(limits.total_limit),
    periodType: limits.period_type,
    period: limitToInput(limits.period_limit),
  }
}

/** Form → API payload, or null when an amount is invalid. */
export function formToLimits(
  form: WalletLimitsForm
): WalletMemberLimits | null {
  const total = inputToLimit(form.total)
  const period = form.periodType === '' ? UNLIMITED : inputToLimit(form.period)
  if (total === null || period === null) return null
  return {
    total_limit: total,
    period_type: form.periodType,
    period_limit: period,
  }
}

export const EMPTY_LIMITS_FORM: WalletLimitsForm = {
  total: '',
  periodType: '',
  period: '',
}
