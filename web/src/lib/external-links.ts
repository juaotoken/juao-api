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

/**
 * 钜敖创意中心的默认地址。实际地址由管理员在「系统信息 → 创意中心 URL」配置，
 * 经 /api/status 的 creative_center_url 下发。
 */
export const DEFAULT_CREATIVE_CENTER_URL = 'https://creative.juaotoken.com'

/**
 * The Creative Center address from /api/status. Empty (after trimming) means
 * the administrator hid the entries; a backend that predates the setting
 * omits the field, which falls back to the default address.
 */
export function creativeCenterUrlFromStatus(
  status: Record<string, unknown> | null | undefined
): string {
  const configured = status?.creative_center_url
  if (typeof configured === 'string') return configured.trim()
  return DEFAULT_CREATIVE_CENTER_URL
}

/** Whether a nav URL points outside the app (absolute http/https). */
export function isExternalUrl(url: string | undefined): boolean {
  return !!url && /^https?:\/\//i.test(url)
}
