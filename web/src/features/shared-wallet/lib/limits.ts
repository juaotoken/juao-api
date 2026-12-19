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
  /** Limits the form was loaded from; untouched fields keep these exact values. */
  original?: WalletMemberLimits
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
    original: limits,
  }
}

/**
 * The display amount is rounded, so re-parsing an untouched field would drift
 * the stored quota. Keep the original value when the text was not edited.
 */
function resolveLimit(
  text: string,
  originalLimit: number | undefined
): number | null {
  if (originalLimit !== undefined && text === limitToInput(originalLimit)) {
    return originalLimit
  }
  return inputToLimit(text)
}

/** Form → API payload, or null when an amount is invalid. */
export function formToLimits(
  form: WalletLimitsForm
): WalletMemberLimits | null {
  const original = form.original
  const total = resolveLimit(form.total, original?.total_limit)
  let period: number | null = UNLIMITED
  if (form.periodType !== '') {
    const samePeriodType = original?.period_type === form.periodType
    period = resolveLimit(
      form.period,
      samePeriodType ? original?.period_limit : undefined
    )
  }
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
