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
import { api } from '@/lib/api'

export type AssetType = 'Image' | 'Video' | 'Audio'

export interface PlatformAsset {
  logical_id: string
  logical_group_id: string
  group_name?: string
  name: string
  asset_type: AssetType
  status: string
  source_url: string
  size_bytes: number
  content_type: string
  created_at: number
  updated_at: number
  // Unix seconds the asset is removed by retention; 0 = kept forever.
  expires_at: number
}

export interface PlatformAssetGroup {
  logical_group_id: string
  name: string
  asset_count: number
  created_at: number
}

export interface AssetPage<T> {
  items: T[]
  total: number
  page?: number
}

export interface StorageUsage {
  used_bytes: number
  quota_bytes: number
  enabled: boolean
  // Days assets are kept after upload; 0 = forever.
  retention_days: number
}

interface ServerBody<T> {
  success: boolean
  message?: string
  data: T
}

export class AssetApiError extends Error {}

// An aggregate over an empty result set yields a nil slice, which Go encodes
// as JSON null. Normalising here keeps callers free of null checks before
// mapping over a page.
function normalizePage<T>(page: AssetPage<T>): AssetPage<T> {
  return { ...page, items: page.items ?? [], total: page.total ?? 0 }
}

function requireAssetSuccess<T>(body: ServerBody<T>): T {
  if (!body?.success) {
    throw new AssetApiError(body?.message || 'Asset request failed')
  }
  return body.data
}

export async function listAssets(params: {
  page: number
  pageSize: number
  groupId?: string
  ungrouped?: boolean
  keyword?: string
}): Promise<AssetPage<PlatformAsset>> {
  const query = new URLSearchParams({
    page: String(params.page),
    page_size: String(params.pageSize),
  })
  if (params.groupId) query.set('group_id', params.groupId)
  if (params.ungrouped) query.set('ungrouped', '1')
  if (params.keyword) query.set('keyword', params.keyword)
  const res = await api.get<ServerBody<AssetPage<PlatformAsset>>>(
    `/api/assets?${query.toString()}`
  )
  return normalizePage(requireAssetSuccess(res.data))
}

export async function uploadAsset(params: {
  file: File
  groupId?: string
  groupName?: string
  name?: string
}): Promise<PlatformAsset> {
  const form = new FormData()
  form.append('file', params.file)
  if (params.groupId) form.append('group_id', params.groupId)
  if (params.groupName) form.append('group_name', params.groupName)
  if (params.name) form.append('name', params.name)
  const res = await api.post<ServerBody<PlatformAsset>>(
    '/api/assets/upload',
    form
  )
  return requireAssetSuccess(res.data)
}

export interface URLImportResult {
  items: PlatformAsset[]
  failed: Array<{ source_url: string; error: string }>
}

export async function createAssetsFromUrls(params: {
  sourceUrls: string[]
  groupId?: string
  groupName?: string
}): Promise<URLImportResult> {
  const res = await api.post<ServerBody<URLImportResult>>('/api/assets', {
    source_urls: params.sourceUrls,
    group_id: params.groupId,
    group_name: params.groupName,
  })
  return requireAssetSuccess(res.data)
}

export async function deleteAsset(logicalId: string): Promise<void> {
  const res = await api.delete<ServerBody<unknown>>(`/api/assets/${logicalId}`)
  requireAssetSuccess(res.data)
}

export async function renameAsset(
  logicalId: string,
  name: string
): Promise<PlatformAsset> {
  const res = await api.patch<ServerBody<PlatformAsset>>(
    `/api/assets/${logicalId}`,
    { name }
  )
  return requireAssetSuccess(res.data)
}

export async function moveAsset(
  logicalId: string,
  target: { groupId?: string; ungrouped?: boolean }
): Promise<PlatformAsset> {
  const res = await api.patch<ServerBody<PlatformAsset>>(
    `/api/assets/${logicalId}`,
    target.ungrouped
      ? { set_ungrouped: true }
      : { logical_group_id: target.groupId }
  )
  return requireAssetSuccess(res.data)
}

export async function getStorageUsage(): Promise<StorageUsage> {
  const res = await api.get<ServerBody<StorageUsage>>(
    '/api/assets/storage-usage'
  )
  return requireAssetSuccess(res.data)
}

export async function listAssetGroups(params: {
  page: number
  pageSize: number
}): Promise<AssetPage<PlatformAssetGroup> & { ungrouped_count: number }> {
  const res = await api.get<
    ServerBody<AssetPage<PlatformAssetGroup> & { ungrouped_count: number }>
  >(`/api/assets/groups?page=${params.page}&page_size=${params.pageSize}`)
  const data = requireAssetSuccess(res.data)
  return {
    ...normalizePage(data),
    ungrouped_count: data.ungrouped_count ?? 0,
  }
}

export async function createAssetGroup(
  name: string
): Promise<PlatformAssetGroup> {
  const res = await api.post<ServerBody<PlatformAssetGroup>>(
    '/api/assets/groups',
    { name }
  )
  return requireAssetSuccess(res.data)
}

export async function deleteAssetGroup(logicalGroupId: string): Promise<void> {
  const res = await api.delete<ServerBody<unknown>>(
    `/api/assets/groups/${logicalGroupId}`
  )
  requireAssetSuccess(res.data)
}

export async function moveGroupsToUngrouped(
  groupIds: string[]
): Promise<{ moved: number }> {
  const res = await api.post<ServerBody<{ moved: number }>>(
    '/api/assets/groups/move-to-ungrouped',
    { group_ids: groupIds }
  )
  return requireAssetSuccess(res.data)
}
