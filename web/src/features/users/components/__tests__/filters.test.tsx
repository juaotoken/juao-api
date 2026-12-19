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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { UsersProvider } from '../users-provider'
import { UsersTable } from '../users-table'

const clients: QueryClient[] = []
const i18n = createInstance()
await i18n.init({
  lng: 'en',
  resources: { en: { translation: {} } },
  initAsync: false,
})

function UsersPage() {
  return (
    <TooltipProvider>
      <UsersProvider>
        <UsersTable />
      </UsersProvider>
    </TooltipProvider>
  )
}

async function renderUsersList() {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 100 })
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          {
            id: 7,
            username: 'vip-customer',
            role: 1,
            status: 1,
            quota: 0,
            used_quota: 0,
            request_count: 0,
            group: 'group_vip14',
            remark: 'East region',
          },
        ],
        total: 1,
      },
    },
  })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const users = createRoute({
    getParentRoute: () => auth,
    path: 'users/',
    component: UsersPage,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([users])]),
    history: createMemoryHistory({ initialEntries: ['/users/'] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  await router.load()
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nextProvider>
  )
  await screen.findByText('vip-customer')
  return get
}

function searchCalls(
  get: Awaited<ReturnType<typeof renderUsersList>>
): URLSearchParams[] {
  return get.mock.calls
    .map((call): string => String(call[0]))
    .filter((url: string) => url.startsWith('/api/user/search?'))
    .map((url: string) => new URLSearchParams(url.split('?')[1]))
}

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  clients.splice(0).forEach((client) => client.clear())
  useAuthStore.getState().auth.reset()
})

it('typing a partial group sends it to the server search as the group filter', async () => {
  const get = await renderUsersList()
  await userEvent.type(
    screen.getByRole('textbox', { name: 'Filter by group' }),
    'vip14'
  )
  await waitFor(
    () =>
      expect(searchCalls(get).some((p) => p.get('group') === 'vip14')).toBe(
        true
      ),
    { timeout: 3000 }
  )
  const last = searchCalls(get).at(-1)
  expect(last?.get('remark')).toBeNull()
})

it('typing a remark sends it to the server search as the remark filter', async () => {
  const get = await renderUsersList()
  await userEvent.type(
    screen.getByRole('textbox', { name: 'Filter by remark' }),
    'East'
  )
  await waitFor(
    () =>
      expect(searchCalls(get).some((p) => p.get('remark') === 'East')).toBe(
        true
      ),
    { timeout: 3000 }
  )
  expect(searchCalls(get).at(-1)?.get('group')).toBe('')
})

it('typing a company name sends it to the server search as the company filter', async () => {
  const get = await renderUsersList()
  await userEvent.type(
    screen.getByRole('textbox', { name: 'Filter by company' }),
    'Acme'
  )
  await waitFor(
    () =>
      expect(searchCalls(get).some((p) => p.get('company') === 'Acme')).toBe(
        true
      ),
    { timeout: 3000 }
  )
})
