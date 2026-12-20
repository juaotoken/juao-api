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

import { volcVideoFormat } from '../channel-type-config'

describe('Volcengine Video upstream protocol value', () => {
  test.each(['sls', 'tokease-openai-video', 'ark'])(
    'keeps the supported protocol %s as selected',
    (value) => {
      expect(volcVideoFormat(value)).toBe(value)
    }
  )

  test('shows the legacy openai-video value as the tokease protocol the backend uses', () => {
    expect(volcVideoFormat('openai-video')).toBe('tokease-openai-video')
  })

  test.each([undefined, '', 'unknown', 'ARK'])(
    'falls back to sls for the unsupported value %s',
    (value) => {
      expect(volcVideoFormat(value)).toBe('sls')
    }
  )
})
