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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { pageReloader } from '@/lib/chunk-reload'

import { GeneralError } from '../general-error'

function chunkError(): Error {
  const error = new Error('Loading chunk 63898 failed.')
  error.name = 'ChunkLoadError'
  return error
}

async function renderGeneralError(error: unknown) {
  const root = createRootRoute({
    component: () => <GeneralError error={error} />,
  })
  const router = createRouter({
    routeTree: root,
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  return render(<RouterProvider router={router} />)
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  sessionStorage.clear()
})

describe('GeneralError and stale code chunks', () => {
  test('a chunk load failure reloads the page once without showing the 500 page', async () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => {})
    await renderGeneralError(chunkError())

    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1))
    expect(screen.queryByText('500')).not.toBeInTheDocument()
  })

  test('if the chunk still fails right after the reload, the 500 page is shown', async () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => {})
    sessionStorage.setItem('app:chunk-reload-at', String(Date.now()))
    await renderGeneralError(chunkError())

    expect(await screen.findByText('500')).toBeInTheDocument()
    expect(reload).not.toHaveBeenCalled()
  })

  test('ordinary errors show the 500 page and never reload', async () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => {})
    await renderGeneralError(new Error('boom'))

    expect(await screen.findByText('500')).toBeInTheDocument()
    expect(reload).not.toHaveBeenCalled()
  })
})
