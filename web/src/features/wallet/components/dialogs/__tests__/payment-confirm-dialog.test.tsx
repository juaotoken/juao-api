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
import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

import { PaymentConfirmDialog } from '../payment-confirm-dialog'

function renderDialog(type: string, name: string, paymentAmount: number) {
  render(
    <PaymentConfirmDialog
      open
      onOpenChange={vi.fn()}
      onConfirm={vi.fn()}
      topupAmount={70}
      paymentAmount={paymentAmount}
      paymentMethod={{ type, name, icon: '' }}
      calculating={false}
      processing={false}
    />
  )
}

it('prefixes the WeChat payable amount with the yuan sign', () => {
  renderDialog('wxpay', '微信', 70)

  expect(screen.getByText('¥70')).toBeInTheDocument()
})

it('prefixes the international card payable amount with the dollar sign', () => {
  renderDialog('waffo_pancake', '国际银行卡', 10)

  expect(screen.getByText('$10')).toBeInTheDocument()
})

it('leaves the amount unprefixed for gateways with a configurable currency', () => {
  renderDialog('stripe', 'Stripe', 10)

  expect(screen.getByText('10')).toBeInTheDocument()
  expect(screen.queryByText('$10')).not.toBeInTheDocument()
})
