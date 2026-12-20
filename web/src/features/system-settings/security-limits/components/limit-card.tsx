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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatTimestamp } from '@/lib/format'

import { useResetSecurityLimit } from '../hooks'
import { LIMIT_META } from '../lib/limits'
import type { LimitGroup, LimitsRange } from '../types'
import { BlockedDialog } from './blocked-dialog'
import { EditLimitDialog } from './edit-limit-dialog'

type LimitCardProps = {
  group: LimitGroup
  range: LimitsRange
  canConfigure: boolean
  canUnblock: boolean
}

function useLimitValueText(group: LimitGroup): string {
  const { t } = useTranslation()
  if (group.kind === 'session') {
    return t(
      '{{active}} active sessions; {{issuance}} issued per {{window}} seconds',
      {
        active: group.values?.active,
        issuance: group.values?.issuance,
        window: group.values?.issuance_window,
      }
    )
  }
  if (group.kind === 'health_check') {
    return group.values?.exempt
      ? t('On: {{path}} is not rate limited', { path: group.values?.path })
      : t('Off: health checks count towards the global API limit')
  }
  if (!group.rule?.enabled) return t('Off')
  return t('{{count}} requests per {{duration}} seconds', {
    count: group.rule.count,
    duration: group.rule.duration,
  })
}

export function LimitCard(props: LimitCardProps) {
  const { t } = useTranslation()
  const [editOpen, setEditOpen] = useState(false)
  const [blockedOpen, setBlockedOpen] = useState(false)
  const [resetOpen, setResetOpen] = useState(false)
  const reset = useResetSecurityLimit()
  const meta = LIMIT_META[props.group.id]
  const valueText = useLimitValueText(props.group)
  const sourceLabels = {
    override: t('Changed in admin'),
    env: t('Environment variable'),
    default: t('Code default'),
  }
  const title = t(meta?.titleKey ?? props.group.id)

  return (
    <div
      className='flex flex-col gap-3 rounded-lg border p-4'
      data-testid={`limit-card-${props.group.id}`}
    >
      <div className='flex flex-wrap items-start justify-between gap-2'>
        <div className='flex min-w-0 flex-col gap-1'>
          <h4 className='text-sm font-semibold'>{title}</h4>
          {meta && (
            <p className='text-muted-foreground text-xs'>{t(meta.effectKey)}</p>
          )}
        </div>
        <Badge
          variant={props.group.source === 'override' ? 'warning' : 'outline'}
        >
          {sourceLabels[props.group.source]}
        </Badge>
      </div>
      <div className='text-sm font-medium'>{valueText}</div>
      {props.group.source === 'override' && props.group.modified_by && (
        <p className='text-muted-foreground text-xs'>
          {t('Changed by {{user}} at {{time}}', {
            user: props.group.modified_by,
            time: formatTimestamp(props.group.modified_at ?? 0),
          })}
        </p>
      )}
      <div className='flex flex-wrap items-center gap-2'>
        {props.group.blocked !== undefined && (
          <Button
            size='sm'
            variant='outline'
            onClick={() => setBlockedOpen(true)}
          >
            {t('Limited now: {{count}}', { count: props.group.blocked })}
          </Button>
        )}
        <Button
          size='sm'
          variant='outline'
          disabled={!props.canConfigure}
          onClick={() => setEditOpen(true)}
          aria-label={t('Adjust {{name}}', { name: title })}
        >
          {t('Adjust')}
        </Button>
        {props.group.source === 'override' && (
          <Button
            size='sm'
            variant='ghost'
            disabled={!props.canConfigure}
            onClick={() => setResetOpen(true)}
          >
            {t('Restore default')}
          </Button>
        )}
      </div>
      {editOpen && (
        <EditLimitDialog
          group={props.group}
          range={props.range}
          open={editOpen}
          onOpenChange={setEditOpen}
        />
      )}
      {blockedOpen && (
        <BlockedDialog
          limit={props.group.id}
          title={title}
          canUnblock={props.canUnblock}
          open={blockedOpen}
          onOpenChange={setBlockedOpen}
        />
      )}
      <ConfirmDialog
        open={resetOpen}
        onOpenChange={setResetOpen}
        title={t('Restore default?')}
        desc={t(
          'The value goes back to the environment variable or code default on every node.'
        )}
        isLoading={reset.isPending}
        handleConfirm={() =>
          reset.mutate(props.group.id, { onSuccess: () => setResetOpen(false) })
        }
      />
    </div>
  )
}
