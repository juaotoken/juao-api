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
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Spinner } from '@/components/ui/spinner'

import type { PlatformAssetGroup } from '../api'
import { useMoveGroupsToUngrouped } from '../hooks'

interface OrganizeGroupsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  groups: PlatformAssetGroup[]
  ungroupedCount: number
}

export function OrganizeGroupsDialog(props: OrganizeGroupsDialogProps) {
  const { t } = useTranslation()
  const [selected, setSelected] = React.useState<string[]>([])
  const moveGroups = useMoveGroupsToUngrouped()

  React.useEffect(() => {
    if (props.open) setSelected([])
  }, [props.open])

  const toggle = (groupId: string) => {
    setSelected((previous) =>
      previous.includes(groupId)
        ? previous.filter((id) => id !== groupId)
        : [...previous, groupId]
    )
  }

  const submit = async () => {
    if (selected.length === 0) return
    await moveGroups.mutateAsync(selected)
    props.onOpenChange(false)
  }

  const selectedAssets = props.groups
    .filter((group) => selected.includes(group.logical_group_id))
    .reduce((total, group) => total + group.asset_count, 0)

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Organize asset groups')}
      description={t(
        'Moves the assets in the selected groups to Ungrouped and removes the emptied groups. Real-person verified groups are not affected.'
      )}
      footer={
        <div className='flex w-full items-center justify-between gap-3'>
          <span className='text-muted-foreground text-xs'>
            {t('Selected: {{selected}} / {{total}} assets', {
              selected: selectedAssets,
              total: props.groups.reduce(
                (total, group) => total + group.asset_count,
                props.ungroupedCount
              ),
            })}
          </span>
          <div className='flex gap-2'>
            <Button
              variant='outline'
              onClick={() => props.onOpenChange(false)}
              disabled={moveGroups.isPending}
            >
              {t('Cancel')}
            </Button>
            <Button
              onClick={() => void submit()}
              disabled={selected.length === 0 || moveGroups.isPending}
            >
              {moveGroups.isPending ? <Spinner className='size-4' /> : null}
              {t('Move to Ungrouped')}
            </Button>
          </div>
        </div>
      }
    >
      <ul className='max-h-96 space-y-1 overflow-y-auto'>
        <li className='flex items-center justify-between rounded-md px-2 py-1.5 text-sm'>
          <span>{t('Ungrouped')}</span>
          <span className='text-muted-foreground text-xs'>
            {props.ungroupedCount}
          </span>
        </li>
        {props.groups.map((group) => {
          const checked = selected.includes(group.logical_group_id)
          return (
            <li key={group.logical_group_id}>
              <label className='hover:bg-muted flex cursor-pointer items-center gap-3 rounded-md px-2 py-1.5 text-sm'>
                <Checkbox
                  checked={checked}
                  onCheckedChange={() => toggle(group.logical_group_id)}
                  aria-label={group.name}
                />
                <span className='truncate'>{group.name}</span>
                <span className='text-muted-foreground ms-auto text-xs'>
                  {group.asset_count}
                </span>
              </label>
            </li>
          )
        })}
      </ul>
    </Dialog>
  )
}
