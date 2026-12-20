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
import { expect, test } from 'vitest'

import { isRiskyCriticalChange } from '../lib/limits'

const baseline = { enabled: true, count: 20, duration: 1200 }

test('turning the critical limit off is risky', () => {
  expect(
    isRiskyCriticalChange('CT', baseline, { enabled: false, count: 20 })
  ).toBe(true)
})

test('raising the critical limit above ten times its default is risky', () => {
  expect(
    isRiskyCriticalChange('CT', baseline, { enabled: true, count: 200 })
  ).toBe(false)
  expect(
    isRiskyCriticalChange('CT', baseline, { enabled: true, count: 201 })
  ).toBe(true)
})

test('changes to other limits never need the risk confirmation', () => {
  expect(
    isRiskyCriticalChange('GA', baseline, { enabled: false, count: 1 })
  ).toBe(false)
})
