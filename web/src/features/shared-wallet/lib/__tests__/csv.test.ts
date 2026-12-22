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
import { usageToCsv } from '../csv'

const item: WalletUsageItem = {
  user_id: 2,
  username: 'alice',
  model_name: 'gpt-x',
  bucket: '2026-12-18',
  is_owner: false,
  requests: 3,
  tokens: 120,
  quota: 1_234_567,
  input_tokens: 100,
  output_tokens: 20,
  cache_read_tokens: 40,
  cache_write_tokens: 5,
}

const options = {
  currency: 'CNY',
  amountOf: (quota: number) => quota / 500_000,
}

describe('member usage CSV export', () => {
  test('header names the currency and the amount is a plain number', () => {
    const lines = usageToCsv([item], options).split('\n')
    expect(lines[0]).toBe(
      'date,account,account_type,model,requests,tokens,amount_CNY,quota,input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,cache_hit_rate'
    )
    expect(lines[1]).toBe(
      '2026-12-18,alice,member,gpt-x,3,120,2.469134,1234567,100,20,40,5,0.4000'
    )
  })

  test('primary account rows are marked as owner and quotes are escaped', () => {
    const csv = usageToCsv(
      [{ ...item, username: 'a,"b"', is_owner: true, quota: 0 }],
      options
    )
    expect(csv.split('\n')[1]).toBe(
      '2026-12-18,"a,""b""",owner,gpt-x,3,120,0.000000,0,100,20,40,5,0.4000'
    )
  })

  test('rows without input leave the hit rate empty', () => {
    const line = usageToCsv(
      [
        {
          ...item,
          input_tokens: 0,
          output_tokens: 120,
          cache_read_tokens: 0,
        },
      ],
      options
    ).split('\n')[1]
    expect(line.endsWith(',0,120,0,5,')).toBe(true)
  })

  test('usage recorded before the token breakdown existed stays blank instead of 0', () => {
    const line = usageToCsv(
      [
        {
          ...item,
          input_tokens: 0,
          output_tokens: 0,
          cache_read_tokens: 0,
          cache_write_tokens: 0,
        },
      ],
      options
    ).split('\n')[1]
    expect(line.split(',').slice(8)).toEqual(['', '', '', '', ''])
  })

  test.each(['=1+1', '+cmd', '-2', '@SUM(A1)', '\tx', '\rx'])(
    'a field starting with a formula character (%j) is neutralized',
    (username) => {
      const line = usageToCsv([{ ...item, username }], options).split('\n')[1]
      const field = line.split(',')[1]
      expect(field.replace(/^"/, '').startsWith("'")).toBe(true)
    }
  )
})
