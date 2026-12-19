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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import {
  buildDirectPayOptionUpdates,
  DIRECT_PAY_DEFAULTS,
} from '../direct-pay-options'
import { DirectPaySettingsSection } from '../direct-pay-settings-section'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('buildDirectPayOptionUpdates', () => {
  test('nothing changed and no secrets typed: nothing is saved', () => {
    expect(
      buildDirectPayOptionUpdates(DIRECT_PAY_DEFAULTS, DIRECT_PAY_DEFAULTS, {})
    ).toEqual([])
  })

  test('only changed fields and typed secrets are sent', () => {
    const updates = buildDirectPayOptionUpdates(
      DIRECT_PAY_DEFAULTS,
      {
        ...DIRECT_PAY_DEFAULTS,
        WeChatPayEnabled: true,
        WeChatPayMchID: ' 1900000001 ',
      },
      { WeChatPayAPIv3Key: 'k'.repeat(32), AlipayPublicKey: '   ' }
    )
    expect(updates).toEqual([
      { key: 'WeChatPayEnabled', value: 'true' },
      { key: 'WeChatPayMchID', value: '1900000001' },
      { key: 'WeChatPayAPIv3Key', value: 'k'.repeat(32) },
    ])
  })
})

describe('DirectPaySettingsSection', () => {
  function renderSection() {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    return render(
      <QueryClientProvider client={client}>
        <DirectPaySettingsSection defaultValues={DIRECT_PAY_DEFAULTS} />
      </QueryClientProvider>
    )
  }

  test('all switches start off and saved secrets stay blank', () => {
    renderSection()
    for (const name of [
      'Enable QR code payment',
      'Enable H5 mobile payment',
      'Enable 当面付 QR code payment',
      'Enable mobile website payment',
      'Sandbox environment',
    ]) {
      expect(screen.getByRole('switch', { name })).toHaveAttribute(
        'aria-checked',
        'false'
      )
    }
    expect(screen.getByLabelText('APIv3 key')).toHaveValue('')
  })

  test('saving sends a typed secret but leaves untouched secrets alone', async () => {
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true, message: '' } })
    renderSection()

    await userEvent.type(screen.getByLabelText('APIv3 key'), 'abc')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
    expect(put).toHaveBeenCalledWith('/api/option/', {
      key: 'WeChatPayAPIv3Key',
      value: 'abc',
    })
  })
})
