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
import type { WalletUsageItem } from '../types'
import { hasTokenBreakdown } from './summary'

/** Spreadsheet apps execute cells starting with these as formulas. */
const FORMULA_PREFIX = /^[=+\-@\t\r]/

function csvText(value: string): string {
  const safe = FORMULA_PREFIX.test(value) ? `'${value}` : value
  if (!/[",\n\r]/.test(safe)) return safe
  return `"${safe.replaceAll('"', '""')}"`
}

interface UsageCsvOptions {
  /** Currency label used in the amount header, e.g. CNY. */
  currency: string
  /** Quota units → amount in the display currency (unrounded number). */
  amountOf: (quota: number) => number
}

/**
 * Member usage summary → CSV (header + one line per item). Amounts are plain
 * numbers so spreadsheets can sum them; text fields are formula-safe.
 */
export function usageToCsv(
  items: WalletUsageItem[],
  options: UsageCsvOptions
): string {
  const lines = [
    `date,account,account_type,model,requests,tokens,amount_${csvText(options.currency)},quota,input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,cache_hit_rate`,
  ]
  for (const item of items) {
    // Usage recorded before the breakdown existed is unknown, not zero.
    const breakdown = (value: number) =>
      hasTokenBreakdown(item) ? String(value) : ''
    lines.push(
      [
        csvText(item.bucket),
        csvText(item.username),
        item.is_owner ? 'owner' : 'member',
        csvText(item.model_name),
        String(item.requests),
        String(item.tokens),
        options.amountOf(item.quota).toFixed(6),
        String(item.quota),
        breakdown(item.input_tokens),
        breakdown(item.output_tokens),
        breakdown(item.cache_read_tokens),
        breakdown(item.cache_write_tokens),
        item.input_tokens > 0
          ? (item.cache_read_tokens / item.input_tokens).toFixed(4)
          : '',
      ].join(',')
    )
  }
  return lines.join('\n')
}
