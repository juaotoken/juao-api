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
  getWaffoPancakeUnitPricePreview,
  isValidWaffoPancakeUnitPrice,
} from '../waffo-pancake-unit-price'

describe('Waffo Pancake unit price', () => {
  test('accepts positive finite prices within the business range', () => {
    for (const price of [0.1428571, 1, 10]) {
      assert.equal(isValidWaffoPancakeUnitPrice(price), true, String(price))
    }
  })

  test('rejects zero, negative, NaN, Infinity and out-of-range prices', () => {
    for (const price of [0, -0.14, Number.NaN, Infinity, -Infinity, 10.01]) {
      assert.equal(isValidWaffoPancakeUnitPrice(price), false, String(price))
    }
  })

  test('previews 1 USD ≈ 7 CNY and 70 → 10.00 for the 1/7 unit price', () => {
    const preview = getWaffoPancakeUnitPricePreview(0.1428571)
    assert.ok(preview)
    assert.equal(preview.exampleUsdAmount, '10.00')
    assert.ok(Math.abs(preview.siteUnitsPerUsd - 7) < 0.0001)
  })

  test('preview returns null for an invalid price', () => {
    assert.equal(getWaffoPancakeUnitPricePreview(0), null)
    assert.equal(getWaffoPancakeUnitPricePreview(Number.NaN), null)
  })
})
