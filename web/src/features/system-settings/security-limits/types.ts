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
export type RateRule = {
  enabled: boolean
  count: number
  duration: number
}

export type LimitSource = 'override' | 'env' | 'default'

export type LimitGroup = {
  id: string
  kind: 'rate' | 'session' | 'health_check'
  subject?: 'ip' | 'user'
  rule?: RateRule
  baseline?: RateRule
  values?: Record<string, number | boolean | string>
  defaults?: Record<string, number | boolean>
  source: LimitSource
  modified_by?: string
  modified_at?: number
  blocked?: number
}

export type FixedLimit = {
  id: string
  subject: 'ip' | 'user'
  count: number
  duration: number
}

export type LimitsRange = {
  min_count: number
  max_count: number
  min_duration: number
  max_duration: number
}

export type SecurityLimitsOverview = {
  redis_configured: boolean
  redis_reachable: boolean
  read_only: boolean
  limits: LimitGroup[]
  fixed_limits: FixedLimit[]
  limits_range: LimitsRange
}

export type LimitState = {
  mark: string
  subject: string
  count: number
  max: number
  reset_in: number
  blocked: boolean
  users?: string[] | null
}

export type IPLookup = {
  type: 'ip'
  ip: string
  states: LimitState[]
  users?: string[] | null
}

export type UserLookup = {
  type: 'user'
  user: { id: number; username: string; display_name: string; status: number }
  states: LimitState[]
  sessions: {
    active: number
    active_limit: number
    issued: number
    issuance_limit: number
    issuance_window: number
  }
}

export type LookupResult = IPLookup | UserLookup

export type SessionView = {
  sid: string
  login_method: string
  ip: string
  user_agent: string
  created_at: number
  last_active_at: number
  expires_at: number
}

export type AuditRow = {
  id: number
  username: string
  created_at: number
  action: string
  content: string
}

export type LimitUpdate = {
  group: string
  enabled?: boolean
  count?: number
  duration?: number
  active?: number
  issuance?: number
  issuance_window?: number
  exempt?: boolean
  confirm_risk?: boolean
}

export type ApiResponse<T = unknown> = {
  success: boolean
  message?: string
  code?: string
  data?: T
}
