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
import { expect, it } from 'vitest'

import { RegisterContactNotice } from '../register-contact-notice'

it('shows the Chinese and English registration contact lines together', () => {
  render(<RegisterContactNotice />)

  expect(
    screen.getByText((_, element) =>
      element?.tagName === 'P'
        ? element.textContent === '如需注册使用，请联系juao@juaosc.cn'
        : false
    )
  ).toBeInTheDocument()
  expect(
    screen.getByText((_, element) =>
      element?.tagName === 'P'
        ? element.textContent ===
          'To register and use the service, please contact juao@juaosc.cn'
        : false
    )
  ).toBeInTheDocument()
})

it('links the contact address to a mailto URL', () => {
  render(<RegisterContactNotice />)

  for (const link of screen.getAllByRole('link', { name: 'juao@juaosc.cn' })) {
    expect(link).toHaveAttribute('href', 'mailto:juao@juaosc.cn')
  }
})
