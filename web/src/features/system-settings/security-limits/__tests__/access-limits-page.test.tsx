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
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { AccessLimitsPage } from '..'
import type { SecurityLimitsOverview } from '../types'

const overview: SecurityLimitsOverview = {
  redis_configured: false,
  redis_reachable: false,
  read_only: false,
  limits_range: {
    min_count: 1,
    max_count: 100000,
    min_duration: 1,
    max_duration: 86400,
  },
  fixed_limits: [{ id: 'EV', subject: 'ip', count: 2, duration: 30 }],
  limits: [
    {
      id: 'CT',
      kind: 'rate',
      subject: 'ip',
      rule: { enabled: true, count: 5, duration: 60 },
      baseline: { enabled: true, count: 20, duration: 1200 },
      source: 'override',
      modified_by: 'root',
      modified_at: 1_800_000_000,
      blocked: 1,
    },
  ],
}

function setUser(permissions: Record<string, boolean>) {
  const previous = useAuthStore.getState().auth.user
  useAuthStore.getState().auth.setUser({
    ...previous,
    id: 2,
    username: 'ops',
    role: ROLE.ADMIN,
    permissions: { admin_permissions: { security_limits: permissions } },
  } as never)
}

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const router = createRouter({
    routeTree: createRootRoute({ component: AccessLimitsPage }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockImplementation(async (url: string) => {
    if (url === '/api/security_limits') {
      return { data: { success: true, data: overview } }
    }
    if (url === '/api/security_limits/lookup') {
      return {
        data: {
          success: true,
          data: {
            type: 'ip',
            ip: '203.0.113.9',
            users: ['customer'],
            states: [
              {
                mark: 'CT',
                subject: '203.0.113.9',
                count: 5,
                max: 5,
                reset_in: 40,
                blocked: true,
              },
              {
                mark: 'GA',
                subject: '203.0.113.9',
                count: 0,
                max: 360,
                reset_in: 0,
                blocked: false,
              },
            ],
          },
        },
      }
    }
    return { data: { success: true, data: [] } }
  })
  vi.spyOn(api, 'post').mockResolvedValue({ data: { success: true, data: [] } })
})

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

test('admin without the configure permission cannot adjust limits', async () => {
  setUser({ read: true, unblock: true, configure: false })
  renderPage()

  const card = await screen.findByTestId('limit-card-CT')
  expect(within(card).getByRole('button', { name: /Adjust/ })).toBeDisabled()
  expect(
    within(card).getByRole('button', { name: 'Restore default' })
  ).toBeDisabled()
  expect(within(card).getByText(/root/)).toBeInTheDocument()
})

test('admin with the configure permission can open the adjust dialog', async () => {
  setUser({ read: true, unblock: true, configure: true })
  renderPage()

  const card = await screen.findByTestId('limit-card-CT')
  const adjust = within(card).getByRole('button', { name: /Adjust/ })
  expect(adjust).toBeEnabled()
  await userEvent.click(adjust)
  expect(await screen.findByLabelText('Requests allowed')).toHaveValue(5)
})

test('looking up a limited IP and clearing it unblocks only that limit', async () => {
  setUser({ read: true, unblock: true, configure: false })
  renderPage()

  await userEvent.type(
    await screen.findByRole('textbox', { name: 'IP address or username' }),
    '203.0.113.9'
  )
  await userEvent.click(screen.getByRole('button', { name: 'Search' }))
  const clearButtons = await screen.findAllByRole('button', { name: 'Clear' })
  expect(
    screen.getAllByText(/Signed in recently: customer/).length
  ).toBeGreaterThan(0)
  expect(clearButtons[1]).toBeDisabled()
  await userEvent.click(clearButtons[0])

  await waitFor(() =>
    expect(api.post).toHaveBeenCalledWith('/api/security_limits/unblock', {
      ip: '203.0.113.9',
      marks: ['CT'],
    })
  )
})

test('admin without the unblock permission cannot clear limits', async () => {
  setUser({ read: true, unblock: false, configure: false })
  renderPage()

  await userEvent.type(
    await screen.findByRole('textbox', { name: 'IP address or username' }),
    '203.0.113.9'
  )
  await userEvent.click(screen.getByRole('button', { name: 'Search' }))
  for (const button of await screen.findAllByRole('button', {
    name: 'Clear',
  })) {
    expect(button).toBeDisabled()
  }
  expect(screen.getByRole('button', { name: 'Clear all' })).toBeDisabled()
})
