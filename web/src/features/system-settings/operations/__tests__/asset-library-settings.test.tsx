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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { AssetLibrarySettingsSection } from '../asset-library-settings-section'

const PROXY_LABEL = 'juao-proxy download concurrency'
const DIRECT_LABEL = 'Direct download concurrency'
const SAVE_LABEL = 'Save asset library settings'

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <AssetLibrarySettingsSection
          defaultValues={{
            AssetDefaultQuotaMB: 100,
            AssetRetentionDays: 0,
            AssetDownloadProxyEnabled: true,
            AssetProxyDownloadConcurrency: 1,
            AssetDirectDownloadConcurrency: 8,
          }}
        />
      </SettingsPageProvider>
    </>
  )
}

async function renderSettings() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const router = createRouter({
    routeTree: createRootRoute({ component: Fixture }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return screen.findByRole('switch', { name: 'Download via juao-proxy' })
}

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

test('proxy on by default: proxy concurrency editable, direct concurrency locked', async () => {
  const toggle = await renderSettings()

  expect(toggle).toHaveAttribute('aria-checked', 'true')
  expect(screen.getByRole('spinbutton', { name: PROXY_LABEL })).toBeEnabled()
  expect(screen.getByRole('spinbutton', { name: PROXY_LABEL })).toHaveValue(1)
  expect(screen.getByRole('spinbutton', { name: DIRECT_LABEL })).toBeDisabled()
  expect(screen.getByRole('spinbutton', { name: DIRECT_LABEL })).toHaveValue(8)
})

test('turning the proxy off locks proxy concurrency and saves the switch before direct concurrency', async () => {
  const user = userEvent.setup()
  const toggle = await renderSettings()

  await user.click(toggle)
  expect(screen.getByRole('spinbutton', { name: PROXY_LABEL })).toBeDisabled()
  const direct = screen.getByRole('spinbutton', { name: DIRECT_LABEL })
  expect(direct).toBeEnabled()
  fireEvent.change(direct, { target: { value: '4' } })
  await user.click(screen.getByRole('button', { name: SAVE_LABEL }))

  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(2))
  expect(api.put).toHaveBeenNthCalledWith(1, '/api/option/', {
    key: 'AssetDownloadProxyEnabled',
    value: 'false',
  })
  expect(api.put).toHaveBeenNthCalledWith(2, '/api/option/', {
    key: 'AssetDirectDownloadConcurrency',
    value: '4',
  })
})

test('an edit to the proxy concurrency is not saved once the proxy is turned off', async () => {
  const user = userEvent.setup()
  const toggle = await renderSettings()

  const proxy = screen.getByRole('spinbutton', { name: PROXY_LABEL })
  fireEvent.change(proxy, { target: { value: '3' } })
  expect(proxy).toHaveValue(3)
  await user.click(toggle)
  await user.click(screen.getByRole('button', { name: SAVE_LABEL }))

  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  expect(api.put).toHaveBeenCalledWith('/api/option/', {
    key: 'AssetDownloadProxyEnabled',
    value: 'false',
  })
})

test.each(['0', '17', '2.5'])(
  'proxy concurrency "%s" outside 1-16 shows a field error and prevents saving',
  async (value) => {
    await renderSettings()
    const proxy = screen.getByRole('spinbutton', { name: PROXY_LABEL })
    fireEvent.change(proxy, { target: { value } })
    fireEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))

    await waitFor(() => expect(proxy).toHaveAttribute('aria-invalid', 'true'))
    expect(api.put).not.toHaveBeenCalled()
  }
)
