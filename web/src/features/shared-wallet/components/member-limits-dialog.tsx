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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { requireServerSuccess } from '@/lib/server-error-message'

import { updateWalletMemberLimits } from '../api'
import {
  formToLimits,
  limitsToForm,
  type WalletLimitsForm,
} from '../lib/limits'
import type { WalletMember } from '../types'
import { WalletLimitsFields } from './wallet-limits-fields'

interface MemberLimitsDialogProps {
  member: WalletMember | null
  onOpenChange: (open: boolean) => void
}

export function MemberLimitsDialog(props: MemberLimitsDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // The parent remounts this dialog per member (key), so the form is
  // initialised once from the member it was opened for.
  const [form, setForm] = useState<WalletLimitsForm | null>(() =>
    props.member ? limitsToForm(props.member) : null
  )

  const limits = form ? formToLimits(form) : null
  const mutation = useMutation({
    mutationFn: async () => {
      if (!props.member || !limits) return
      requireServerSuccess(
        await updateWalletMemberLimits(props.member.user_id, limits)
      )
    },
    onSuccess: () => {
      toast.success(t('Limits saved'))
      void queryClient.invalidateQueries({ queryKey: ['wallet-members'] })
      props.onOpenChange(false)
    },
  })

  return (
    <Dialog
      open={props.member !== null}
      onOpenChange={props.onOpenChange}
      title={t('Member limits')}
      description={props.member?.username}
      contentHeight='auto'
      footer={
        <>
          <Button
            variant='outline'
            disabled={mutation.isPending}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={mutation.isPending || limits === null}
            onClick={() => mutation.mutate()}
          >
            {t('Save')}
          </Button>
        </>
      }
    >
      {form && (
        <WalletLimitsFields
          idPrefix='member-limits'
          value={form}
          onChange={setForm}
          disabled={mutation.isPending}
        />
      )}
    </Dialog>
  )
}
