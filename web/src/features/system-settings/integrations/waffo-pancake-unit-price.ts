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
// Mirrors setting.WaffoPancakeMaxUnitPrice on the backend.
export const WAFFO_PANCAKE_MAX_UNIT_PRICE = 10

export const WAFFO_PANCAKE_PREVIEW_TOP_UP_AMOUNT = 70

// i18n key; rendered through t() by the settings section.
export const WAFFO_PANCAKE_UNIT_PRICE_ERROR =
  'Unit price must be greater than 0 and no more than 10'

export function isValidWaffoPancakeUnitPrice(price: number): boolean {
  return (
    Number.isFinite(price) && price > 0 && price <= WAFFO_PANCAKE_MAX_UNIT_PRICE
  )
}

export type WaffoPancakeUnitPricePreview = {
  // Site currency units that one USD buys (the reciprocal of the unit price).
  siteUnitsPerUsd: number
  // Base USD checkout amount for the preview top-up, fixed to two decimals
  // the same way the backend formats the Pancake order amount.
  exampleUsdAmount: string
}

export function getWaffoPancakeUnitPricePreview(
  price: number
): WaffoPancakeUnitPricePreview | null {
  if (!isValidWaffoPancakeUnitPrice(price)) return null
  const cents = Math.round(
    WAFFO_PANCAKE_PREVIEW_TOP_UP_AMOUNT * price * 100 + Number.EPSILON
  )
  return {
    siteUnitsPerUsd: 1 / price,
    exampleUsdAmount: (cents / 100).toFixed(2),
  }
}
