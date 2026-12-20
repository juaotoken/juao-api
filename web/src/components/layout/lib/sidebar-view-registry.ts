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
import type { TFunction } from 'i18next'

import { SYSTEM_SETTINGS_VIEW } from '../config/system-settings.config'
import type { NavGroup, NavItem, SidebarView } from '../types'

/**
 * Registered nested sidebar views.
 *
 * Each entry describes a contextual sidebar that replaces the root
 * navigation when the user enters that workspace (Vercel-style
 * "drill-in" pattern). Add new entries here to register a new view.
 *
 * Match priority is array order; the first matching `pathPattern` wins.
 */
const SIDEBAR_VIEWS: readonly SidebarView[] = [SYSTEM_SETTINGS_VIEW]

/**
 * Resolve the active nested view for the given path.
 *
 * @returns Matching {@link SidebarView}, or `null` when the root
 *          navigation should be displayed.
 */
export function resolveSidebarView(pathname: string): SidebarView | null {
  return SIDEBAR_VIEWS.find((view) => view.pathPattern.test(pathname)) ?? null
}

/**
 * Backwards-compatible helper for consumers (e.g. command palette) that
 * just need the navigation groups for the current path, without caring
 * about the view metadata.
 *
 * @returns Nav groups for the matched view, or `null` if no nested view
 *          matches (callers should then fall back to root nav groups).
 */
export function getNavGroupsForPath(
  pathname: string,
  t: TFunction
): NavGroup[] | null {
  const view = resolveSidebarView(pathname)
  return view ? view.getNavGroups(t) : null
}

/**
 * Keeps only the allowed links of a nested view for users below the view's
 * restriction role, dropping groups and collapsibles that end up empty.
 */
export function restrictNavGroups(
  groups: NavGroup[],
  allowedUrls: string[]
): NavGroup[] {
  const allowed = (url: unknown) =>
    typeof url === 'string' && allowedUrls.includes(url)
  const restrictItem = (item: NavItem): NavItem[] => {
    if (item.type === 'chat-presets') return []
    if (item.items) {
      const items = item.items.filter((sub) => allowed(sub.url))
      return items.length > 0 ? [{ ...item, items }] : []
    }
    return allowed(item.url) ? [item] : []
  }
  return groups
    .map((group) => ({ ...group, items: group.items.flatMap(restrictItem) }))
    .filter((group) => group.items.length > 0)
}
