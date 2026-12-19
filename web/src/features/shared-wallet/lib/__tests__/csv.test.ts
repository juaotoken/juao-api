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

import { usageToCsv } from '../csv'

describe('member usage CSV export', () => {
  test('one row per item with account type, formatted amount and raw quota', () => {
    const csv = usageToCsv(
      [
        {
          user_id: 2,
          username: 'alice',
          model_name: 'gpt-x',
          bucket: '2026-12-18',
          is_owner: false,
          requests: 3,
          tokens: 120,
          quota: 500,
        },
      ],
      (quota) => `¥${quota / 100}`
    )
    expect(csv.split('\n')).toEqual([
      'date,account,account_type,model,requests,tokens,amount,quota',
      '2026-12-18,alice,member,gpt-x,3,120,¥5,500',
    ])
  })

  test('primary account rows are marked as owner and fields are escaped', () => {
    const csv = usageToCsv(
      [
        {
          user_id: 1,
          username: 'a,"b"',
          model_name: 'm',
          bucket: '2026-12',
          is_owner: true,
          requests: 1,
          tokens: 0,
          quota: 0,
        },
      ],
      String
    )
    expect(csv.split('\n')[1]).toBe('2026-12,"a,""b""",owner,m,1,0,0,0')
  })
})
