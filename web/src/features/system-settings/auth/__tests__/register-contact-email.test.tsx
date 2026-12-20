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
import { BasicAuthSection } from '../basic-auth-section'

const baseValues = {
  PasswordLoginEnabled: true,
  PasswordRegisterEnabled: true,
  EmailVerificationEnabled: false,
  RegisterEnabled: false,
  EmailDomainRestrictionEnabled: false,
  EmailAliasRestrictionEnabled: false,
  EmailDomainWhitelist: '',
  RegisterContactEmail: 'juao@juaosc.cn',
}

function Fixture(props: { registerEnabled: boolean }) {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  )
  return (
    <QueryClientProvider client={client}>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <BasicAuthSection
          defaultValues={{
            ...baseValues,
            RegisterEnabled: props.registerEnabled,
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
}

function emailInput() {
  return screen.getByRole('textbox', { name: 'Registration application email' })
}

function savedKeys() {
  return vi
    .mocked(api.put)
    .mock.calls.map((call) => (call[1] as { key: string }).key)
}

beforeEach(() => {
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('Registration application email', () => {
  it('is read-only while registration is enabled', () => {
    render(<Fixture registerEnabled />)

    expect(emailInput()).toBeDisabled()
    expect(emailInput()).toHaveValue('juao@juaosc.cn')
  })

  it('becomes editable as soon as registration is switched off', async () => {
    const user = userEvent.setup()
    render(<Fixture registerEnabled />)

    await user.click(
      screen.getByRole('switch', { name: 'Registration Enabled' })
    )

    expect(emailInput()).toBeEnabled()
  })

  it('rejects an invalid address without saving it', async () => {
    const user = userEvent.setup()
    render(<Fixture registerEnabled={false} />)

    await user.clear(emailInput())
    await user.type(emailInput(), 'not-an-email')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    expect(
      await screen.findByText('Please enter a valid email address')
    ).toBeInTheDocument()
    expect(emailInput()).toHaveAttribute('aria-invalid', 'true')
    expect(savedKeys()).not.toContain('RegisterContactEmail')
  })

  it('saves a valid address trimmed while registration is disabled', async () => {
    const user = userEvent.setup()
    render(<Fixture registerEnabled={false} />)

    await user.clear(emailInput())
    await user.type(emailInput(), ' sales@juaosc.cn ')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'RegisterContactEmail',
        value: 'sales@juaosc.cn',
      })
    )
  })

  it('saves registration off before the new address in the same save', async () => {
    const user = userEvent.setup()
    render(<Fixture registerEnabled />)

    await user.click(
      screen.getByRole('switch', { name: 'Registration Enabled' })
    )
    await user.clear(emailInput())
    await user.type(emailInput(), 'sales@juaosc.cn')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(savedKeys()).toEqual(['RegisterEnabled', 'RegisterContactEmail'])
    )
  })
})
