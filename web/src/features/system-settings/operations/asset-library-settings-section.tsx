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
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'

// Mirrors setting.AssetMaxRetentionDays and the AssetDefaultQuotaMB bound
// enforced by the backend option validator.
export const ASSET_MAX_RETENTION_DAYS = 3650
export const ASSET_MAX_QUOTA_MB = 1024 * 1024

const createAssetLibrarySchema = (t: (key: string) => string) =>
  z.object({
    AssetDefaultQuotaMB: z
      .number()
      .int(t('Enter a whole number'))
      .min(0, t('Enter a whole number'))
      .max(ASSET_MAX_QUOTA_MB, t('Value is too large')),
    AssetRetentionDays: z
      .number()
      .int(t('Enter a whole number'))
      .min(0, t('Enter a whole number'))
      .max(ASSET_MAX_RETENTION_DAYS, t('Value is too large')),
  })

export type AssetLibrarySettingsValues = z.infer<
  ReturnType<typeof createAssetLibrarySchema>
>

interface AssetLibrarySettingsSectionProps {
  defaultValues: AssetLibrarySettingsValues
}

export function AssetLibrarySettingsSection(
  props: AssetLibrarySettingsSectionProps
) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const form = useForm<AssetLibrarySettingsValues>({
    resolver: zodResolver(createAssetLibrarySchema(t)),
    defaultValues: props.defaultValues,
  })

  useResetForm(form, props.defaultValues)

  const onSubmit = async (values: AssetLibrarySettingsValues) => {
    if (
      values.AssetDefaultQuotaMB !== props.defaultValues.AssetDefaultQuotaMB
    ) {
      await updateOption.mutateAsync({
        key: 'AssetDefaultQuotaMB',
        value: String(values.AssetDefaultQuotaMB),
      })
    }
    if (values.AssetRetentionDays !== props.defaultValues.AssetRetentionDays) {
      await updateOption.mutateAsync({
        key: 'AssetRetentionDays',
        value: String(values.AssetRetentionDays),
      })
    }
  }

  return (
    <SettingsSection title={t('Asset Library')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)} autoComplete='off'>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save asset library settings'
          />
          <FormField
            control={form.control}
            name='AssetDefaultQuotaMB'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Default storage quota (MB)')}</FormLabel>
                <FormControl>
                  <Input
                    type='number'
                    min={0}
                    step={1}
                    {...safeNumberFieldProps(field)}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Applies to users without a per-user quota. Set individual users from the user list.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='AssetRetentionDays'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Default retention (days)')}</FormLabel>
                <FormControl>
                  <Input
                    type='number'
                    min={0}
                    step={1}
                    {...safeNumberFieldProps(field)}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Assets are deleted this many days after upload; 0 keeps them forever. Applies to users without a per-user retention. Cleanup runs hourly.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
