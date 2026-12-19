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
import { parseQuotaFromDollars } from '@/lib/format'

import type { WalletMember } from '../../types'
import { MemberLimitsDialog } from '../member-limits-dialog'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const member: WalletMember = {
  user_id: 7,
  owner_id: 1,
  owner_username: 'owner',
  owner_company: '',
  username: 'alice',
  display_name: '',
  total_limit: 1_234_567,
  total_used: 0,
  total_remaining: 1_234_567,
  period_type: 'day',
  period_limit: 500_000,
  period_used: 0,
  period_remaining: 500_000,
  period_start: 0,
  created_at: 0,
  updated_at: 0,
}

function renderDialog(onOpenChange = vi.fn()) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <MemberLimitsDialog member={member} onOpenChange={onOpenChange} />
    </QueryClientProvider>
  )
  return onOpenChange
}

describe('MemberLimitsDialog', () => {
  test('saving after changing only the period amount keeps the exact total and closes', async () => {
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true, data: null } })
    const onOpenChange = renderDialog()

    const period = await screen.findByRole('spinbutton', {
      name: /Period limit amount/,
    })
    await userEvent.clear(period)
    await userEvent.type(period, '3')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/api/user/wallet-members/7', {
        total_limit: 1_234_567,
        period_type: 'day',
        period_limit: parseQuotaFromDollars(3),
      })
    )
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
  })

  test('a negative amount shows an inline error and blocks saving', async () => {
    const put = vi.spyOn(api, 'put')
    renderDialog()

    const total = await screen.findByLabelText(/Total limit/)
    await userEvent.clear(total)
    await userEvent.type(total, '-5')

    expect(total).toHaveAttribute('aria-invalid', 'true')
    expect(
      screen.getByText(
        'Enter a non-negative amount, or leave it empty for no limit'
      )
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(put).not.toHaveBeenCalled()
  })
})
