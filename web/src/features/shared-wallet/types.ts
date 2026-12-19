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

/** '' = no period limit, 'day' = resets daily, 'month' = resets monthly (Beijing time). */
export type WalletPeriodType = '' | 'day' | 'month'

/** Limits are quota units; -1 means unlimited. */
export interface WalletMemberLimits {
  total_limit: number
  period_type: WalletPeriodType
  period_limit: number
}

export interface WalletMember extends WalletMemberLimits {
  user_id: number
  owner_id: number
  total_used: number
  period_used: number
  period_start: number
  created_at: number
  updated_at: number
  username: string
  display_name: string
  owner_username: string
  /** Company name of the paid primary account */
  owner_company: string
  /** -1 = unlimited */
  period_remaining: number
  /** -1 = unlimited */
  total_remaining: number
}

export interface WalletUsageItem {
  user_id: number
  username: string
  model_name: string
  bucket: string
  /** Consumption of the primary account itself */
  is_owner: boolean
  requests: number
  tokens: number
  quota: number
}

export interface WalletCreditItem {
  id: number
  owner_id: number
  user_id: number
  username: string
  quota: number
  source: string
  created_at: number
}

export interface AdminUserWallet {
  member: WalletMember | null
  member_count: number
  company_name: string
}

export interface ApiResponse<T> {
  success: boolean
  message?: string
  data: T
}

export interface PageData<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}
