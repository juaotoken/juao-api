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

import zh from '@/i18n/locales/zh.json'

import { balanceStat, memberRemaining, periodLabel } from '../display'

describe('periodLabel', () => {
  test('the monthly limit does not reuse the check-in wording', () => {
    const key = periodLabel({ period_type: 'month' })
    expect(zh.translation[key as keyof typeof zh.translation]).toBe('本月')
  })
})

describe('memberRemaining', () => {
  test('takes the smaller of the limited remainders and ignores unlimited ones', () => {
    expect(
      memberRemaining({ total_remaining: 500, period_remaining: 120 })
    ).toBe(120)
    expect(
      memberRemaining({ total_remaining: -1, period_remaining: 300 })
    ).toBe(300)
    expect(memberRemaining({ total_remaining: 0, period_remaining: -1 })).toBe(
      0
    )
  })

  test('no personal limit gives null', () => {
    expect(
      memberRemaining({ total_remaining: -1, period_remaining: -1 })
    ).toBeNull()
  })
})

describe('balanceStat', () => {
  test('a regular account shows its wallet balance', () => {
    expect(balanceStat({ quota: 0 }).label).toBe('Current Balance')
  })

  test('a shared-wallet member never sees the quota field as a balance', () => {
    const stat = balanceStat({
      quota: 999999,
      shared_wallet: { total_remaining: -1, period_remaining: -1 },
    })
    expect(stat.label).toBe('Remaining quota')
    expect(stat.value).toBe('Unlimited')
  })
})
