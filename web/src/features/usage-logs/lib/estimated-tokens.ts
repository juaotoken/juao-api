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
import type { LogOtherData } from '../types'

/**
 * Locally estimated input tokens to show on a log without billed usage.
 *
 * The backend writes other.estimated_prompt_tokens only on error logs and
 * zero-usage consume logs. A log that already carries billed prompt tokens
 * shows those instead, so the estimate is hidden whenever prompt_tokens > 0.
 */
export function estimatedPromptTokens(
  promptTokens: number | undefined,
  other: Pick<LogOtherData, 'estimated_prompt_tokens'> | undefined
): number | null {
  if ((promptTokens ?? 0) > 0) return null
  const estimate = other?.estimated_prompt_tokens
  if (typeof estimate !== 'number' || !Number.isFinite(estimate)) return null
  return estimate > 0 ? estimate : null
}
