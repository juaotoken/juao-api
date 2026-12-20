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
import { describe, expect, it } from 'vitest'

import { RegisterContactNotice } from '../register-contact-notice'

function paragraphWithText(text: string) {
  return screen.getByText((_, element) =>
    element?.tagName === 'P' ? element.textContent === text : false
  )
}

describe('RegisterContactNotice', () => {
  it('shows the Chinese and English lines with the configured address', () => {
    render(<RegisterContactNotice email='sales@juaosc.cn' />)

    expect(
      paragraphWithText('如需注册使用，请联系sales@juaosc.cn')
    ).toBeInTheDocument()
    expect(
      paragraphWithText(
        'To register and use the service, please contact sales@juaosc.cn'
      )
    ).toBeInTheDocument()
  })

  it('links the address to a mailto URL', () => {
    render(<RegisterContactNotice email='sales@juaosc.cn' />)

    const links = screen.getAllByRole('link', { name: 'sales@juaosc.cn' })
    expect(links).toHaveLength(2)
    for (const link of links) {
      expect(link).toHaveAttribute('href', 'mailto:sales@juaosc.cn')
    }
  })
})
