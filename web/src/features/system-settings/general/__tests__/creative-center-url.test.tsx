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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { SystemInfoSection } from '../system-info-section'

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle', proceed: vi.fn(), reset: vi.fn() }),
}))

const defaults = {
  SystemName: '钜敖',
  ServerAddress: 'https://ai.juaotoken.com',
  TaskPublicAddress: '',
  Logo: '',
  Footer: '',
  About: '',
  HomePageContent: '',
  CreativeCenterURL: 'https://creative.juaotoken.com',
  general_setting: { docs_link: '' },
  legal: { user_agreement: '', privacy_policy: '' },
}

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  )
  return (
    <QueryClientProvider client={client}>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <SystemInfoSection defaultValues={defaults} />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
}

function urlInput() {
  return screen.getByRole('textbox', { name: 'Creative Center URL' })
}

function savedCreativeCenterValues() {
  return vi
    .mocked(api.put)
    .mock.calls.map((call) => call[1] as { key: string; value: string })
    .filter((update) => update.key === 'CreativeCenterURL')
    .map((update) => update.value)
}

beforeEach(() => {
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('Creative Center URL setting', () => {
  it('shows the configured address', () => {
    render(<Fixture />)

    expect(urlInput()).toHaveValue('https://creative.juaotoken.com')
  })

  it('rejects an address that is not an absolute http(s) URL', async () => {
    const user = userEvent.setup()
    render(<Fixture />)

    await user.clear(urlInput())
    await user.type(urlInput(), 'creative.example.com')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    expect(
      await screen.findByText(
        'Enter an absolute http(s) URL, or leave empty to hide the Creative Center'
      )
    ).toBeInTheDocument()
    expect(urlInput()).toHaveAttribute('aria-invalid', 'true')
    expect(savedCreativeCenterValues()).toEqual([])
  })

  it('saves a new address without the trailing slash', async () => {
    const user = userEvent.setup()
    render(<Fixture />)

    await user.clear(urlInput())
    await user.type(urlInput(), ' https://studio.example.com/app/ ')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(savedCreativeCenterValues()).toEqual([
        'https://studio.example.com/app',
      ])
    )
  })

  it('saves an empty address to hide the entries', async () => {
    const user = userEvent.setup()
    render(<Fixture />)

    await user.clear(urlInput())
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() => expect(savedCreativeCenterValues()).toEqual(['']))
  })
})
