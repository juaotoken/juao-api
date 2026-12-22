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
import type { CommonLogFilters } from '@/features/usage-logs/types'

import type { ExportFilters } from '../types'

/**
 * Convert usage-logs filter state into the export API payload.
 *
 * `logType` is the string value used by the logs route (`'0'` = all types),
 * which already matches the backend integer enum.
 */
export function convertToExportFilters(
  filters: CommonLogFilters,
  logType: string
): ExportFilters {
  return {
    log_type: Number(logType) || 0,
    start_timestamp: filters.startTime
      ? Math.floor(filters.startTime.getTime() / 1000)
      : 0,
    end_timestamp: filters.endTime
      ? Math.floor(filters.endTime.getTime() / 1000)
      : 0,
    model_name: filters.model,
    token_name: filters.token,
    group: filters.group,
    request_id: filters.requestId,
    upstream_request_id: filters.upstreamRequestId,
    quota_filter: filters.quota,
    output_filter: filters.output,
    ip: filters.ip,
    user_agent: filters.userAgent,
  }
}
