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
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { toast } from 'sonner'

import { handleServerError } from '@/lib/handle-server-error'

import {
  createAssetGroup,
  createAssetsFromUrls,
  deleteAsset,
  deleteAssetGroup,
  getStorageUsage,
  listAssetGroups,
  listAssets,
  moveAsset,
  moveGroupsToUngrouped,
  renameAsset,
  uploadAsset,
  type PlatformAsset,
} from './api'
import { ASSET_GROUP_PAGE_SIZE, ASSET_PAGE_SIZE } from './constants'

export const assetKeys = {
  all: ['assets'] as const,
  list: (scope: string, keyword: string) =>
    ['assets', 'list', scope, keyword] as const,
  groups: () => ['assets', 'groups'] as const,
  storage: () => ['assets', 'storage'] as const,
}

export function useAssetStorageUsage() {
  return useQuery({
    queryKey: assetKeys.storage(),
    queryFn: getStorageUsage,
    staleTime: 10_000,
  })
}

export function useAssetGroups() {
  return useInfiniteQuery({
    queryKey: assetKeys.groups(),
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      listAssetGroups({ page: pageParam, pageSize: ASSET_GROUP_PAGE_SIZE }),
    getNextPageParam: (lastPage, pages) =>
      pages.reduce((count, page) => count + page.items.length, 0) <
      lastPage.total
        ? pages.length + 1
        : undefined,
  })
}

export function useAssetList(params: {
  scope:
    | { kind: 'all' }
    | { kind: 'ungrouped' }
    | { kind: 'group'; groupId: string }
  keyword: string
}) {
  const scopeKey =
    params.scope.kind === 'group' ? params.scope.groupId : params.scope.kind
  return useInfiniteQuery({
    queryKey: assetKeys.list(scopeKey, params.keyword),
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      listAssets({
        page: pageParam,
        pageSize: ASSET_PAGE_SIZE,
        groupId:
          params.scope.kind === 'group' ? params.scope.groupId : undefined,
        ungrouped: params.scope.kind === 'ungrouped',
        keyword: params.keyword,
      }),
    getNextPageParam: (lastPage, pages) =>
      pages.reduce((count, page) => count + page.items.length, 0) <
      lastPage.total
        ? pages.length + 1
        : undefined,
  })
}

function useInvalidateAssets() {
  const queryClient = useQueryClient()
  return () => {
    void queryClient.invalidateQueries({ queryKey: assetKeys.all })
  }
}

export function useUploadAsset() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: uploadAsset,
    onSuccess: () => invalidate(),
    onError: (error) => handleServerError(error, 'Failed to upload asset'),
  })
}

export function useCreateAssetsFromUrls() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: createAssetsFromUrls,
    onSuccess: () => invalidate(),
    onError: (error) => handleServerError(error, 'Failed to import asset URLs'),
  })
}

export function useDeleteAsset() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: (asset: PlatformAsset) => deleteAsset(asset.logical_id),
    onSuccess: () => {
      invalidate()
      toast.success('Asset deleted')
    },
    onError: (error) => handleServerError(error, 'Failed to delete asset'),
  })
}

export function useRenameAsset() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: (params: { asset: PlatformAsset; name: string }) =>
      renameAsset(params.asset.logical_id, params.name),
    onSuccess: () => {
      invalidate()
      toast.success('Asset renamed')
    },
    onError: (error) => handleServerError(error, 'Failed to rename asset'),
  })
}

export function useMoveAsset() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: (params: {
      asset: PlatformAsset
      groupId?: string
      ungrouped?: boolean
    }) =>
      moveAsset(params.asset.logical_id, {
        groupId: params.groupId,
        ungrouped: params.ungrouped,
      }),
    onSuccess: () => invalidate(),
    onError: (error) => handleServerError(error, 'Failed to move asset'),
  })
}

export function useCreateAssetGroup() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: createAssetGroup,
    onSuccess: () => invalidate(),
    onError: (error) =>
      handleServerError(error, 'Failed to create asset group'),
  })
}

export function useDeleteAssetGroup() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: (groupId: string) => deleteAssetGroup(groupId),
    onSuccess: () => {
      invalidate()
      toast.success('Asset group deleted')
    },
    onError: (error) =>
      handleServerError(error, 'Failed to delete asset group'),
  })
}

export function useMoveGroupsToUngrouped() {
  const invalidate = useInvalidateAssets()
  return useMutation({
    mutationFn: (groupIds: string[]) => moveGroupsToUngrouped(groupIds),
    onSuccess: () => {
      invalidate()
      toast.success('Assets moved to Ungrouped')
    },
    onError: (error) =>
      handleServerError(error, 'Failed to organize asset groups'),
  })
}
