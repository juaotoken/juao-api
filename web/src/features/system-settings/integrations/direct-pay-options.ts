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
import type { UpdateOptionRequest } from '../types'

/** Readable (non-secret) direct-pay options. All switches default to off. */
export interface DirectPaySettingsValues {
  WeChatPayEnabled: boolean
  WeChatPayH5Enabled: boolean
  WeChatPayMchID: string
  WeChatPayAppID: string
  WeChatPayCertSerialNo: string
  WeChatPayPublicKeyID: string
  AlipayEnabled: boolean
  AlipayWapEnabled: boolean
  AlipaySandbox: boolean
  AlipayAppID: string
}

/**
 * Write-only options: the server never returns keys ending in "Key", so they
 * start blank and are only sent when the administrator types a new value.
 */
export type DirectPaySecretKey =
  | 'WeChatPayMerchantPrivateKey'
  | 'WeChatPayPublicKey'
  | 'WeChatPayAPIv3Key'
  | 'AlipayAppPrivateKey'
  | 'AlipayPublicKey'

export type DirectPaySecrets = Partial<Record<DirectPaySecretKey, string>>

export const DIRECT_PAY_DEFAULTS: DirectPaySettingsValues = {
  WeChatPayEnabled: false,
  WeChatPayH5Enabled: false,
  WeChatPayMchID: '',
  WeChatPayAppID: '',
  WeChatPayCertSerialNo: '',
  WeChatPayPublicKeyID: '',
  AlipayEnabled: false,
  AlipayWapEnabled: false,
  AlipaySandbox: false,
  AlipayAppID: '',
}

const SECRET_KEYS: DirectPaySecretKey[] = [
  'WeChatPayMerchantPrivateKey',
  'WeChatPayPublicKey',
  'WeChatPayAPIv3Key',
  'AlipayAppPrivateKey',
  'AlipayPublicKey',
]

/** Option updates for the fields that changed plus any secret typed in. */
export function buildDirectPayOptionUpdates(
  saved: DirectPaySettingsValues,
  current: DirectPaySettingsValues,
  secrets: DirectPaySecrets
): UpdateOptionRequest[] {
  const updates: UpdateOptionRequest[] = []
  for (const key of Object.keys(current) as (keyof DirectPaySettingsValues)[]) {
    const value = current[key]
    const normalized = typeof value === 'string' ? value.trim() : value
    const previous = saved[key]
    if (
      normalized === (typeof previous === 'string' ? previous.trim() : previous)
    ) {
      continue
    }
    updates.push({ key, value: String(normalized) })
  }
  for (const key of SECRET_KEYS) {
    const value = secrets[key]?.trim()
    if (value) updates.push({ key, value })
  }
  return updates
}
