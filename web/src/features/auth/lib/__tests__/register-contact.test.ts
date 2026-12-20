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
import { describe, expect, it } from 'vitest'

import { registerContactEmailFromStatus } from '../register-contact'

describe('registerContactEmailFromStatus', () => {
  it('returns the address when registration is disabled', () => {
    expect(
      registerContactEmailFromStatus({
        register_enabled: false,
        register_contact_email: 'juao@juaosc.cn',
      })
    ).toBe('juao@juaosc.cn')
  })

  it('hides the notice when registration is enabled', () => {
    expect(
      registerContactEmailFromStatus({
        register_enabled: true,
        register_contact_email: 'juao@juaosc.cn',
      })
    ).toBeNull()
  })

  it('hides the notice before the status has loaded', () => {
    expect(registerContactEmailFromStatus(null)).toBeNull()
    expect(registerContactEmailFromStatus({})).toBeNull()
  })

  it('hides the notice when no address is configured', () => {
    expect(
      registerContactEmailFromStatus({
        register_enabled: false,
        register_contact_email: '  ',
      })
    ).toBeNull()
  })
})
