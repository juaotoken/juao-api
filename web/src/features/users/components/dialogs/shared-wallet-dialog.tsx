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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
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
import { requireServerSuccess } from '@/lib/server-error-message'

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
  const query = useQuery({
    queryKey: ['admin-user-wallet', props.userId],
    enabled: props.open,
    queryFn: async () =>
      requireServerSuccess(await getAdminUserWallet(props.userId)).data,
  })

  const renderBody = () => {
    if (query.isError) {
      return (
        <ErrorState
          title={t('Failed to load shared wallet')}
          onRetry={() => void query.refetch()}
          className='min-h-[200px]'
        />
      )
    }
    if (!query.data) {
      return (
        <div className='flex justify-center py-6'>
          <Spinner className='size-5' />
        </div>
      )
    }
    // Remount the editor whenever fresh data arrives so its form always
    // starts from what the server returned.
    return (
      <SharedWalletEditor
        key={query.dataUpdatedAt}
        state={query.data}
        userId={props.userId}
        username={props.username}
        currentQuota={props.currentQuota}
        onChanged={props.onChanged}
        onClose={() => props.onOpenChange(false)}
      />
    )
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Shared wallet')}
      description={t('Member: {{username}}', { username: props.username })}
      contentHeight='auto'
    >
      {renderBody()}
    </Dialog>
  )
}

interface SharedWalletEditorProps {
  state: AdminUserWallet
  userId: number
  username: string
  currentQuota: number
  onChanged: () => void
  onClose: () => void
}

interface WalletAction {
  run: () => Promise<unknown>
  done: string
}

function SharedWalletEditor(props: SharedWalletEditorProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const member = props.state.member
  const isOwner = props.state.member_count > 0
  const [ownerUsername, setOwnerUsername] = useState('')
  const [companyName, setCompanyName] = useState(props.state.company_name ?? '')
  const [form, setForm] = useState<WalletLimitsForm>(() =>
    member ? limitsToForm(member) : EMPTY_LIMITS_FORM
  )
  const [confirm, setConfirm] = useState<'bind' | 'unbind' | null>(null)
  const limits = formToLimits(form)

  const mutation = useMutation({
    mutationFn: async (action: WalletAction) =>
      requireServerSuccess(await action.run()),
    onSuccess: (_data, action) => {
      toast.success(action.done)
      props.onChanged()
      void queryClient.invalidateQueries({
        queryKey: ['admin-user-wallet', props.userId],
      })
    },
    onSettled: () => setConfirm(null),
  })
  const saving = mutation.isPending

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
            saving || companyName.trim() === (props.state.company_name ?? '')
          }
          onClick={() =>
            mutation.mutate({
              run: () => setAdminUserCompany(props.userId, companyName.trim()),
              done: t('Company name saved'),
            })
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

  const renderMemberSection = () => {
    if (member) {
      return (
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
      )
    }
    return (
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
            'After binding, this user spends through the primary account wallet and can no longer top up or buy plans. The primary account can adjust the limits below but cannot add or remove members.'
          )}
        </p>
      </div>
    )
  }

  if (isOwner) {
    return (
      <div className='space-y-5'>
        {companySection}
        <p className='text-sm'>
          {t(
            'This user is a paid primary account with {{count}} member(s). A primary account cannot be bound as a member.',
            { count: props.state.member_count }
          )}
        </p>
        <div className='flex justify-end'>
          <Button variant='outline' onClick={props.onClose}>
            {t('Close')}
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className='space-y-5'>
      {!member && companySection}
      {renderMemberSection()}
      <WalletLimitsFields
        idPrefix='admin-shared-wallet'
        value={form}
        onChange={setForm}
        disabled={saving}
      />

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
          <Button variant='outline' disabled={saving} onClick={props.onClose}>
            {t('Close')}
          </Button>
          <Button
            disabled={
              saving ||
              limits === null ||
              (!member && ownerUsername.trim() === '')
            }
            onClick={() => {
              if (!limits) return
              if (!member) {
                setConfirm('bind')
                return
              }
              mutation.mutate({
                run: () => updateAdminUserWallet(props.userId, limits),
                done: t('Limits saved'),
              })
            }}
          >
            {saving ? <Spinner className='size-4' /> : null}
            {member ? t('Save limits') : t('Bind')}
          </Button>
        </div>
      </div>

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
          mutation.mutate({
            run: () =>
              bindAdminUserWallet(props.userId, ownerUsername.trim(), limits),
            done: t('Bound to shared wallet'),
          })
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
          mutation.mutate({
            run: () => unbindAdminUserWallet(props.userId),
            done: t('Unbound from shared wallet'),
          })
        }
      />
    </div>
  )
}
