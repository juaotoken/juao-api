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

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import { AuditList } from './components/audit-list'
import { LimitCard } from './components/limit-card'
import { LookupPanel } from './components/lookup-panel'
import { useSecurityLimits } from './hooks'
import { LIMIT_META, MARK_LABELS } from './lib/limits'
import type { LimitGroup, SecurityLimitsOverview } from './types'

function LimitGroupSection(props: {
  title: string
  groups: LimitGroup[]
  overview: SecurityLimitsOverview
  canConfigure: boolean
  canUnblock: boolean
}) {
  return (
    <section className='flex flex-col gap-3'>
      <h3 className='text-base font-semibold'>{props.title}</h3>
      <div className='grid gap-3 lg:grid-cols-2'>
        {props.groups.map((group) => (
          <LimitCard
            key={group.id}
            group={group}
            range={props.overview.limits_range}
            canConfigure={props.canConfigure && !props.overview.read_only}
            canUnblock={props.canUnblock && !props.overview.read_only}
          />
        ))}
      </div>
    </section>
  )
}

export function AccessLimitsPage() {
  const { t } = useTranslation()
  const user = useAuthStore((s) => s.auth.user)
  const overview = useSecurityLimits()
  const canConfigure = hasPermission(
    user,
    ADMIN_PERMISSION_RESOURCES.SECURITY_LIMITS,
    ADMIN_PERMISSION_ACTIONS.CONFIGURE
  )
  const canUnblock = hasPermission(
    user,
    ADMIN_PERMISSION_RESOURCES.SECURITY_LIMITS,
    ADMIN_PERMISSION_ACTIONS.UNBLOCK
  )
  const data = overview.data

  const bySection = (section: 'account' | 'frequency') =>
    (data?.limits ?? []).filter(
      (group) => LIMIT_META[group.id]?.section === section
    )

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Access limits')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-6'>
          {overview.isLoading && (
            <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
          )}
          {overview.isError && !data && (
            <ErrorState
              title={t('Failed to load settings')}
              onRetry={() => void overview.refetch()}
            />
          )}
          {data && (
            <>
              {data.read_only && (
                <Alert variant='destructive'>
                  <AlertDescription>
                    {t(
                      'Redis is unreachable, so limits cannot be changed or cleared right now. Rate limiting keeps working.'
                    )}
                  </AlertDescription>
                </Alert>
              )}
              <LookupPanel canUnblock={canUnblock && !data.read_only} />
              <LimitGroupSection
                title={t('Login and account')}
                groups={bySection('account')}
                overview={data}
                canConfigure={canConfigure}
                canUnblock={canUnblock}
              />
              <LimitGroupSection
                title={t('Request frequency')}
                groups={bySection('frequency')}
                overview={data}
                canConfigure={canConfigure}
                canUnblock={canUnblock}
              />
              <section className='flex flex-col gap-2'>
                <h3 className='text-base font-semibold'>{t('Fixed limits')}</h3>
                <ul className='text-muted-foreground list-disc ps-5 text-sm'>
                  {data.fixed_limits.map((limit) => (
                    <li key={limit.id}>
                      {t(MARK_LABELS[limit.id] ?? limit.id)}
                      {': '}
                      {t('{{count}} requests per {{duration}} seconds', {
                        count: limit.count,
                        duration: limit.duration,
                      })}
                    </li>
                  ))}
                  <li>
                    {t(
                      'Model request rate limits, token limits and SSRF protection are set on their own pages in this category.'
                    )}
                  </li>
                </ul>
              </section>
              <AuditList />
            </>
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
