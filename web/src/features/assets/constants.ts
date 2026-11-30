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
import type { AssetType, PlatformAsset } from './api'

export const UNGROUPED_VALUE = '__ungrouped__'

export const ASSET_TYPES: AssetType[] = ['Image', 'Video', 'Audio']

export const ASSET_ACCEPT =
  'image/*,video/*,audio/*,.jpg,.jpeg,.png,.gif,.webp,.bmp,.heic,.heif,.tiff,.mp4,.mov,.m4v,.webm,.mkv,.avi,.flv,.wmv,.mpeg,.mpg,.mp3,.wav,.m4a,.aac,.flac,.ogg,.opus,.wma'

export const ASSET_MAX_FILES = 20
export const ASSET_MAX_FILE_BYTES = 100 * 1024 * 1024

export const ASSET_PAGE_SIZE = 24
export const ASSET_GROUP_PAGE_SIZE = 20

export const ASSET_ALL = 'all'
export const ASSET_UNGROUPED = 'ungrouped'
export const ASSET_UNGROUPED_NAME = '未分组'

// English source string is the i18n key; callers render it through t().
export const ASSET_ERRORS = {
  BALANCE:
    'Insufficient account balance. Top up before using the asset library.',
  STORAGE: 'Not enough storage space left in your asset library.',
  FILE_TOO_LARGE: 'Each file must be 100 MB or smaller.',
  TOO_MANY_FILES: 'Up to {{count}} files per upload.',
  UNSUPPORTED_TYPE: 'Only images, videos and audio files are supported.',
  EMPTY_URL: 'Enter at least one asset URL.',
}

export function formatAssetBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let unitIndex = 0
  while (value >= 1024 && unitIndex < units.length - 1) {
    value /= 1024
    unitIndex += 1
  }
  return `${value.toFixed(value >= 10 ? 0 : 1)} ${units[unitIndex]}`
}

export function isSupportedAssetFile(file: File): boolean {
  const type = file.type.toLowerCase()
  if (
    type.startsWith('image/') ||
    type.startsWith('video/') ||
    type.startsWith('audio/')
  ) {
    return true
  }
  return /\.(jpe?g|png|gif|webp|bmp|heic|heif|tiff|mp4|mov|m4v|webm|mkv|avi|flv|wmv|mpe?g|mp3|wav|m4a|aac|flac|ogg|opus|wma)$/i.test(
    file.name
  )
}

export function splitUrlLines(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0)
}

export function resolveAssetObjectUrl(asset: PlatformAsset): string {
  return asset.source_url
}

export type AssetExpiry =
  | { kind: 'never' }
  | { kind: 'today' }
  | { kind: 'days'; days: number }

// expiresAt / nowSeconds are Unix seconds; 0 means the asset never expires.
export function getAssetExpiry(
  expiresAt: number,
  nowSeconds: number
): AssetExpiry {
  if (!expiresAt) return { kind: 'never' }
  const remaining = expiresAt - nowSeconds
  if (remaining < 86400) return { kind: 'today' }
  return { kind: 'days', days: Math.ceil(remaining / 86400) }
}
