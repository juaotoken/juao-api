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
  AdminUserWallet,
  ApiResponse,
  PageData,
  WalletCreditItem,
  WalletMember,
  WalletMemberLimits,
  WalletUsageItem,
} from './types'

// ---- Primary account (owner) ----

export async function getWalletMembers(): Promise<ApiResponse<WalletMember[]>> {
  const res = await api.get('/api/user/wallet-members')
  return res.data
}

export async function updateWalletMemberLimits(
  memberId: number,
  limits: WalletMemberLimits
): Promise<ApiResponse<null>> {
  const res = await api.put(`/api/user/wallet-members/${memberId}`, limits)
  return res.data
}

export async function getWalletMemberUsage(params: {
  start: number
  end: number
  granularity: 'day' | 'month'
  memberId?: number
}): Promise<ApiResponse<WalletUsageItem[]>> {
  const res = await api.get('/api/user/wallet-members/usage', {
    params: {
      start: params.start,
      end: params.end,
      granularity: params.granularity,
      member_id: params.memberId || undefined,
    },
  })
  return res.data
}

export async function getWalletMemberCredits(params: {
  page: number
  pageSize: number
}): Promise<ApiResponse<PageData<WalletCreditItem>>> {
  const res = await api.get('/api/user/wallet-members/credits', {
    params: { p: params.page, page_size: params.pageSize },
  })
  return res.data
}

// ---- Administrator ----

export async function getAdminUserWallet(
  userId: number
): Promise<ApiResponse<AdminUserWallet>> {
  const res = await api.get(`/api/user/${userId}/wallet`)
  return res.data
}

export async function bindAdminUserWallet(
  userId: number,
  ownerUsername: string,
  limits: WalletMemberLimits
): Promise<ApiResponse<null>> {
  const res = await api.post(`/api/user/${userId}/wallet`, {
    owner_username: ownerUsername,
    ...limits,
  })
  return res.data
}

export async function updateAdminUserWallet(
  userId: number,
  limits: WalletMemberLimits
): Promise<ApiResponse<null>> {
  const res = await api.put(`/api/user/${userId}/wallet`, limits)
  return res.data
}

export async function setAdminUserCompany(
  userId: number,
  companyName: string
): Promise<ApiResponse<null>> {
  const res = await api.put(`/api/user/${userId}/company`, {
    company_name: companyName,
  })
  return res.data
}

export async function unbindAdminUserWallet(
  userId: number
): Promise<ApiResponse<null>> {
  const res = await api.delete(`/api/user/${userId}/wallet`)
  return res.data
}
