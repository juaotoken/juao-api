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
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, test } from 'vitest'

import type { WalletMember } from '../../types'
import { SharedWalletNotice } from '../shared-wallet-notice'

afterEach(cleanup)

const member: WalletMember = {
  user_id: 2,
  owner_id: 1,
  owner_username: 'acme-owner',
  owner_company: 'Acme Tech',
  username: 'alice',
  display_name: '',
  total_limit: -1,
  total_used: 100,
  total_remaining: -1,
  period_type: 'day',
  period_limit: 500,
  period_used: 100,
  period_remaining: 400,
  period_start: 0,
  created_at: 0,
  updated_at: 0,
}

describe('SharedWalletNotice', () => {
  test('non-member sees no notice', () => {
    const { container } = render(<SharedWalletNotice sharedWallet={null} />)
    expect(container).toBeEmptyDOMElement()
  })

  test('member sees the paying account, its company and the daily limit line', () => {
    render(<SharedWalletNotice sharedWallet={member} />)
    expect(screen.getByRole('alert')).toHaveTextContent('acme-owner')
    expect(screen.getByRole('alert')).toHaveTextContent('Acme Tech')
    expect(screen.getByText(/^Today:/)).toBeInTheDocument()
  })

  test('member is told the wallet balance is hidden, and sees own usage', () => {
    render(<SharedWalletNotice sharedWallet={member} />)
    expect(screen.getByRole('alert')).toHaveTextContent(
      'its balance is not shown to members'
    )
    expect(screen.getByText(/^Total used:/)).toBeInTheDocument()
  })

  test('member without a period limit sees no period line', () => {
    render(
      <SharedWalletNotice
        sharedWallet={{ ...member, period_type: '', period_limit: -1 }}
      />
    )
    expect(screen.queryByText(/^Today:/)).not.toBeInTheDocument()
  })
})
