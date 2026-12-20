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
import { Settings } from 'lucide-react'
import { expect, test } from 'vitest'

import type { NavGroup } from '../../types'
import { restrictNavGroups } from '../sidebar-view-registry'

const groups: NavGroup[] = [
  {
    id: 'system-administration',
    title: 'System Administration',
    items: [
      {
        title: 'Site & Branding',
        icon: Settings,
        items: [{ title: 'System info', url: '/system-settings/site/info' }],
      },
      {
        title: 'Security & Limits',
        icon: Settings,
        items: [
          {
            title: 'Access limits',
            url: '/system-settings/security/access-limits',
          },
          { title: 'SSRF', url: '/system-settings/security/ssrf' },
        ],
      },
    ],
  },
]

test('restricted users see only the allowed links and their parents', () => {
  const restricted = restrictNavGroups(groups, [
    '/system-settings/security/access-limits',
  ])

  expect(restricted).toHaveLength(1)
  expect(restricted[0].items).toHaveLength(1)
  expect(restricted[0].items[0]).toMatchObject({
    title: 'Security & Limits',
    items: [{ url: '/system-settings/security/access-limits' }],
  })
})

test('groups without any allowed link are dropped', () => {
  expect(restrictNavGroups(groups, ['/nowhere'])).toEqual([])
})
