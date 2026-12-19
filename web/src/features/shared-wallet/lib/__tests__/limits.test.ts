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

import { parseQuotaFromDollars } from '@/lib/format'

import {
  formToLimits,
  inputToLimit,
  limitToInput,
  limitsToForm,
} from '../limits'

describe('shared wallet limit conversion', () => {
  test('empty input means unlimited', () => {
    expect(inputToLimit('')).toBe(-1)
    expect(inputToLimit('   ')).toBe(-1)
  })

  test('negative or non-numeric input is rejected', () => {
    expect(inputToLimit('-5')).toBeNull()
    expect(inputToLimit('abc')).toBeNull()
    expect(inputToLimit('1e3')).toBeNull()
  })

  test('zero is a real limit that blocks all spending', () => {
    expect(inputToLimit('0')).toBe(0)
  })

  test('unlimited renders as an empty field and amounts round-trip', () => {
    expect(limitToInput(-1)).toBe('')
    const quota = parseQuotaFromDollars(30)
    expect(inputToLimit(limitToInput(quota))).toBe(quota)
  })

  test('period amount is ignored when no period is selected', () => {
    expect(
      formToLimits({ total: '10', periodType: '', period: 'not-a-number' })
    ).toEqual({
      total_limit: parseQuotaFromDollars(10),
      period_type: '',
      period_limit: -1,
    })
  })

  test('invalid period amount fails the whole form', () => {
    expect(
      formToLimits({ total: '', periodType: 'day', period: '-1' })
    ).toBeNull()
  })

  test('limits survive a form round-trip', () => {
    const limits = {
      total_limit: -1,
      period_type: 'month' as const,
      period_limit: parseQuotaFromDollars(300),
    }
    expect(formToLimits(limitsToForm(limits))).toEqual(limits)
  })

  test('unchanged non-integer limits keep their exact quota on save', () => {
    const limits = {
      total_limit: 1234567,
      period_type: 'day' as const,
      period_limit: 7654321,
    }
    const form = limitsToForm(limits)
    expect(formToLimits(form)).toEqual(limits)
  })

  test('a changed field is re-parsed while untouched ones stay exact', () => {
    const limits = {
      total_limit: 1234567,
      period_type: 'day' as const,
      period_limit: 7654321,
    }
    const form = { ...limitsToForm(limits), period: '10' }
    expect(formToLimits(form)).toEqual({
      total_limit: 1234567,
      period_type: 'day',
      period_limit: parseQuotaFromDollars(10),
    })
  })

  test('switching period type re-parses the period amount', () => {
    const limits = {
      total_limit: -1,
      period_type: 'day' as const,
      period_limit: 7654321,
    }
    const form = { ...limitsToForm(limits), periodType: 'month' as const }
    expect(formToLimits(form)?.period_limit).toBe(
      inputToLimit(limitToInput(7654321))
    )
  })
})
