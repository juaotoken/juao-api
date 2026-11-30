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
import { Loader2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { formatAssetBytes } from '@/features/assets/constants'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'

export interface AssetSettingsState {
  quota_bytes: number
  used_bytes: number
  overridden: boolean
  default_quota_bytes: number
  retention_days: number
  retention_overridden: boolean
  default_retention_days: number
}

interface AssetSettingsResponse {
  success: boolean
  message?: string
  data: AssetSettingsState
}

type ResetTarget = 'quota' | 'retention'

const MEGABYTE = 1024 * 1024

function isNonNegativeInteger(value: string): boolean {
  return /^\d+$/.test(value.trim())
}

interface AssetQuotaDialogProps {
  userId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function AssetQuotaDialog(props: AssetQuotaDialogProps) {
  const { t } = useTranslation()
  const [state, setState] = useState<AssetSettingsState | null>(null)
  const [quotaValue, setQuotaValue] = useState('')
  const [retentionValue, setRetentionValue] = useState('')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [resetTarget, setResetTarget] = useState<ResetTarget | null>(null)

  const applyState = (next: AssetSettingsState) => {
    setState(next)
    setQuotaValue(String(Math.round(next.quota_bytes / MEGABYTE)))
    setRetentionValue(String(next.retention_days))
  }

  useEffect(() => {
    if (!props.open) {
      setState(null)
      return
    }
    let cancelled = false
    setLoading(true)
    void api
      .get<AssetSettingsResponse>(`/api/asset-quota?user_id=${props.userId}`)
      .then((res) => {
        if (cancelled) return
        if (res.data.success) {
          applyState(res.data.data)
        } else {
          handleServerError(res.data, t('Failed to read asset quota'))
        }
      })
      .catch((error) =>
        handleServerError(error, t('Failed to read asset quota'))
      )
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [props.open, props.userId, t])

  const send = (body: Record<string, unknown>, closeOnSuccess: boolean) => {
    setSaving(true)
    void api
      .post<AssetSettingsResponse>('/api/asset-quota', {
        user_id: props.userId,
        ...body,
      })
      .then((res) => {
        if (!res.data.success) {
          handleServerError(res.data, t('Failed to save asset quota'))
          return
        }
        applyState(res.data.data)
        if (closeOnSuccess) props.onOpenChange(false)
      })
      .catch((error) =>
        handleServerError(error, t('Failed to save asset quota'))
      )
      .finally(() => setSaving(false))
  }

  const quotaValid = isNonNegativeInteger(quotaValue)
  const retentionValid = isNonNegativeInteger(retentionValue)

  const save = () => {
    if (!state) return
    const body: Record<string, unknown> = {}
    const quotaMB = Number(quotaValue)
    if (quotaMB !== Math.round(state.quota_bytes / MEGABYTE)) {
      body.quota_mb = quotaMB
    }
    const retentionDays = Number(retentionValue)
    if (retentionDays !== state.retention_days) {
      body.retention_days = retentionDays
    }
    if (Object.keys(body).length === 0) {
      props.onOpenChange(false)
      return
    }
    send(body, true)
  }

  const describeRetention = (days: number) =>
    days > 0 ? t('{{days}} days', { days }) : t('Keep forever')

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={props.onOpenChange}
        title={t('Asset library settings')}
        description={t(
          'Per-user overrides for storage quota and retention. Without an override the platform default applies.'
        )}
        footer={
          <div className='flex justify-end gap-2'>
            <Button
              variant='outline'
              onClick={() => props.onOpenChange(false)}
              disabled={saving}
            >
              {t('Cancel')}
            </Button>
            <Button
              onClick={save}
              disabled={saving || loading || !quotaValid || !retentionValid}
            >
              {saving ? <Loader2 className='size-4 animate-spin' /> : null}
              {t('Save')}
            </Button>
          </div>
        }
      >
        {loading || !state ? (
          <div className='flex justify-center py-6'>
            <Spinner className='size-5' />
          </div>
        ) : (
          <div className='space-y-5'>
            <section className='space-y-2'>
              <div className='flex items-center justify-between gap-2'>
                <Label htmlFor='asset-quota-mb'>
                  {t('Storage quota (MB)')}
                </Label>
                <Button
                  size='xs'
                  variant='ghost'
                  disabled={saving || !state.overridden}
                  onClick={() => setResetTarget('quota')}
                >
                  {t('Reset to default')}
                </Button>
              </div>
              <Input
                id='asset-quota-mb'
                type='number'
                min={0}
                step={1}
                value={quotaValue}
                aria-invalid={quotaValid ? undefined : true}
                onChange={(event) => setQuotaValue(event.target.value)}
                className='max-w-40'
              />
              <p className='text-muted-foreground text-xs'>
                {t('Used {{used}} of {{quota}}', {
                  used: formatAssetBytes(state.used_bytes),
                  quota: formatAssetBytes(state.quota_bytes),
                })}
                {state.overridden
                  ? ''
                  : ` · ${t('Using platform default ({{quota}})', {
                      quota: formatAssetBytes(state.default_quota_bytes),
                    })}`}
              </p>
            </section>

            <section className='space-y-2'>
              <div className='flex items-center justify-between gap-2'>
                <Label htmlFor='asset-retention-days'>
                  {t('Retention (days)')}
                </Label>
                <Button
                  size='xs'
                  variant='ghost'
                  disabled={saving || !state.retention_overridden}
                  onClick={() => setResetTarget('retention')}
                >
                  {t('Reset to default')}
                </Button>
              </div>
              <Input
                id='asset-retention-days'
                type='number'
                min={0}
                step={1}
                value={retentionValue}
                aria-invalid={retentionValid ? undefined : true}
                onChange={(event) => setRetentionValue(event.target.value)}
                className='max-w-40'
              />
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Counted from upload time; 0 keeps assets forever. Currently: {{value}}',
                  { value: describeRetention(state.retention_days) }
                )}
                {state.retention_overridden
                  ? ''
                  : ` · ${t('Using platform default ({{value}})', {
                      value: describeRetention(state.default_retention_days),
                    })}`}
              </p>
            </section>
          </div>
        )}
      </Dialog>

      <ConfirmDialog
        open={resetTarget !== null}
        onOpenChange={(open) => {
          if (!open) setResetTarget(null)
        }}
        title={t('Reset to platform default?')}
        desc={
          resetTarget === 'retention'
            ? t(
                'The user will follow the platform default asset retention again.'
              )
            : t(
                'The user will get the platform default asset storage quota again.'
              )
        }
        confirmText={t('Reset')}
        isLoading={saving}
        handleConfirm={() => {
          const target = resetTarget
          setResetTarget(null)
          send(
            target === 'retention'
              ? { reset_retention: true }
              : { reset_default: true },
            false
          )
        }}
      />
    </>
  )
}
