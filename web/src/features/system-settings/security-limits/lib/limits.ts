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
import type { RateRule } from '../types'

export const ACCESS_LIMITS_PATH = '/system-settings/security/access-limits'

type LimitMeta = {
  titleKey: string
  effectKey: string
  section: 'account' | 'frequency'
}

/** Display metadata per configurable limit; keys are i18n source strings. */
export const LIMIT_META: Record<string, LimitMeta> = {
  CT: {
    titleKey: 'Critical endpoint rate limit',
    effectKey:
      'Counted per IP. Login, two-factor login, password reset, viewing token keys and payments return 429 when exceeded. Also caps account security actions per user.',
    section: 'account',
  },
  session: {
    titleKey: 'Login session limits',
    effectKey:
      'Counted per user. Login returns 409 when active sessions reach the cap, and 429 when too many sessions were issued in the window.',
    section: 'account',
  },
  GA: {
    titleKey: 'Global API rate limit',
    effectKey: 'Counted per IP. Every /api request returns 429 when exceeded.',
    section: 'frequency',
  },
  health_check: {
    titleKey: 'Health check exemption',
    effectKey:
      'When on, GET and HEAD /api/status are not counted by the global API rate limit, so load balancer probes never get 429.',
    section: 'frequency',
  },
  GW: {
    titleKey: 'Global web rate limit',
    effectKey:
      'Counted per IP. Web pages and static files return 429 when exceeded.',
    section: 'frequency',
  },
  SR: {
    titleKey: 'Search rate limit',
    effectKey:
      'Counted per user. Token and log searches return 429 when exceeded.',
    section: 'frequency',
  },
  EX: {
    titleKey: 'Export rate limit',
    effectKey:
      'Counted per user. Log export submissions return 429 when exceeded.',
    section: 'frequency',
  },
  UQ: {
    titleKey: 'Usage query rate limit',
    effectKey: 'Counted per user. /v1/usage queries return 429 when exceeded.',
    section: 'frequency',
  },
}

/** Labels for limiter marks shown in lookup results. */
export const MARK_LABELS: Record<string, string> = {
  CT: 'Critical endpoint rate limit',
  GA: 'Global API rate limit',
  GW: 'Global web rate limit',
  SR: 'Search rate limit',
  EX: 'Export rate limit',
  UQ: 'Usage query rate limit',
  'UC:account-security': 'Account security actions',
  'UC:security-verification': 'Security verification',
  'UC:access-token': 'Access token generation',
  'UC:aff-transfer': 'Referral credit transfer',
  EV: 'Email verification code',
  UP: 'Asset upload',
  DW: 'Asset download',
}

/** Limits that cannot be switched off (they have no switch in the backend). */
export const ALWAYS_ON_LIMITS = ['EX', 'UQ']

/**
 * Weakening the critical limit removes the only brute-force guard on login,
 * so turning it off or raising it above ten times its default needs a second
 * confirmation.
 */
export function isRiskyCriticalChange(
  id: string,
  baseline: RateRule | undefined,
  next: Pick<RateRule, 'enabled' | 'count'>
): boolean {
  if (id !== 'CT' || !baseline) return false
  return !next.enabled || next.count > baseline.count * 10
}

export function isIntegerInRange(
  value: number,
  min: number,
  max: number
): boolean {
  return Number.isInteger(value) && value >= min && value <= max
}
