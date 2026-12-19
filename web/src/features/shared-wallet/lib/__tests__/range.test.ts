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

import { beijingDate, beijingDayRange } from '../range'

describe('Beijing-time usage range', () => {
  test('picked dates become Beijing midnight boundaries, end inclusive', () => {
    expect(beijingDayRange('2026-12-01', '2026-12-18')).toEqual({
      start: Date.UTC(2026, 10, 30, 16) / 1000, // 2026-12-01 00:00 +08:00
      end: Date.UTC(2026, 11, 18, 16) / 1000, // 2026-12-19 00:00 +08:00
    })
  })

  test('a single day spans exactly 24 hours', () => {
    const range = beijingDayRange('2026-12-18', '2026-12-18')
    expect('end' in range && range.end - range.start).toBe(86400)
  })

  test('end before start is rejected', () => {
    expect(beijingDayRange('2026-12-18', '2026-12-01')).toEqual({
      error: 'end-before-start',
    })
  })

  test('ranges longer than 366 days are rejected', () => {
    expect(beijingDayRange('2025-01-01', '2026-01-02')).toEqual({
      error: 'too-long',
    })
    // exactly 366 days (end inclusive) is the maximum the backend accepts
    expect('start' in beijingDayRange('2025-01-01', '2026-01-01')).toBe(true)
  })

  test('malformed dates are rejected', () => {
    expect(beijingDayRange('', '2026-12-18')).toEqual({ error: 'invalid' })
  })

  test('today is taken in Beijing time regardless of the browser zone', () => {
    // 2026-12-18 17:30 UTC is already 2026-12-19 in Beijing.
    expect(beijingDate(new Date(Date.UTC(2026, 11, 18, 17, 30)))).toBe(
      '2026-12-19'
    )
    expect(beijingDate(new Date(Date.UTC(2026, 11, 18, 15, 59)))).toBe(
      '2026-12-18'
    )
  })
})
