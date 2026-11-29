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
import { Spinner } from '@/components/ui/spinner'
import { formatAssetBytes } from '@/features/assets/constants'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'

interface AssetQuotaState {
  quota_bytes: number
  used_bytes: number
  overridden: boolean
  default_quota_bytes: number
}

interface AssetQuotaResponse {
  success: boolean
  message?: string
  data: AssetQuotaState
}

const MEGABYTE = 1024 * 1024

interface AssetQuotaDialogProps {
  userId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function AssetQuotaDialog(props: AssetQuotaDialogProps) {
  const { t } = useTranslation()
  const [state, setState] = useState<AssetQuotaState | null>(null)
  const [value, setValue] = useState('')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [confirmReset, setConfirmReset] = useState(false)

  useEffect(() => {
    if (!props.open) {
      setState(null)
      return
    }
    let cancelled = false
    setLoading(true)
    void api
      .get<AssetQuotaResponse>(`/api/asset-quota?user_id=${props.userId}`)
      .then((res) => {
        if (cancelled) return
        if (res.data.success) {
          setState(res.data.data)
          setValue(String(Math.round(res.data.data.quota_bytes / MEGABYTE)))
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

  const submit = (quotaMB: number | null) => {
    setSaving(true)
    void api
      .post<AssetQuotaResponse>('/api/asset-quota', {
        user_id: props.userId,
        quota_mb: quotaMB ?? 0,
        reset_default: quotaMB === null,
      })
      .then((res) => {
        if (res.data.success) {
          setState(res.data.data)
          props.onOpenChange(false)
        } else {
          handleServerError(res.data, t('Failed to save asset quota'))
        }
      })
      .catch((error) =>
        handleServerError(error, t('Failed to save asset quota'))
      )
      .finally(() => setSaving(false))
  }

  const parsedMB = Number(value)
  const invalid =
    value.trim() === '' || !Number.isFinite(parsedMB) || parsedMB < 0

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={props.onOpenChange}
        title={t('Asset storage quota')}
        description={t(
          'Storage space this user may use for uploaded assets. The platform default applies until an override is saved.'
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
              variant='outline'
              onClick={() => setConfirmReset(true)}
              disabled={saving || !state?.overridden}
            >
              {t('Reset to default')}
            </Button>
            <Button
              onClick={() => submit(parsedMB)}
              disabled={saving || loading || invalid}
            >
              {saving ? <Loader2 className='size-4 animate-spin' /> : null}
              {t('Save')}
            </Button>
          </div>
        }
      >
        {loading ? (
          <div className='flex justify-center py-6'>
            <Spinner className='size-5' />
          </div>
        ) : (
          <div className='space-y-3'>
            <div className='text-muted-foreground text-xs'>
              {state
                ? t('Used {{used}} of {{quota}}', {
                    used: formatAssetBytes(state.used_bytes),
                    quota: formatAssetBytes(state.quota_bytes),
                  })
                : null}
              {state && !state.overridden
                ? ` · ${t('Using platform default ({{quota}})', {
                    quota: formatAssetBytes(state.default_quota_bytes),
                  })}`
                : null}
            </div>
            <div className='flex items-center gap-2'>
              <Input
                type='number'
                min={0}
                value={value}
                onChange={(event) => setValue(event.target.value)}
                aria-label={t('Quota (MB)')}
                className='max-w-40'
              />
              <span className='text-muted-foreground text-sm'>MB</span>
            </div>
          </div>
        )}
      </Dialog>

      <ConfirmDialog
        open={confirmReset}
        onOpenChange={setConfirmReset}
        title={t('Reset to platform default?')}
        desc={t(
          'The user will get the platform default asset storage quota again.'
        )}
        confirmText={t('Reset')}
        isLoading={saving}
        handleConfirm={() => {
          setConfirmReset(false)
          submit(null)
        }}
      />
    </>
  )
}
