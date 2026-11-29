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
import { CloudUpload, Link2, X } from 'lucide-react'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'

import type { PlatformAssetGroup } from '../api'
import {
  ASSET_ACCEPT,
  ASSET_ERRORS,
  ASSET_MAX_FILES,
  ASSET_MAX_FILE_BYTES,
  ASSET_UNGROUPED,
  formatAssetBytes,
  isSupportedAssetFile,
  splitUrlLines,
} from '../constants'
import {
  useCreateAssetsFromUrls,
  useCreateAssetGroup,
  useUploadAsset,
} from '../hooks'

interface UploadAssetDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  groups: PlatformAssetGroup[]
  defaultGroupId?: string
  remainingBytes: number
}

type UploadTab = 'file' | 'url'

let fileSequence = 0
const fileKeys = new WeakMap<File, string>()

// Files are not stable across renders by name/size alone (duplicates are
// legal), so each File object gets one generated key for its lifetime.
function fileKey(file: File): string {
  let key = fileKeys.get(file)
  if (!key) {
    fileSequence += 1
    key = `asset-file-${fileSequence}`
    fileKeys.set(file, key)
  }
  return key
}

export function UploadAssetDialog(props: UploadAssetDialogProps) {
  const { t } = useTranslation()
  const [tab, setTab] = React.useState<UploadTab>('file')
  const [files, setFiles] = React.useState<File[]>([])
  const [urlText, setUrlText] = React.useState('')
  const [groupValue, setGroupValue] = React.useState(
    props.defaultGroupId || ASSET_UNGROUPED
  )
  const [newGroupName, setNewGroupName] = React.useState('')
  const [dragging, setDragging] = React.useState(false)

  const uploadAsset = useUploadAsset()
  const importUrls = useCreateAssetsFromUrls()
  const createGroup = useCreateAssetGroup()
  const busy = uploadAsset.isPending || importUrls.isPending

  React.useEffect(() => {
    if (props.open) {
      setGroupValue(props.defaultGroupId || ASSET_UNGROUPED)
    }
  }, [props.open, props.defaultGroupId])

  const addFiles = (incoming: FileList | File[]) => {
    const accepted: File[] = []
    for (const file of incoming) {
      if (!isSupportedAssetFile(file)) {
        toast.error(t(ASSET_ERRORS.UNSUPPORTED_TYPE))
        continue
      }
      if (file.size > ASSET_MAX_FILE_BYTES) {
        toast.error(
          `${file.name}: ${t(ASSET_ERRORS.FILE_TOO_LARGE)} (${formatAssetBytes(
            file.size
          )})`
        )
        continue
      }
      accepted.push(file)
    }
    setFiles((previous) => {
      const merged = [...previous, ...accepted]
      if (merged.length > ASSET_MAX_FILES) {
        toast.error(t(ASSET_ERRORS.TOO_MANY_FILES, { count: ASSET_MAX_FILES }))
        return merged.slice(0, ASSET_MAX_FILES)
      }
      return merged
    })
  }

  const resolveGroup = async (): Promise<{ groupId?: string } | null> => {
    if (groupValue === ASSET_UNGROUPED) return {}
    if (groupValue === '__new__') {
      const name = newGroupName.trim()
      if (!name) {
        toast.error(t('Enter a group name'))
        return null
      }
      const group = await createGroup.mutateAsync(name)
      return { groupId: group.logical_group_id }
    }
    return { groupId: groupValue }
  }

  const submitFiles = async () => {
    if (files.length === 0) {
      toast.error(t('Add at least one file'))
      return
    }
    const group = await resolveGroup()
    if (group === null) return
    let uploaded = 0
    for (const file of files) {
      try {
        await uploadAsset.mutateAsync({ file, groupId: group.groupId })
        uploaded += 1
      } catch (error) {
        handleServerError(error, t('Failed to upload asset'))
        break
      }
    }
    if (uploaded > 0) {
      toast.success(t('{{count}} asset(s) uploaded', { count: uploaded }))
      setFiles([])
      props.onOpenChange(false)
    }
  }

  const submitUrls = async () => {
    const urls = splitUrlLines(urlText)
    if (urls.length === 0) {
      toast.error(t(ASSET_ERRORS.EMPTY_URL))
      return
    }
    const group = await resolveGroup()
    if (group === null) return
    try {
      const result = await importUrls.mutateAsync({
        sourceUrls: urls,
        groupId: group.groupId,
      })
      if (result.items.length > 0) {
        toast.success(
          t('{{count}} asset(s) imported', { count: result.items.length })
        )
      }
      if (result.failed.length > 0) {
        toast.error(
          t('{{count}} URL(s) failed', { count: result.failed.length })
        )
      }
      setUrlText('')
      props.onOpenChange(false)
    } catch (error) {
      handleServerError(error, t('Failed to import asset URLs'))
    }
  }

  const usedByFiles = files.reduce((total, file) => total + file.size, 0)

  let submitLabel = t('Import URLs')
  if (busy) {
    submitLabel = t('Uploading...')
  } else if (tab === 'file') {
    submitLabel = t('Start Upload ({{count}})', { count: files.length })
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Upload Asset')}
      footer={
        <div className='flex w-full items-center justify-between gap-3'>
          <span className='text-muted-foreground text-xs'>
            {tab === 'file'
              ? t('Supports images, videos and audio, up to {{count}} files', {
                  count: ASSET_MAX_FILES,
                })
              : t('One URL per line, up to {{count}}', {
                  count: ASSET_MAX_FILES,
                })}
          </span>
          <div className='flex gap-2'>
            <Button
              variant='outline'
              onClick={() => props.onOpenChange(false)}
              disabled={busy}
            >
              {t('Cancel')}
            </Button>
            <Button
              onClick={() =>
                void (tab === 'file' ? submitFiles() : submitUrls())
              }
              disabled={busy}
            >
              <CloudUpload className='size-4' />
              {submitLabel}
            </Button>
          </div>
        </div>
      }
    >
      <div className='space-y-4'>
        <div className='bg-muted inline-flex rounded-full p-1'>
          <Button
            size='sm'
            variant={tab === 'file' ? 'default' : 'ghost'}
            className='rounded-full'
            onClick={() => setTab('file')}
          >
            {t('File Upload')}
          </Button>
          <Button
            size='sm'
            variant={tab === 'url' ? 'default' : 'ghost'}
            className='rounded-full'
            onClick={() => setTab('url')}
          >
            {t('Volcengine URL upload')}
          </Button>
        </div>

        {tab === 'file' ? (
          <div
            role='button'
            tabIndex={0}
            aria-label={t('Click or drag files here')}
            onClick={() => document.getElementById('asset-file-input')?.click()}
            onKeyDown={(event) => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault()
                document.getElementById('asset-file-input')?.click()
              }
            }}
            onDragOver={(event) => {
              event.preventDefault()
              setDragging(true)
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(event) => {
              event.preventDefault()
              setDragging(false)
              addFiles(event.dataTransfer.files)
            }}
            className={
              dragging
                ? 'border-primary bg-primary/5 flex flex-col items-center gap-2 rounded-xl border-2 border-dashed p-8 text-center'
                : 'border-border flex flex-col items-center gap-2 rounded-xl border-2 border-dashed p-8 text-center'
            }
          >
            <span className='bg-primary/10 text-primary flex size-12 items-center justify-center rounded-full'>
              <CloudUpload className='size-6' />
            </span>
            <p className='text-sm font-medium'>
              {t('Click or drag files here')}
            </p>
            <p className='text-muted-foreground text-xs'>
              {t('Supports images, videos and audio, multiple selection')}
            </p>
            <input
              id='asset-file-input'
              type='file'
              multiple
              accept={ASSET_ACCEPT}
              className='hidden'
              onChange={(event) => {
                if (event.target.files) addFiles(event.target.files)
                event.target.value = ''
              }}
            />
          </div>
        ) : (
          <div className='space-y-3'>
            <div className='rounded-lg border border-red-300 bg-red-50 p-3 text-xs leading-relaxed text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300'>
              <p className='mb-1 font-semibold'>
                {t('Important: temporary URLs may expire and break later use')}
              </p>
              <p>
                {t(
                  'We download each URL once and store a copy in our own OSS bucket, so the asset keeps working after the original link expires. Only public HTTP(S) URLs are accepted.'
                )}
              </p>
            </div>
            <Textarea
              rows={8}
              value={urlText}
              onChange={(event) => setUrlText(event.target.value)}
              placeholder={t('One URL per line, supports batch import')}
            />
          </div>
        )}

        <div className='space-y-1.5'>
          <div className='flex items-center gap-2'>
            <span className='text-sm'>{t('Asset Group')}</span>
            <Select
              value={groupValue}
              onValueChange={(value) => setGroupValue(String(value))}
            >
              <SelectTrigger size='sm' className='w-48'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ASSET_UNGROUPED}>
                  {t('Ungrouped')}
                </SelectItem>
                {props.groups.map((group) => (
                  <SelectItem
                    key={group.logical_group_id}
                    value={group.logical_group_id}
                  >
                    {group.name}
                  </SelectItem>
                ))}
                <SelectItem value='__new__'>{t('New group')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {groupValue === '__new__' ? (
            <input
              value={newGroupName}
              onChange={(event) => setNewGroupName(event.target.value)}
              placeholder={t('Enter a new group name')}
              aria-label={t('New group name')}
              className='border-input h-8 w-full rounded-md border bg-transparent px-2 text-sm'
            />
          ) : null}
          <p className='text-muted-foreground text-xs'>
            {t(
              'Assets without a selected group go to Ungrouped, created automatically on first upload.'
            )}
          </p>
        </div>

        <div className='space-y-2'>
          <div className='text-muted-foreground flex items-center gap-1 text-xs'>
            <Link2 className='size-3' />
            <span>
              {files.length > 0
                ? t('{{size}} selected', {
                    size: formatAssetBytes(usedByFiles),
                  })
                : t('No files added yet')}
            </span>
            <span className='ms-auto'>
              {t('{{used}} of {{quota}} available', {
                used: formatAssetBytes(
                  Math.max(props.remainingBytes - usedByFiles, 0)
                ),
                quota: formatAssetBytes(Math.max(props.remainingBytes, 0)),
              })}
            </span>
          </div>
          <ul className='space-y-1'>
            {files.map((file) => (
              <li
                key={fileKey(file)}
                className='bg-muted flex items-center justify-between gap-2 rounded-md px-2 py-1 text-xs'
              >
                <span className='truncate'>{file.name}</span>
                <span className='flex items-center gap-2'>
                  <span className='text-muted-foreground'>
                    {formatAssetBytes(file.size)}
                  </span>
                  <Button
                    size='icon-xs'
                    variant='ghost'
                    aria-label={t('Remove file')}
                    onClick={() =>
                      setFiles((previous) =>
                        previous.filter((candidate) => candidate !== file)
                      )
                    }
                  >
                    <X className='size-3' />
                  </Button>
                </span>
              </li>
            ))}
          </ul>
        </div>
      </div>
    </Dialog>
  )
}
