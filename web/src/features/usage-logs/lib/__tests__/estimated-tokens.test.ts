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

import { estimatedPromptTokens } from '../estimated-tokens'

describe('estimatedPromptTokens', () => {
  test('returns the estimate when the log has no billed prompt tokens', () => {
    expect(estimatedPromptTokens(0, { estimated_prompt_tokens: 3210 })).toBe(
      3210
    )
  })

  test('hides the estimate when billed prompt tokens exist', () => {
    expect(
      estimatedPromptTokens(500, { estimated_prompt_tokens: 3210 })
    ).toBeNull()
  })

  test.each<[{ estimated_prompt_tokens?: number } | undefined, string]>([
    [undefined, 'missing other'],
    [{}, 'no estimate recorded'],
    [{ estimated_prompt_tokens: 0 }, 'zero estimate'],
    [{ estimated_prompt_tokens: Number.NaN }, 'non-finite estimate'],
  ])('returns null for %o (%s)', (other, _case) => {
    expect(estimatedPromptTokens(undefined, other)).toBeNull()
  })
})
