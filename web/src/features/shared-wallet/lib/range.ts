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

/** The backend buckets shared-wallet usage by Beijing time (UTC+8, no DST). */
const BEIJING_OFFSET_SECONDS = 8 * 3600
const DAY_SECONDS = 86400
export const MAX_RANGE_DAYS = 366

export type DayRangeError = 'invalid' | 'end-before-start' | 'too-long'

/** 'YYYY-MM-DD' → Unix seconds of that day's 00:00 in Beijing, or null. */
function beijingMidnight(date: string): number | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!match) return null
  const utcMidnight =
    Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])) / 1000
  return utcMidnight - BEIJING_OFFSET_SECONDS
}

/** Picked dates (end inclusive) → [start, end) in Unix seconds, Beijing days. */
export function beijingDayRange(
  startDate: string,
  endDate: string
): { start: number; end: number } | { error: DayRangeError } {
  const start = beijingMidnight(startDate)
  const endDay = beijingMidnight(endDate)
  if (start === null || endDay === null) return { error: 'invalid' }
  if (endDay < start) return { error: 'end-before-start' }
  const end = endDay + DAY_SECONDS
  if (end - start > MAX_RANGE_DAYS * DAY_SECONDS) return { error: 'too-long' }
  return { start, end }
}

/** The Beijing calendar date ('YYYY-MM-DD') of an instant. */
export function beijingDate(now: Date): string {
  return new Date(now.getTime() + BEIJING_OFFSET_SECONDS * 1000)
    .toISOString()
    .slice(0, 10)
}
