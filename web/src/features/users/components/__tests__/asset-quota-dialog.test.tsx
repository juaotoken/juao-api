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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import {
  AssetQuotaDialog,
  type AssetSettingsState,
} from '../dialogs/asset-quota-dialog'

const MB = 1024 * 1024

function mockSettings(overrides: Partial<AssetSettingsState> = {}) {
  const state: AssetSettingsState = {
    quota_bytes: 100 * MB,
    used_bytes: 0,
    overridden: false,
    default_quota_bytes: 100 * MB,
    retention_days: 7,
    retention_overridden: true,
    default_retention_days: 0,
    ...overrides,
  }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: state },
  })
  return vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: state } })
}

afterEach(() => {
  vi.restoreAllMocks()
})

it('saves only the retention when just the retention field changed', async () => {
  const post = mockSettings()
  const onOpenChange = vi.fn()
  render(<AssetQuotaDialog userId={42} open onOpenChange={onOpenChange} />)

  const retention = await screen.findByLabelText('Retention (days)')
  await userEvent.clear(retention)
  await userEvent.type(retention, '30')
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))

  await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
  expect(post).toHaveBeenCalledWith('/api/asset-quota', {
    user_id: 42,
    retention_days: 30,
  })
  await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
})

it('resets only the retention override after confirmation', async () => {
  const post = mockSettings()
  render(<AssetQuotaDialog userId={42} open onOpenChange={vi.fn()} />)

  await screen.findByLabelText('Retention (days)')
  const resetButtons = screen.getAllByRole('button', {
    name: 'Reset to default',
  })
  // Quota is not overridden, so its reset is disabled; retention's is enabled.
  expect(resetButtons[0]).toBeDisabled()
  expect(resetButtons[1]).toBeEnabled()

  await userEvent.click(resetButtons[1])
  const confirm = await screen.findByRole('alertdialog')
  await userEvent.click(within(confirm).getByRole('button', { name: 'Reset' }))

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/asset-quota', {
      user_id: 42,
      reset_retention: true,
    })
  )
})

it('blocks saving a negative or fractional retention', async () => {
  mockSettings()
  render(<AssetQuotaDialog userId={42} open onOpenChange={vi.fn()} />)

  const retention = await screen.findByLabelText('Retention (days)')
  await userEvent.clear(retention)
  await userEvent.type(retention, '1.5')

  expect(retention).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
})
