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
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import type { PlatformAsset, PlatformAssetGroup } from '../api'
import { ASSET_UNGROUPED, getAssetExpiry } from '../constants'

interface AssetRowProps {
  asset: PlatformAsset
  groups: PlatformAssetGroup[]
  onRename: (asset: PlatformAsset) => void
  onDelete: (asset: PlatformAsset) => void
  onMove: (asset: PlatformAsset, groupValue: string) => void
}

function AssetPreview(props: { asset: PlatformAsset }) {
  if (props.asset.asset_type === 'Image') {
    return (
      <img
        src={props.asset.source_url}
        alt={props.asset.name}
        loading='lazy'
        className='h-full w-full object-cover'
      />
    )
  }
  if (props.asset.asset_type === 'Video') {
    return (
      <video
        src={props.asset.source_url}
        className='h-full w-full object-cover'
        controls
        preload='metadata'
      />
    )
  }
  return (
    <audio
      src={props.asset.source_url}
      controls
      preload='metadata'
      className='w-full px-2'
    />
  )
}

function AssetExpiryLabel(props: { expiresAt: number }) {
  const { t } = useTranslation()
  const expiry = getAssetExpiry(props.expiresAt, Math.floor(Date.now() / 1000))
  if (expiry.kind === 'never') return null
  if (expiry.kind === 'today') {
    return (
      <p className='text-xs font-medium text-red-600 dark:text-red-400'>
        {t('Expires today')}
      </p>
    )
  }
  return (
    <p
      className={
        expiry.days <= 3
          ? 'text-xs font-medium text-amber-600 dark:text-amber-400'
          : 'text-muted-foreground text-xs'
      }
    >
      {t('Expires in {{days}} days', { days: expiry.days })}
    </p>
  )
}

export function AssetRow(props: AssetRowProps) {
  const { t } = useTranslation()

  return (
    <div className='bg-card flex flex-col gap-2 rounded-lg border p-3'>
      <div className='bg-muted flex h-32 items-center justify-center overflow-hidden rounded-md'>
        <AssetPreview asset={props.asset} />
      </div>
      <div className='min-w-0'>
        <p className='truncate text-sm font-medium' title={props.asset.name}>
          {props.asset.name}
        </p>
        <p className='text-muted-foreground truncate text-xs'>
          {props.asset.asset_type} · {props.asset.logical_id}
        </p>
        <AssetExpiryLabel expiresAt={props.asset.expires_at} />
      </div>
      <div className='flex flex-wrap items-center gap-1'>
        <CopyButton
          value={props.asset.source_url}
          variant='ghost'
          size='sm'
          tooltip={t('Copy asset URL')}
          className='h-7 px-2 text-xs'
        >
          {t('Copy URL')}
        </CopyButton>
        <Button
          size='xs'
          variant='ghost'
          onClick={() => props.onRename(props.asset)}
        >
          {t('Rename')}
        </Button>
        <Button
          size='xs'
          variant='ghost'
          className='text-destructive'
          onClick={() => props.onDelete(props.asset)}
        >
          {t('Delete')}
        </Button>
      </div>
      <Select
        value={props.asset.logical_group_id || ASSET_UNGROUPED}
        onValueChange={(value) => props.onMove(props.asset, String(value))}
      >
        <SelectTrigger
          size='sm'
          aria-label={t('Asset group')}
          className='w-full'
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ASSET_UNGROUPED}>{t('Ungrouped')}</SelectItem>
          {props.groups.map((group) => (
            <SelectItem
              key={group.logical_group_id}
              value={group.logical_group_id}
            >
              {group.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}
