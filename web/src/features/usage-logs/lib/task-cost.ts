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
import { formatLogQuota } from '@/lib/format'

import type { TaskCost } from '../types'

const MISSING = '-'

/**
 * Undiscounted price of a task, or "-" for tasks whose cost was never recorded.
 */
export function formatTaskOriginalCost(cost?: TaskCost): string {
  if (!cost || !Number.isFinite(cost.original_quota)) return MISSING
  return formatLogQuota(cost.original_quota)
}

/**
 * The group ratio frozen into a task, rendered as a multiplier ("0.9×").
 * A ratio of exactly 1 means the task was charged at list price.
 */
export function formatTaskDiscount(cost?: TaskCost): string {
  if (!cost || !Number.isFinite(cost.discount) || cost.discount <= 0) {
    return MISSING
  }
  // Two decimals at most, without padding: 1 -> "1×", 0.9 -> "0.9×",
  // 0.85 -> "0.85×". Ratios are configured per group with at most two
  // decimals, so this never rounds away a real difference.
  const rounded = Math.round(cost.discount * 100) / 100
  return `${rounded}×`
}

/**
 * What the task actually charged. A refunded task keeps its original price but
 * shows 0 here.
 */
export function formatTaskConsumedCost(cost?: TaskCost): string {
  if (!cost || !Number.isFinite(cost.consumed_quota)) return MISSING
  return formatLogQuota(cost.consumed_quota)
}
