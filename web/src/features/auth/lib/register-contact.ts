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
import type { SystemStatus } from '../types'

/**
 * Address to show on the sign-in page, or null when the notice should be
 * hidden: it only appears while self-service registration is disabled and an
 * address is configured (admin: 基础认证 →「申请注册的邮箱地址」).
 */
export function registerContactEmailFromStatus(
  status:
    | Pick<SystemStatus, 'register_enabled' | 'register_contact_email'>
    | null
    | undefined
): string | null {
  if (status?.register_enabled !== false) return null
  const email = status.register_contact_email?.trim()
  return email ? email : null
}
