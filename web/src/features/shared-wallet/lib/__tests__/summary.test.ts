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

import type { WalletUsageItem } from '../../types'
import { summarizeUsage } from '../summary'

const row = (
  user_id: number,
  username: string,
  model_name: string,
  quota: number,
  bucket = '2026-12-01'
): WalletUsageItem => ({
  user_id,
  username,
  model_name,
  bucket,
  is_owner: user_id === 1,
  requests: 1,
  tokens: 10,
  quota,
})

const rows = [
  row(2, 'alice', 'gpt', 100),
  row(2, 'alice', 'gpt', 50, '2026-12-02'),
  row(2, 'alice', 'kimi', 30),
  row(3, 'bob', 'gpt', 500),
  row(1, 'owner', 'kimi', 20),
]

describe('summarizeUsage', () => {
  test('grouping by member totals each account across days and models, largest first', () => {
    const result = summarizeUsage(rows, 'member')
    expect(result.map((r) => [r.username, r.quota, r.requests])).toEqual([
      ['bob', 500, 1],
      ['alice', 180, 3],
      ['owner', 20, 1],
    ])
    expect(result.every((r) => r.model_name === '' && r.bucket === '')).toBe(
      true
    )
    expect(result[2].is_owner).toBe(true)
  })

  test('grouping by model totals each model across accounts and days', () => {
    const result = summarizeUsage(rows, 'model')
    expect(result.map((r) => [r.model_name, r.quota, r.tokens])).toEqual([
      ['gpt', 650, 30],
      ['kimi', 50, 20],
    ])
    expect(result.every((r) => r.username === '')).toBe(true)
  })

  test('no rows gives an empty summary without mutating the input', () => {
    expect(summarizeUsage([], 'member')).toEqual([])
    summarizeUsage(rows, 'model')
    expect(rows[0].quota).toBe(100)
  })
})
