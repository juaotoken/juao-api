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
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import {
  bindAdminUserWallet,
  getAdminUserWallet,
  setAdminUserCompany,
  unbindAdminUserWallet,
  updateAdminUserWallet,
} from '@/features/shared-wallet/api'
import { WalletLimitsFields } from '@/features/shared-wallet/components/wallet-limits-fields'
import {
  formatRemaining,
  formatUsedOfLimit,
  periodLabel,
} from '@/features/shared-wallet/lib/display'
import {
  EMPTY_LIMITS_FORM,
  formToLimits,
  limitsToForm,
  type WalletLimitsForm,
} from '@/features/shared-wallet/lib/limits'
import type { AdminUserWallet } from '@/features/shared-wallet/types'
import { formatQuota } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

interface SharedWalletDialogProps {
  userId: number
  username: string
  currentQuota: number
  open: boolean
  onOpenChange: (open: boolean) => void
  onChanged: () => void
}

/** Administrator view: bind a user to a paid primary account, adjust its limits, or unbind. */
export function SharedWalletDialog(props: SharedWalletDialogProps) {
  const { t } = useTranslation()
  const [state, setState] = useState<AdminUserWallet | null>(null)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [ownerUsername, setOwnerUsername] = useState('')
  const [companyName, setCompanyName] = useState('')
  const [form, setForm] = useState<WalletLimitsForm>(EMPTY_LIMITS_FORM)
  const [confirm, setConfirm] = useState<'bind' | 'unbind' | null>(null)

  const load = async () => {
    setLoading(true)
    try {
      const res = await getAdminUserWallet(props.userId)
      if (!res.success) {
        handleServerError(res, t('Failed to load shared wallet'))
        return
      }
      setState(res.data)
      setCompanyName(res.data.company_name ?? '')
      setForm(
        res.data.member ? limitsToForm(res.data.member) : EMPTY_LIMITS_FORM
      )
    } catch (error) {
      handleServerError(error, t('Failed to load shared wallet'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!props.open) {
      setState(null)
      setOwnerUsername('')
      return
    }
    void load()
  }, [props.open, props.userId]) // oxlint-disable-line react-hooks/exhaustive-deps

  const limits = formToLimits(form)
  const member = state?.member ?? null
  const isOwner = (state?.member_count ?? 0) > 0

  const run = async (
    action: () => Promise<{ success: boolean; message?: string }>,
    done: string
  ) => {
    setSaving(true)
    try {
      const res = await action()
      if (!res.success) {
        handleServerError(res, t('Operation failed'))
        return
      }
      toast.success(done)
      props.onChanged()
      await load()
    } catch (error) {
      handleServerError(error, t('Operation failed'))
    } finally {
      setSaving(false)
      setConfirm(null)
    }
  }

  const renderBody = () => {
    if (loading || !state) {
      return (
        <div className='flex justify-center py-6'>
          <Spinner className='size-5' />
        </div>
      )
    }
    const companySection = (
      <div className='space-y-2'>
        <Label htmlFor='shared-wallet-company'>{t('Company name')}</Label>
        <div className='flex gap-2'>
          <Input
            id='shared-wallet-company'
            value={companyName}
            maxLength={64}
            disabled={saving}
            onChange={(event) => setCompanyName(event.target.value)}
            className='max-w-64'
          />
          <Button
            variant='outline'
            disabled={
              saving || companyName.trim() === (state.company_name ?? '')
            }
            onClick={() =>
              void run(
                () => setAdminUserCompany(props.userId, companyName.trim()),
                t('Company name saved')
              )
            }
          >
            {t('Save')}
          </Button>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Marks this account as a paid primary account representing a company. Users can be searched by company name; members inherit it.'
          )}
        </p>
      </div>
    )
    if (isOwner) {
      return (
        <div className='space-y-5'>
          {companySection}
          <p className='text-sm'>
            {t(
              'This user is a paid primary account with {{count}} member(s). A primary account cannot be bound as a member.',
              { count: state.member_count }
            )}
          </p>
        </div>
      )
    }
    return (
      <div className='space-y-5'>
        {!member && companySection}
        {member ? (
          <div className='bg-muted/50 space-y-1 rounded-lg p-3 text-sm'>
            <div>
              {t('Paid by primary account')}: <b>{member.owner_username}</b>
              {member.owner_company ? ` (${member.owner_company})` : ''}
            </div>
            <div className='text-muted-foreground'>
              {t('Total used')}:{' '}
              {formatUsedOfLimit(member.total_used, member.total_limit)}
            </div>
            {member.period_type !== '' && (
              <div className='text-muted-foreground'>
                {periodLabel(member)}:{' '}
                {formatUsedOfLimit(member.period_used, member.period_limit)}
                {' · '}
                {t('Remaining')}: {formatRemaining(member.period_remaining)}
              </div>
            )}
          </div>
        ) : (
          <div className='space-y-2'>
            <Label htmlFor='shared-wallet-owner'>
              {t('Primary account username')}
            </Label>
            <Input
              id='shared-wallet-owner'
              value={ownerUsername}
              disabled={saving}
              onChange={(event) => setOwnerUsername(event.target.value)}
              className='max-w-64'
            />
            <p className='text-muted-foreground text-xs'>
              {t(
                'After binding, this user spends and tops up through the primary account wallet. The primary account can adjust the limits below but cannot add or remove members.'
              )}
            </p>
          </div>
        )}
        <WalletLimitsFields
          idPrefix='admin-shared-wallet'
          value={form}
          onChange={setForm}
          disabled={saving}
        />
      </div>
    )
  }

  const footer = (
    <div className='flex w-full justify-between gap-2'>
      <div>
        {member && (
          <Button
            variant='destructive'
            disabled={saving}
            onClick={() => setConfirm('unbind')}
          >
            {t('Unbind')}
          </Button>
        )}
      </div>
      <div className='flex gap-2'>
        <Button
          variant='outline'
          disabled={saving}
          onClick={() => props.onOpenChange(false)}
        >
          {t('Close')}
        </Button>
        {!isOwner && state && (
          <Button
            disabled={
              saving ||
              limits === null ||
              (!member && ownerUsername.trim() === '')
            }
            onClick={() => {
              if (!limits) return
              if (member) {
                void run(
                  () => updateAdminUserWallet(props.userId, limits),
                  t('Limits saved')
                )
              } else {
                setConfirm('bind')
              }
            }}
          >
            {saving ? <Loader2 className='size-4 animate-spin' /> : null}
            {member ? t('Save limits') : t('Bind')}
          </Button>
        )}
      </div>
    </div>
  )

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={props.onOpenChange}
        title={t('Shared wallet')}
        description={t('Member: {{username}}', { username: props.username })}
        contentHeight='auto'
        footer={footer}
      >
        {renderBody()}
      </Dialog>

      <ConfirmDialog
        open={confirm === 'bind'}
        onOpenChange={(open) => !open && setConfirm(null)}
        title={t('Bind to shared wallet?')}
        desc={t(
          "{{username}}'s current balance {{balance}} will be moved into {{owner}}'s wallet, and all future charges and top-ups go to that wallet.",
          {
            username: props.username,
            balance: formatQuota(props.currentQuota),
            owner: ownerUsername.trim(),
          }
        )}
        confirmText={t('Bind')}
        isLoading={saving}
        handleConfirm={() => {
          if (!limits) return
          void run(
            () =>
              bindAdminUserWallet(props.userId, ownerUsername.trim(), limits),
            t('Bound to shared wallet')
          )
        }}
      />
      <ConfirmDialog
        open={confirm === 'unbind'}
        destructive
        onOpenChange={(open) => !open && setConfirm(null)}
        title={t('Unbind from shared wallet?')}
        desc={t(
          'The user returns to their own wallet starting from zero. Balance already moved to the primary account is not returned.'
        )}
        confirmText={t('Unbind')}
        isLoading={saving}
        handleConfirm={() =>
          void run(
            () => unbindAdminUserWallet(props.userId),
            t('Unbound from shared wallet')
          )
        }
      />
    </>
  )
}
