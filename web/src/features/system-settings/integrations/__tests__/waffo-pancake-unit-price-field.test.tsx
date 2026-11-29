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
import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

import {
  WaffoPancakeSettingsSection,
  type WaffoPancakeSettingsValues,
} from '../waffo-pancake-settings-section'

const baseValues: WaffoPancakeSettingsValues = {
  WaffoPancakeMerchantID: '',
  WaffoPancakePrivateKey: '',
  WaffoPancakeReturnURL: '',
  WaffoPancakeUnitPrice: 0.1428571,
}

function renderSection(
  values: WaffoPancakeSettingsValues,
  unitPriceError?: string
) {
  const onValueChange = vi.fn()
  render(
    <WaffoPancakeSettingsSection
      defaultValues={baseValues}
      values={values}
      onValueChange={onValueChange}
      selectedBinding={{ storeID: '', productID: '' }}
      savedBinding={{ storeID: '', productID: '' }}
      onSelectedBindingChange={vi.fn()}
      unitPriceError={unitPriceError}
    />
  )
  return { onValueChange }
}

it('shows the saved unit price and the 70 → US$10.00 preview', () => {
  renderSection(baseValues)

  expect(
    screen.getByLabelText('Waffo Pancake unit price (USD per ¥1)')
  ).toHaveValue(0.1428571)
  expect(screen.getByText(/US\$10\.00/)).toBeInTheDocument()
  expect(screen.getByText(/1 USD ≈ 7 CNY/)).toBeInTheDocument()
})

it('forwards a typed 7-decimal unit price to the form', () => {
  const { onValueChange } = renderSection(baseValues)

  fireEvent.change(
    screen.getByLabelText('Waffo Pancake unit price (USD per ¥1)'),
    { target: { value: '0.2' } }
  )

  expect(onValueChange).toHaveBeenCalledWith('WaffoPancakeUnitPrice', 0.2)
})

it('ignores a cleared input so the unit price never becomes empty', () => {
  const { onValueChange } = renderSection(baseValues)

  fireEvent.change(
    screen.getByLabelText('Waffo Pancake unit price (USD per ¥1)'),
    { target: { value: '' } }
  )

  expect(onValueChange).not.toHaveBeenCalled()
})

it('marks the field invalid and hides the preview for an out-of-range price', () => {
  renderSection(
    { ...baseValues, WaffoPancakeUnitPrice: 0 },
    'Unit price must be greater than 0 and no more than 10'
  )

  expect(
    screen.getByLabelText('Waffo Pancake unit price (USD per ¥1)')
  ).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByRole('alert')).toHaveTextContent(
    'Unit price must be greater than 0 and no more than 10'
  )
  expect(screen.queryByText(/US\$/)).not.toBeInTheDocument()
})
