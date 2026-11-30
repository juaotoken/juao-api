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
import { ImageIcon, Loader2, Search, Trash2, Upload } from 'lucide-react'
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupInput } from '@/components/ui/input-group'
import { Progress, ProgressTrack } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'

import type { PlatformAsset } from './api'
import { AssetRow } from './components/asset-row'
import { OrganizeGroupsDialog } from './components/organize-groups-dialog'
import { UploadAssetDialog } from './components/upload-asset-dialog'
import { ASSET_UNGROUPED, formatAssetBytes } from './constants'
import {
  useAssetGroups,
  useAssetList,
  useAssetStorageUsage,
  useDeleteAsset,
  useMoveAsset,
  useRenameAsset,
} from './hooks'
import type { AssetScope } from './types'

const SKELETON_KEYS = [
  'asset-skeleton-1',
  'asset-skeleton-2',
  'asset-skeleton-3',
]

const SIDEBAR_ITEM_CLASS =
  'hover:bg-muted w-full truncate rounded-md px-2 py-1.5 text-start text-sm'
const SIDEBAR_ACTIVE_CLASS =
  'bg-accent w-full truncate rounded-md px-2 py-1.5 text-start text-sm font-medium'

export function AssetLibrary() {
  const { t } = useTranslation()
  const [scope, setScope] = React.useState<AssetScope>({ kind: 'all' })
  const [keyword, setKeyword] = React.useState('')
  const [uploadOpen, setUploadOpen] = React.useState(false)
  const [organizeOpen, setOrganizeOpen] = React.useState(false)
  const [deleting, setDeleting] = React.useState<PlatformAsset | null>(null)
  const [renaming, setRenaming] = React.useState<PlatformAsset | null>(null)
  const [renameValue, setRenameValue] = React.useState('')

  const groupsQuery = useAssetGroups()
  const storage = useAssetStorageUsage()
  const assets = useAssetList({ scope, keyword })
  const deleteAsset = useDeleteAsset()
  const renameAsset = useRenameAsset()
  const moveAsset = useMoveAsset()

  const groups = React.useMemo(
    () => groupsQuery.data?.pages.flatMap((page) => page.items) ?? [],
    [groupsQuery.data]
  )
  const ungroupedCount = groupsQuery.data?.pages.at(-1)?.ungrouped_count ?? 0
  const assetsList = React.useMemo(
    () => assets.data?.pages.flatMap((page) => page.items) ?? [],
    [assets.data]
  )
  const total = assets.data?.pages.at(0)?.total ?? 0

  const usedBytes = storage.data?.used_bytes ?? 0
  const quotaBytes = storage.data?.quota_bytes ?? 0
  const retentionDays = storage.data?.retention_days ?? 0
  const remainingBytes = Math.max(quotaBytes - usedBytes, 0)
  const usedPercent =
    quotaBytes > 0 ? Math.min(100, (usedBytes / quotaBytes) * 100) : 0
  const defaultGroupId = scope.kind === 'group' ? scope.groupId : undefined

  const startRename = (asset: PlatformAsset) => {
    setRenaming(asset)
    setRenameValue(asset.name)
  }

  const handleMove = (asset: PlatformAsset, value: string) => {
    moveAsset.mutate({
      asset,
      groupId: value === ASSET_UNGROUPED ? undefined : value,
      ungrouped: value === ASSET_UNGROUPED,
    })
  }

  const renderAssets = () => {
    if (assets.isLoading) {
      return (
        <div className='grid gap-3 sm:grid-cols-2 xl:grid-cols-3'>
          {SKELETON_KEYS.map((key) => (
            <Skeleton key={key} className='h-64 w-full' />
          ))}
        </div>
      )
    }
    if (assetsList.length === 0) {
      return (
        <EmptyState
          icon={ImageIcon}
          title={t('No assets found')}
          description={t('Upload a file or import a URL to get started.')}
          bordered
        />
      )
    }
    return (
      <div className='grid gap-3 sm:grid-cols-2 xl:grid-cols-3'>
        {assetsList.map((asset) => (
          <AssetRow
            key={asset.logical_id}
            asset={asset}
            groups={groups}
            onRename={startRename}
            onDelete={setDeleting}
            onMove={handleMove}
          />
        ))}
      </div>
    )
  }

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('Asset Library')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            variant='outline'
            onClick={() => setOrganizeOpen(true)}
            disabled={groups.length === 0}
          >
            <Trash2 className='size-4' />
            {t('Organize groups')}
          </Button>
          <Button onClick={() => setUploadOpen(true)}>
            <Upload className='size-4' />
            {t('Upload Asset')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <div className='grid min-w-0 gap-4 lg:grid-cols-[220px_minmax(0,1fr)]'>
            <aside className='space-y-1'>
              <button
                type='button'
                onClick={() => setScope({ kind: 'all' })}
                className={
                  scope.kind === 'all'
                    ? SIDEBAR_ACTIVE_CLASS
                    : SIDEBAR_ITEM_CLASS
                }
              >
                {t('All Assets')}
              </button>
              <button
                type='button'
                onClick={() => setScope({ kind: 'ungrouped' })}
                className={
                  scope.kind === 'ungrouped'
                    ? SIDEBAR_ACTIVE_CLASS
                    : SIDEBAR_ITEM_CLASS
                }
              >
                {t('Ungrouped')}
                <span className='text-muted-foreground ms-1 text-xs'>
                  {ungroupedCount}
                </span>
              </button>
              <p className='text-muted-foreground px-2 pt-3 text-xs font-medium'>
                {t('Asset Groups')}
              </p>
              {groupsQuery.isLoading ? (
                <Skeleton className='h-7 w-full' />
              ) : (
                groups.map((group) => (
                  <button
                    key={group.logical_group_id}
                    type='button'
                    onClick={() =>
                      setScope({
                        kind: 'group',
                        groupId: group.logical_group_id,
                        name: group.name,
                      })
                    }
                    className={
                      scope.kind === 'group' &&
                      scope.groupId === group.logical_group_id
                        ? SIDEBAR_ACTIVE_CLASS
                        : SIDEBAR_ITEM_CLASS
                    }
                  >
                    {group.name}
                    <span className='text-muted-foreground ms-1 text-xs'>
                      {group.asset_count}
                    </span>
                  </button>
                ))
              )}
            </aside>

            <div className='min-w-0 space-y-4'>
              <div className='bg-card space-y-2 rounded-lg border p-3'>
                <div className='flex items-center justify-between text-sm'>
                  <span>{t('Storage')}</span>
                  <span className='text-muted-foreground text-xs'>
                    {formatAssetBytes(usedBytes)} /{' '}
                    {formatAssetBytes(quotaBytes)}
                  </span>
                </div>
                <p className='text-muted-foreground text-xs'>
                  {retentionDays > 0
                    ? t(
                        'Assets are kept for {{days}} days after upload and then deleted automatically.',
                        { days: retentionDays }
                      )
                    : t('Assets are kept until you delete them.')}
                </p>
                <Progress value={usedPercent}>
                  <ProgressTrack />
                </Progress>
                <InputGroup className='max-w-xs'>
                  <InputGroupInput
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                    placeholder={t('Search assets')}
                    aria-label={t('Search assets')}
                  />
                  <Search className='text-muted-foreground size-4' />
                </InputGroup>
              </div>

              {renderAssets()}

              {assets.hasNextPage ? (
                <div className='flex justify-center'>
                  <Button
                    variant='outline'
                    onClick={() => void assets.fetchNextPage()}
                    disabled={assets.isFetchingNextPage}
                  >
                    {assets.isFetchingNextPage ? (
                      <Loader2 className='size-4 animate-spin' />
                    ) : null}
                    {t('Load more')} ({assetsList.length}/{total})
                  </Button>
                </div>
              ) : null}
            </div>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <UploadAssetDialog
        open={uploadOpen}
        onOpenChange={setUploadOpen}
        groups={groups}
        defaultGroupId={defaultGroupId}
        remainingBytes={remainingBytes}
      />

      <OrganizeGroupsDialog
        open={organizeOpen}
        onOpenChange={setOrganizeOpen}
        groups={groups}
        ungroupedCount={ungroupedCount}
      />

      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title={t('Delete asset?')}
        desc={t(
          'This permanently deletes the asset and frees its storage space.'
        )}
        destructive
        confirmText={t('Delete')}
        isLoading={deleteAsset.isPending}
        handleConfirm={() => {
          if (!deleting) return
          deleteAsset.mutate(deleting, {
            onSettled: () => setDeleting(null),
          })
        }}
      />

      <Dialog
        open={renaming !== null}
        onOpenChange={(open) => {
          if (!open) setRenaming(null)
        }}
        title={t('Rename asset')}
        description={t('Enter a new name for this asset.')}
        footer={
          <div className='flex justify-end gap-2'>
            <Button variant='outline' onClick={() => setRenaming(null)}>
              {t('Cancel')}
            </Button>
            <Button
              disabled={renameAsset.isPending || renameValue.trim() === ''}
              onClick={() => {
                if (!renaming) return
                renameAsset.mutate(
                  { asset: renaming, name: renameValue.trim() },
                  { onSettled: () => setRenaming(null) }
                )
              }}
            >
              {t('Save')}
            </Button>
          </div>
        }
      >
        <Input
          value={renameValue}
          onChange={(event) => setRenameValue(event.target.value)}
          aria-label={t('Asset name')}
          placeholder={t('Enter asset name')}
        />
      </Dialog>
    </>
  )
}
