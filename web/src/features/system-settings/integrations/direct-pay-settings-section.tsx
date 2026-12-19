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

import { CopyButton } from '@/components/copy-button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { updateSystemOption } from '../api'
import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsSection } from '../components/settings-section'
import {
  buildDirectPayOptionUpdates,
  type DirectPaySecretKey,
  type DirectPaySecrets,
  type DirectPaySettingsValues,
} from './direct-pay-options'

interface CheckResult {
  ok: boolean
  message: string
}

interface DirectPayCheck {
  wechat: CheckResult
  alipay: CheckResult
  notify_urls: { wechat: string; alipay: string }
}

interface Props {
  defaultValues: DirectPaySettingsValues
}

/**
 * Official WeChat Pay (Native + H5) and Alipay (当面付 + 手机网站支付).
 * When a channel is off, 微信 / 支付宝 keep going through epay.
 */
export function DirectPaySettingsSection(props: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [saved, setSaved] = useState(props.defaultValues)
  const [values, setValues] = useState(props.defaultValues)
  const [secrets, setSecrets] = useState<DirectPaySecrets>({})
  const [check, setCheck] = useState<DirectPayCheck | null>(null)

  const setValue = <K extends keyof DirectPaySettingsValues>(
    key: K,
    value: DirectPaySettingsValues[K]
  ) => setValues((previous) => ({ ...previous, [key]: value }))
  const setSecret = (key: DirectPaySecretKey, value: string) =>
    setSecrets((previous) => ({ ...previous, [key]: value }))

  const save = useMutation({
    mutationFn: async () => {
      const updates = buildDirectPayOptionUpdates(saved, values, secrets)
      for (const update of updates) {
        requireServerSuccess(await updateSystemOption(update))
      }
      return updates.length
    },
    onSuccess: (count) => {
      setSaved(values)
      setSecrets({})
      void queryClient.invalidateQueries({ queryKey: ['system-options'] })
      toast.success(
        count > 0 ? t('Setting updated successfully') : t('No changes to save')
      )
    },
    onError: (error) => handleServerError(error, t('Failed to update setting')),
  })

  const runCheck = useMutation({
    mutationFn: async () => {
      const res = await api.get('/api/option/direct-pay/check')
      return requireServerSuccess(res.data).data as DirectPayCheck
    },
    onSuccess: setCheck,
    onError: (error) => handleServerError(error, t('Check failed')),
  })

  const secretPlaceholder = t('Leave blank to keep the saved value')

  return (
    <SettingsSection title={t('Official WeChat Pay & Alipay')}>
      <Alert>
        <AlertDescription className='text-xs'>
          {t(
            'Pay directly with your own WeChat Pay and Alipay merchant accounts. When a channel is off, WeChat Pay and Alipay keep going through epay. All switches are off by default; mobile payment only takes effect when the channel itself is on.'
          )}
        </AlertDescription>
      </Alert>

      <div className='space-y-4'>
        <h4 className='text-sm font-semibold'>{t('Official WeChat Pay')}</h4>
        <div className='grid gap-4 sm:grid-cols-2'>
          <SettingsSwitchField
            controlId='wechat-pay-enabled'
            checked={values.WeChatPayEnabled}
            onCheckedChange={(v) => setValue('WeChatPayEnabled', v)}
            label={t('Enable QR code payment')}
            description={t('Native payment for desktop browsers')}
            className='py-0'
          />
          <SettingsSwitchField
            controlId='wechat-pay-h5-enabled'
            checked={values.WeChatPayH5Enabled}
            onCheckedChange={(v) => setValue('WeChatPayH5Enabled', v)}
            label={t('Enable H5 mobile payment')}
            description={t(
              'Requires H5 payment enabled in the merchant platform with the H5 payment domain configured'
            )}
            className='py-0'
          />
        </div>
        <div className='grid gap-4 sm:grid-cols-2'>
          <TextField
            id='wechat-mch-id'
            label={t('Merchant ID')}
            value={values.WeChatPayMchID}
            onChange={(v) => setValue('WeChatPayMchID', v)}
          />
          <TextField
            id='wechat-app-id'
            label={t('AppID (verified service / official account)')}
            value={values.WeChatPayAppID}
            onChange={(v) => setValue('WeChatPayAppID', v)}
          />
          <TextField
            id='wechat-cert-serial'
            label={t('Merchant API certificate serial number')}
            value={values.WeChatPayCertSerialNo}
            onChange={(v) => setValue('WeChatPayCertSerialNo', v)}
          />
          <TextField
            id='wechat-public-key-id'
            label={t('WeChat Pay public key ID')}
            value={values.WeChatPayPublicKeyID}
            onChange={(v) => setValue('WeChatPayPublicKeyID', v)}
          />
        </div>
        <SecretField
          id='wechat-private-key'
          multiline
          label={t('Merchant API certificate private key')}
          placeholder={secretPlaceholder}
          value={secrets.WeChatPayMerchantPrivateKey ?? ''}
          onChange={(v) => setSecret('WeChatPayMerchantPrivateKey', v)}
        />
        <SecretField
          id='wechat-public-key'
          multiline
          label={t('WeChat Pay public key')}
          placeholder={secretPlaceholder}
          value={secrets.WeChatPayPublicKey ?? ''}
          onChange={(v) => setSecret('WeChatPayPublicKey', v)}
        />
        <SecretField
          id='wechat-apiv3-key'
          label={t('APIv3 key')}
          placeholder={secretPlaceholder}
          value={secrets.WeChatPayAPIv3Key ?? ''}
          onChange={(v) => setSecret('WeChatPayAPIv3Key', v)}
        />
      </div>

      <Separator />

      <div className='space-y-4'>
        <h4 className='text-sm font-semibold'>{t('Official Alipay')}</h4>
        <div className='grid gap-4 sm:grid-cols-3'>
          <SettingsSwitchField
            controlId='alipay-enabled'
            checked={values.AlipayEnabled}
            onCheckedChange={(v) => setValue('AlipayEnabled', v)}
            label={t('Enable 当面付 QR code payment')}
            className='py-0'
          />
          <SettingsSwitchField
            controlId='alipay-wap-enabled'
            checked={values.AlipayWapEnabled}
            onCheckedChange={(v) => setValue('AlipayWapEnabled', v)}
            label={t('Enable mobile website payment')}
            className='py-0'
          />
          <SettingsSwitchField
            controlId='alipay-sandbox'
            checked={values.AlipaySandbox}
            onCheckedChange={(v) => setValue('AlipaySandbox', v)}
            label={t('Sandbox environment')}
            className='py-0'
          />
        </div>
        <TextField
          id='alipay-app-id'
          label={t('Application AppID')}
          value={values.AlipayAppID}
          onChange={(v) => setValue('AlipayAppID', v)}
        />
        <SecretField
          id='alipay-private-key'
          multiline
          label={t('Application private key')}
          placeholder={secretPlaceholder}
          value={secrets.AlipayAppPrivateKey ?? ''}
          onChange={(v) => setSecret('AlipayAppPrivateKey', v)}
        />
        <SecretField
          id='alipay-public-key'
          multiline
          label={t('Alipay public key')}
          placeholder={secretPlaceholder}
          value={secrets.AlipayPublicKey ?? ''}
          onChange={(v) => setSecret('AlipayPublicKey', v)}
        />
      </div>

      <div className='flex flex-wrap gap-2'>
        <Button
          type='button'
          onClick={() => save.mutate()}
          disabled={save.isPending}
        >
          {t('Save')}
        </Button>
        <Button
          type='button'
          variant='outline'
          onClick={() => runCheck.mutate()}
          disabled={runCheck.isPending}
        >
          {t('Check configuration')}
        </Button>
      </div>

      {check && (
        <div className='space-y-2 rounded-md border p-3 text-sm'>
          <CheckLine label={t('Official WeChat Pay')} result={check.wechat} />
          <CheckLine label={t('Official Alipay')} result={check.alipay} />
          <p className='text-muted-foreground pt-2 text-xs'>
            {t(
              'Payment notification URLs (configure them in the merchant platforms):'
            )}
          </p>
          <NotifyUrl label='WeChat Pay' value={check.notify_urls.wechat} />
          <NotifyUrl label='Alipay' value={check.notify_urls.alipay} />
        </div>
      )}
    </SettingsSection>
  )
}

