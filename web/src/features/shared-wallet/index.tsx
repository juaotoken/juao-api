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

import { EmptyState } from '@/components/empty-state'
import { SectionPageLayout } from '@/components/layout'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useAuthStore } from '@/stores/auth-store'

import { CreditsTab } from './components/credits-tab'
import { MembersTab } from './components/members-tab'
import { UsageTab } from './components/usage-tab'
import { useWalletMembershipSync } from './hooks/use-wallet-membership-sync'

type WalletMembersTab = 'members' | 'usage' | 'credits'

/** Paid primary account page: member limits, consumption summary, member top-ups. */
export function WalletMembers() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<WalletMembersTab>('members')
  const company = useAuthStore((s) => s.auth.user?.company_name)
  const isOwner = useAuthStore(
    (s) => (s.auth.user?.wallet_member_count ?? 0) > 0
  )
  // Re-check membership on this page too: the account may have been bound
  // (or its last member removed) since login.
  useWalletMembershipSync()

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {company ? `${t('Member quotas')} · ${company}` : t('Member quotas')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        {!isOwner && (
          <EmptyState
            title={t('You are not a paid primary account')}
            description={t(
              'This page lists the members who spend from your wallet. Members are added by the administrator; contact them if you need one.'
            )}
          />
        )}
        {isOwner && (
          <div className='mx-auto flex w-full max-w-7xl flex-col gap-4'>
            <Tabs
              value={tab}
              onValueChange={(value) => setTab(value as WalletMembersTab)}
            >
              <TabsList>
                <TabsTrigger value='members'>{t('Members')}</TabsTrigger>
                <TabsTrigger value='usage'>
                  {t('Consumption summary')}
                </TabsTrigger>
                <TabsTrigger value='credits'>{t('Member top-ups')}</TabsTrigger>
              </TabsList>
            </Tabs>
            {tab === 'members' && <MembersTab />}
            {tab === 'usage' && <UsageTab />}
            {tab === 'credits' && <CreditsTab />}
          </div>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
