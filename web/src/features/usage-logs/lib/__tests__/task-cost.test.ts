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
import assert from 'node:assert/strict'

import { describe, test } from 'vitest'

import {
  formatTaskConsumedCost,
  formatTaskDiscount,
  formatTaskOriginalCost,
} from '../task-cost'

describe('task cost formatting', () => {
  test('renders the recorded original price and charge', () => {
    const cost = { original_quota: 1000, discount: 0.9, consumed_quota: 900 }

    assert.equal(formatTaskOriginalCost(cost), '$0.002')
    assert.equal(formatTaskConsumedCost(cost), '$0.0018')
  })

  test('renders a fractional discount as a multiplier without trailing zeros', () => {
    assert.equal(
      formatTaskDiscount({
        original_quota: 1000,
        discount: 0.9,
        consumed_quota: 900,
      }),
      '0.9×'
    )
  })

  test('keeps two decimals for discounts that need them', () => {
    assert.equal(
      formatTaskDiscount({
        original_quota: 1000,
        discount: 0.85,
        consumed_quota: 850,
      }),
      '0.85×'
    )
  })

  test('renders list price without trailing decimals', () => {
    assert.equal(
      formatTaskDiscount({
        original_quota: 1000,
        discount: 1,
        consumed_quota: 1000,
      }),
      '1×'
    )
  })

  test('falls back to a dash for tasks without recorded cost', () => {
    assert.equal(formatTaskOriginalCost(undefined), '-')
    assert.equal(formatTaskDiscount(undefined), '-')
    assert.equal(formatTaskConsumedCost(undefined), '-')
  })

  test('shows a zero charge for a refunded task while keeping the original', () => {
    const refunded = { original_quota: 2000, discount: 0.9, consumed_quota: 0 }

    assert.notEqual(formatTaskOriginalCost(refunded), '-')
    assert.equal(formatTaskConsumedCost(refunded), '$0')
  })

  test('falls back to a dash for an unusable discount', () => {
    assert.equal(
      formatTaskDiscount({
        original_quota: 1000,
        discount: 0,
        consumed_quota: 1000,
      }),
      '-'
    )
  })
})