function TextField(props: {
  id: string
  label: string
  value: string
  onChange: (value: string) => void
}) {
  return (
    <div className='grid gap-1.5'>
      <Label htmlFor={props.id}>{props.label}</Label>
      <Input
        id={props.id}
        value={props.value}
        onChange={(event) => props.onChange(event.target.value)}
      />
    </div>
  )
}

function SecretField(props: {
  id: string
  label: string
  placeholder: string
  value: string
  multiline?: boolean
  onChange: (value: string) => void
}) {
  return (
    <div className='grid gap-1.5'>
      <Label htmlFor={props.id}>{props.label}</Label>
      {props.multiline ? (
        <Textarea
          id={props.id}
          rows={3}
          autoComplete='off'
          className='font-mono text-xs'
          placeholder={props.placeholder}
          value={props.value}
          onChange={(event) => props.onChange(event.target.value)}
        />
      ) : (
        <Input
          id={props.id}
          type='password'
          autoComplete='new-password'
          placeholder={props.placeholder}
          value={props.value}
          onChange={(event) => props.onChange(event.target.value)}
        />
      )}
    </div>
  )
}

function CheckLine(props: { label: string; result: CheckResult }) {
  return (
    <div className='flex items-center justify-between gap-2'>
      <span>{props.label}</span>
      <span className={props.result.ok ? 'text-green-600' : 'text-destructive'}>
        {props.result.message}
      </span>
    </div>
  )
}

function NotifyUrl(props: { label: string; value: string }) {
  return (
    <div className='flex items-center gap-2'>
      <span className='text-muted-foreground w-24 shrink-0 text-xs'>
        {props.label}
      </span>
      <code className='bg-muted min-w-0 flex-1 truncate rounded px-2 py-1 text-xs'>
        {props.value}
      </code>
      <CopyButton value={props.value} aria-label={`Copy ${props.label}`} />
    </div>
  )
}
