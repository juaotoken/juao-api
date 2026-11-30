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

import { getAssetExpiry } from '../constants'

const DAY = 86400
const NOW = 1_800_000_000

describe('asset expiry', () => {
  test('an expires_at of 0 means the asset is kept forever', () => {
    expect(getAssetExpiry(0, NOW)).toEqual({ kind: 'never' })
  })

  test('rounds the remaining time up to whole days', () => {
    expect(getAssetExpiry(NOW + 3 * DAY, NOW)).toEqual({
      kind: 'days',
      days: 3,
    })
    expect(getAssetExpiry(NOW + 2 * DAY + 1, NOW)).toEqual({
      kind: 'days',
      days: 3,
    })
  })

  test('less than one day left is reported as expiring today', () => {
    expect(getAssetExpiry(NOW + 3600, NOW)).toEqual({ kind: 'today' })
  })

  test('a past expiry awaiting the hourly cleanup is reported as expiring today', () => {
    expect(getAssetExpiry(NOW - 10, NOW)).toEqual({ kind: 'today' })
  })
})
