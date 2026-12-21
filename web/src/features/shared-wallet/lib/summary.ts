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

/** How the consumption summary is grouped on the primary account page. */
export type UsageView = 'member' | 'model' | 'detail'

/**
 * Totals the per-day rows into one row per account (`member`) or per model
 * (`model`), largest amount first. The fields that were summed over are left
 * empty so the same table and CSV shape can be reused.
 */
export function summarizeUsage(
  items: WalletUsageItem[],
  by: 'member' | 'model'
): WalletUsageItem[] {
  const totals = new Map<string, WalletUsageItem>()
  for (const item of items) {
    const key = by === 'member' ? `u${item.user_id}` : `m${item.model_name}`
    const current = totals.get(key)
    if (current) {
      current.requests += item.requests
      current.tokens += item.tokens
      current.quota += item.quota
      current.input_tokens += item.input_tokens
      current.output_tokens += item.output_tokens
      current.cache_read_tokens += item.cache_read_tokens
      current.cache_write_tokens += item.cache_write_tokens
      continue
    }
    totals.set(key, {
      bucket: '',
      user_id: by === 'member' ? item.user_id : 0,
      username: by === 'member' ? item.username : '',
      is_owner: by === 'member' ? item.is_owner : false,
      model_name: by === 'model' ? item.model_name : '',
      requests: item.requests,
      tokens: item.tokens,
      quota: item.quota,
      input_tokens: item.input_tokens,
      output_tokens: item.output_tokens,
      cache_read_tokens: item.cache_read_tokens,
      cache_write_tokens: item.cache_write_tokens,
    })
  }
  return [...totals.values()].sort((a, b) => b.quota - a.quota)
}

/**
 * Share of input tokens served from cache, or null when the row has no input
 * breakdown (no input, or usage recorded before the breakdown existed).
 */
export function cacheHitRate(item: WalletUsageItem): number | null {
  if (!(item.input_tokens > 0)) return null
  return item.cache_read_tokens / item.input_tokens
}

/** Usage recorded before the breakdown existed only has the token total. */
export function hasTokenBreakdown(item: WalletUsageItem): boolean {
  return item.input_tokens + item.output_tokens > 0 || item.tokens === 0
}
