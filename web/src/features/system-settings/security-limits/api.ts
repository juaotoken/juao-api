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
import { api } from '@/lib/api'

import type {
  ApiResponse,
  AuditRow,
  LimitState,
  LimitUpdate,
  LookupResult,
  SecurityLimitsOverview,
  SessionView,
} from './types'

const BASE = '/api/security_limits'

export async function getSecurityLimits(): Promise<
  ApiResponse<SecurityLimitsOverview>
> {
  const res = await api.get(BASE)
  return res.data
}

export async function updateSecurityLimit(
  update: LimitUpdate
): Promise<ApiResponse> {
  const res = await api.put(BASE, update)
  return res.data
}

export async function resetSecurityLimit(group: string): Promise<ApiResponse> {
  const res = await api.post(`${BASE}/reset`, { group })
  return res.data
}

export async function getBlockedSubjects(
  limit: string
): Promise<ApiResponse<LimitState[]>> {
  const res = await api.get(`${BASE}/blocked`, { params: { limit } })
  return res.data
}

export async function lookupSubject(
  q: string
): Promise<ApiResponse<LookupResult>> {
  const res = await api.get(`${BASE}/lookup`, { params: { q } })
  return res.data
}

export async function unblockSubject(body: {
  ip?: string
  user_id?: number
  marks?: string[]
}): Promise<ApiResponse<LimitState[]>> {
  const res = await api.post(`${BASE}/unblock`, body)
  return res.data
}

export async function getUserSessions(
  userId: number
): Promise<ApiResponse<SessionView[]>> {
  const res = await api.get(`${BASE}/users/${userId}/sessions`)
  return res.data
}

export async function revokeUserSessions(
  userId: number,
  body: { sids?: string[]; keep_latest?: number }
): Promise<ApiResponse<{ revoked: number }>> {
  const res = await api.post(`${BASE}/users/${userId}/sessions/revoke`, body)
  return res.data
}

export async function getSecurityLimitAudits(): Promise<
  ApiResponse<AuditRow[]>
> {
  const res = await api.get(`${BASE}/audits`)
  return res.data
}
