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
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import { useUpdateSecurityLimit } from '../hooks'
import {
  ALWAYS_ON_LIMITS,
  isIntegerInRange,
  isRiskyCriticalChange,
  LIMIT_META,
} from '../lib/limits'
import type { LimitGroup, LimitsRange, LimitUpdate } from '../types'

type EditLimitDialogProps = {
  group: LimitGroup
  range: LimitsRange
  open: boolean
  onOpenChange: (open: boolean) => void
}

type NumberField = { key: keyof LimitUpdate; labelKey: string; max: number }

function numberFields(props: EditLimitDialogProps): NumberField[] {
  if (props.group.kind === 'session') {
    return [
      {
        key: 'active',
        labelKey: 'Max active sessions per user',
        max: props.range.max_count,
      },
      {
        key: 'issuance',
        labelKey: 'Max sessions issued per window',
        max: props.range.max_count,
      },
      {
        key: 'issuance_window',
        labelKey: 'Issuance window (seconds)',
        max: Number(
          props.group.defaults?.max_issuance_window ?? props.range.max_duration
        ),
      },
    ]
  }
  if (props.group.kind === 'rate') {
    return [
      {
        key: 'count',
        labelKey: 'Requests allowed',
        max: props.range.max_count,
      },
      {
        key: 'duration',
        labelKey: 'Window (seconds)',
        max: props.range.max_duration,
      },
    ]
  }
  return []
}

function initialValues(group: LimitGroup): Record<string, string> {
  if (group.kind === 'rate' && group.rule) {
    return {
      count: String(group.rule.count),
      duration: String(group.rule.duration),
    }
  }
  const values: Record<string, string> = {}
  for (const [key, value] of Object.entries(group.values ?? {})) {
    values[key] = String(value)
  }
  return values
}

function initialSwitch(group: LimitGroup): boolean {
  if (group.kind === 'health_check') return group.values?.exempt === true
  return group.rule?.enabled ?? true
}

export function EditLimitDialog(props: EditLimitDialogProps) {
  const { t } = useTranslation()
  const [values, setValues] = useState(() => initialValues(props.group))
  const [switchOn, setSwitchOn] = useState(() => initialSwitch(props.group))
  const [riskOpen, setRiskOpen] = useState(false)
  const update = useUpdateSecurityLimit()
  const fields = numberFields(props)
  const meta = LIMIT_META[props.group.id]
  const showSwitch =
    props.group.kind === 'health_check' ||
    (props.group.kind === 'rate' && !ALWAYS_ON_LIMITS.includes(props.group.id))

  const invalidField = fields.find((field) => {
    const min =
      field.key === 'count' ||
      field.key === 'active' ||
      field.key === 'issuance'
        ? props.range.min_count
        : props.range.min_duration
    return !isIntegerInRange(Number(values[field.key]), min, field.max)
  })

  const buildUpdate = (confirmRisk: boolean): LimitUpdate => {
    const body: LimitUpdate = {
      group: props.group.id,
      confirm_risk: confirmRisk,
    }
    for (const field of fields) {
      Object.assign(body, { [field.key]: Number(values[field.key]) })
    }
    if (props.group.kind === 'health_check') body.exempt = switchOn
    else if (showSwitch) body.enabled = switchOn
    return body
  }

  const save = async (confirmRisk: boolean) => {
    const result = await update.mutateAsync(buildUpdate(confirmRisk))
    if (result === 'risk') {
      setRiskOpen(true)
      return
    }
    setRiskOpen(false)
    props.onOpenChange(false)
  }

  const handleSave = () => {
    const risky = isRiskyCriticalChange(props.group.id, props.group.baseline, {
      enabled: switchOn,
      count: Number(values.count),
    })
    if (risky) {
      setRiskOpen(true)
      return
    }
    void save(false).catch(() => undefined)
  }

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={props.onOpenChange}
        title={t(meta?.titleKey ?? props.group.id)}
        description={meta ? t(meta.effectKey) : undefined}
        footer={
          <>
            <Button variant='outline' onClick={() => props.onOpenChange(false)}>
              {t('Cancel')}
            </Button>
            <Button
              onClick={handleSave}
              disabled={invalidField !== undefined || update.isPending}
            >
              {t('Save')}
            </Button>
          </>
        }
      >
        <div className='flex flex-col gap-4'>
          {showSwitch && (
            <div className='flex items-center justify-between gap-4'>
              <Label htmlFor='limit-switch'>
                {props.group.kind === 'health_check'
                  ? t('Exempt health checks')
                  : t('Enabled')}
              </Label>
              <Switch
                id='limit-switch'
                checked={switchOn}
                onCheckedChange={setSwitchOn}
              />
            </div>
          )}
          {fields.map((field) => (
            <div key={field.key} className='flex flex-col gap-1.5'>
              <Label htmlFor={`limit-${field.key}`}>{t(field.labelKey)}</Label>
              <Input
                id={`limit-${field.key}`}
                type='number'
                inputMode='numeric'
                value={values[field.key] ?? ''}
                aria-invalid={invalidField?.key === field.key}
                onChange={(event) =>
                  setValues({ ...values, [field.key]: event.target.value })
                }
              />
              <p className='text-muted-foreground text-xs'>
                {t('Allowed range: {{min}} – {{max}}', {
                  min:
                    field.key === 'issuance_window' || field.key === 'duration'
                      ? props.range.min_duration
                      : props.range.min_count,
                  max: field.max,
                })}
              </p>
            </div>
          ))}
        </div>
      </Dialog>
      <ConfirmDialog
        open={riskOpen}
        onOpenChange={setRiskOpen}
        destructive
        title={t('Weaken the login brute-force guard?')}
        desc={t(
          'The critical endpoint rate limit is the only protection against password guessing on login. Turning it off or raising it far above the default lets attackers try many more passwords.'
        )}
        confirmText={t('Save anyway')}
        isLoading={update.isPending}
        handleConfirm={() => void save(true).catch(() => undefined)}
      />
    </>
  )
}
