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

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getCurrencyLabel } from '@/lib/currency'
import { getEditableQuotaStep } from '@/lib/format'

import { inputToLimit, type WalletLimitsForm } from '../lib/limits'
import type { WalletPeriodType } from '../types'

const PERIOD_OPTIONS: { value: WalletPeriodType; labelKey: string }[] = [
  { value: '', labelKey: 'No period limit' },
  { value: 'day', labelKey: 'Daily' },
  { value: 'month', labelKey: 'Monthly' },
]

interface WalletLimitsFieldsProps {
  value: WalletLimitsForm
  onChange: (value: WalletLimitsForm) => void
  disabled?: boolean
  idPrefix: string
}

/** Total + periodic (daily / monthly) spending limits for a shared-wallet member. */
export function WalletLimitsFields(props: WalletLimitsFieldsProps) {
  const { t } = useTranslation()
  const currency = getCurrencyLabel()
  const step = getEditableQuotaStep()
  const totalInvalid = inputToLimit(props.value.total) === null
  const periodInvalid =
    props.value.periodType !== '' && inputToLimit(props.value.period) === null

  return (
    <div className='space-y-4'>
      <div className='space-y-2'>
        <Label htmlFor={`${props.idPrefix}-total`}>
          {t('Total limit ({{currency}})', { currency })}
        </Label>
        <Input
          id={`${props.idPrefix}-total`}
          type='number'
          min={0}
          step={step}
          placeholder={t('Empty = unlimited')}
          value={props.value.total}
          disabled={props.disabled}
          aria-invalid={totalInvalid ? true : undefined}
          onChange={(event) =>
            props.onChange({ ...props.value, total: event.target.value })
          }
          className='max-w-48'
        />
      </div>

      <div className='space-y-2'>
        <Label>{t('Period limit')}</Label>
        <div className='flex gap-1' role='group' aria-label={t('Period limit')}>
          {PERIOD_OPTIONS.map((option) => (
            <Button
              key={option.value || 'none'}
              type='button'
              size='sm'
              variant={
                props.value.periodType === option.value ? 'default' : 'outline'
              }
              aria-pressed={props.value.periodType === option.value}
              disabled={props.disabled}
              onClick={() =>
                props.onChange({ ...props.value, periodType: option.value })
              }
            >
              {t(option.labelKey)}
            </Button>
          ))}
        </div>
        {props.value.periodType !== '' && (
          <Input
            id={`${props.idPrefix}-period`}
            aria-label={t('Period limit amount ({{currency}})', { currency })}
            type='number'
            min={0}
            step={step}
            placeholder={t('Empty = unlimited')}
            value={props.value.period}
            disabled={props.disabled}
            aria-invalid={periodInvalid ? true : undefined}
            onChange={(event) =>
              props.onChange({ ...props.value, period: event.target.value })
            }
            className='max-w-48'
          />
        )}
        <p className='text-muted-foreground text-xs'>
          {t(
            'Daily and monthly limits reset at 00:00 Beijing time. Leave a field empty for no limit; 0 blocks all spending.'
          )}
        </p>
      </div>
    </div>
  )
}
