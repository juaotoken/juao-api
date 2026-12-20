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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { toast } from 'sonner'

import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  getBlockedSubjects,
  getSecurityLimitAudits,
  getSecurityLimits,
  getUserSessions,
  lookupSubject,
  resetSecurityLimit,
  revokeUserSessions,
  unblockSubject,
  updateSecurityLimit,
} from './api'
import type { LimitUpdate } from './types'

const KEY = ['security-limits'] as const

export function useSecurityLimits() {
  return useQuery({
    queryKey: [...KEY, 'overview'],
    queryFn: async () => requireServerSuccess(await getSecurityLimits()).data,
  })
}

export function useSecurityLimitAudits() {
  return useQuery({
    queryKey: [...KEY, 'audits'],
    queryFn: async () =>
      requireServerSuccess(await getSecurityLimitAudits()).data ?? [],
  })
}

export function useBlockedSubjects(limit: string, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, 'blocked', limit],
    queryFn: async () =>
      requireServerSuccess(await getBlockedSubjects(limit)).data ?? [],
    enabled,
  })
}

export function useLookupSubject(query: string) {
  return useQuery({
    queryKey: [...KEY, 'lookup', query],
    queryFn: async () => requireServerSuccess(await lookupSubject(query)).data,
    enabled: query !== '',
  })
}

export function useUserSessions(userId: number, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, 'sessions', userId],
    queryFn: async () =>
      requireServerSuccess(await getUserSessions(userId)).data ?? [],
    enabled,
  })
}

function useRefreshAll() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: KEY })
}

/**
 * Saves one limit group. Resolves to 'risk' when the server asks for an
 * explicit confirmation instead of saving.
 */
export function useUpdateSecurityLimit() {
  const refresh = useRefreshAll()
  return useMutation({
    mutationFn: async (update: LimitUpdate) => {
      const res = await updateSecurityLimit(update)
      if (res.code === 'risk_confirmation_required') return 'risk' as const
      requireServerSuccess(res)
      return 'saved' as const
    },
    onSuccess: (result) => {
      if (result === 'saved') {
        toast.success(i18next.t('Limit saved'))
        void refresh()
      }
    },
    onError: (error: Error) => {
      handleServerError(error, i18next.t('Failed to save limit'))
    },
  })
}

export function useResetSecurityLimit() {
  const refresh = useRefreshAll()
  return useMutation({
    mutationFn: async (group: string) =>
      requireServerSuccess(await resetSecurityLimit(group)),
    onSuccess: () => {
      toast.success(i18next.t('Default restored'))
      void refresh()
    },
    onError: (error: Error) => {
      handleServerError(error, i18next.t('Failed to restore default'))
    },
  })
}

export function useUnblockSubject() {
  const refresh = useRefreshAll()
  return useMutation({
    mutationFn: async (body: {
      ip?: string
      user_id?: number
      marks?: string[]
    }) => requireServerSuccess(await unblockSubject(body)),
    onSuccess: () => {
      toast.success(i18next.t('Limit cleared'))
      void refresh()
    },
    onError: (error: Error) => {
      handleServerError(error, i18next.t('Failed to clear limit'))
    },
  })
}

export function useRevokeUserSessions(userId: number) {
  const refresh = useRefreshAll()
  return useMutation({
    mutationFn: async (body: { sids?: string[]; keep_latest?: number }) =>
      requireServerSuccess(await revokeUserSessions(userId, body)).data,
    onSuccess: (data) => {
      toast.success(
        i18next.t('Revoked {{count}} sessions', { count: data?.revoked ?? 0 })
      )
      void refresh()
    },
    onError: (error: Error) => {
      handleServerError(error, i18next.t('Failed to revoke sessions'))
    },
  })
}
