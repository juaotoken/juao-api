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
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'

import type { WalletMember } from '@/features/shared-wallet/types'
import { api } from '@/lib/api'

import { SharedWalletDialog } from '../shared-wallet-dialog'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const member: WalletMember = {
  user_id: 9,
  owner_id: 1,
  owner_username: 'acme-owner',
  owner_company: 'Acme',
  username: 'alice',
  display_name: '',
  total_limit: -1,
  total_used: 0,
  total_remaining: -1,
  period_type: '',
  period_limit: -1,
  period_used: 0,
  period_remaining: -1,
  period_start: 0,
  created_at: 0,
  updated_at: 0,
}

function walletResponse(memberRow: WalletMember | null) {
  return {
    data: {
      success: true,
      data: { member: memberRow, member_count: 0, company_name: '' },
    },
  }
}

function renderDialog(onChanged = vi.fn()) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SharedWalletDialog
        userId={9}
        username='alice'
        currentQuota={0}
        open
        onOpenChange={vi.fn()}
        onChanged={onChanged}
      />
    </QueryClientProvider>
  )
  return onChanged
}

describe('SharedWalletDialog', () => {
  test('binding a user posts the owner and limits after confirmation, then reloads', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockResolvedValueOnce(walletResponse(null))
      .mockResolvedValue(walletResponse(member))
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValue({ data: { success: true, data: null } })
    const onChanged = renderDialog()

    await userEvent.type(
      await screen.findByLabelText('Primary account username'),
      'acme-owner'
    )
    await userEvent.click(screen.getByRole('button', { name: 'Bind' }))
    const confirm = await screen.findByRole('alertdialog')
    await userEvent.click(within(confirm).getByRole('button', { name: 'Bind' }))

    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/api/user/9/wallet', {
        owner_username: 'acme-owner',
        total_limit: -1,
        period_type: '',
        period_limit: -1,
      })
    )
    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expect(await screen.findByText('acme-owner')).toBeInTheDocument()
    expect(get).toHaveBeenCalledTimes(2)
  })

  test('unbinding a member deletes the relation after confirmation', async () => {
    vi.spyOn(api, 'get').mockResolvedValue(walletResponse(member))
    const del = vi
      .spyOn(api, 'delete')
      .mockResolvedValue({ data: { success: true, data: null } })
    renderDialog()

    await userEvent.click(await screen.findByRole('button', { name: 'Unbind' }))
    const confirm = await screen.findByRole('alertdialog')
    await userEvent.click(
      within(confirm).getByRole('button', { name: 'Unbind' })
    )

    await waitFor(() => expect(del).toHaveBeenCalledWith('/api/user/9/wallet'))
  })

  test('a failed save keeps the dialog editable and does not report a change', async () => {
    vi.spyOn(api, 'get').mockResolvedValue(walletResponse(member))
    const put = vi.spyOn(api, 'put').mockResolvedValue({
      data: { success: false, message: 'denied' },
    })
    const onChanged = renderDialog()

    const total = await screen.findByLabelText(/Total limit/)
    await userEvent.type(total, '5')
    await userEvent.click(screen.getByRole('button', { name: 'Save limits' }))

    await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
    expect(onChanged).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Save limits' })).toBeEnabled()
    expect(total).toHaveValue(5)
  })

  test('a failed load shows an error state with retry', async () => {
    vi.spyOn(api, 'get')
      .mockRejectedValueOnce(new Error('network'))
      .mockResolvedValue(walletResponse(null))
    renderDialog()

    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(
      await screen.findByLabelText('Primary account username')
    ).toBeInTheDocument()
  })
})
