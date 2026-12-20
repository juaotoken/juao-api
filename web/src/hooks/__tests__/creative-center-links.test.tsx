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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, renderHook, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { NavLinkItem } from '@/components/layout/components/nav-link-item'
import type { NavLink } from '@/components/layout/types'
import { SidebarProvider } from '@/components/ui/sidebar'
import { DEFAULT_CREATIVE_CENTER_URL } from '@/lib/external-links'

import { useSidebarData } from '../use-sidebar-data'
import { useTopNavLinks } from '../use-top-nav-links'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: { to: string; children?: ReactNode }) => (
    <a href={props.to}>{props.children}</a>
  ),
  useLocation: (opts?: { select?: (l: { href: string }) => unknown }) =>
    opts?.select ? opts.select({ href: '/dashboard' }) : { href: '/dashboard' },
}))

const { NavGroup } = await import('@/components/layout/components/nav-group')

beforeEach(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
  vi.stubGlobal(
    'matchMedia',
    (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        addListener: () => undefined,
        removeListener: () => undefined,
      }) as unknown as MediaQueryList
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function wrapperWithStatus(status: Record<string, unknown>) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(['status'], status)
  return function Wrapper(props: { children: ReactNode }) {
    return (
      <QueryClientProvider client={client}>
        {props.children}
      </QueryClientProvider>
    )
  }
}

const CONFIGURED_URL = 'https://studio.example.com/app'

function sidebarChatUrls(status: Record<string, unknown>) {
  const { result } = renderHook(() => useSidebarData(), {
    wrapper: wrapperWithStatus(status),
  })
  const chat = result.current.navGroups.find((g) => g.id === 'chat')
  return chat?.items.map((item) => item.url)
}

describe('creative center sidebar link', () => {
  it('is listed right after Playground and marked external', () => {
    const { result } = renderHook(() => useSidebarData(), {
      wrapper: wrapperWithStatus({}),
    })
    const chat = result.current.navGroups.find((g) => g.id === 'chat')
    const urls = chat?.items.map((item) => item.url)
    expect(urls?.slice(0, 2)).toEqual([
      '/playground',
      DEFAULT_CREATIVE_CENTER_URL,
    ])
    const creative = chat?.items[1] as NavLink
    expect(creative.external).toBe(true)
  })

  it('opens the address configured in system information', () => {
    expect(
      sidebarChatUrls({ creative_center_url: CONFIGURED_URL })?.slice(0, 2)
    ).toEqual(['/playground', CONFIGURED_URL])
  })

  it('is hidden when the configured address is empty', () => {
    const urls = sidebarChatUrls({ creative_center_url: '' })
    expect(urls).not.toContain(DEFAULT_CREATIVE_CENTER_URL)
    expect(urls?.[0]).toBe('/playground')
    expect(urls).toHaveLength(2)
  })

  it('renders as a new-tab anchor in the sidebar', () => {
    const { result } = renderHook(() => useSidebarData(), {
      wrapper: wrapperWithStatus({}),
    })
    const chat = result.current.navGroups.find((g) => g.id === 'chat')
    if (!chat) throw new Error('chat group missing')
    const items = chat.items.filter((item) => item.type !== 'chat-presets')
    render(
      <SidebarProvider>
        <NavGroup title={chat.title} items={items} />
      </SidebarProvider>
    )
    const link = screen.getByRole('link', { name: /Creative Center/ })
    expect(link.getAttribute('href')).toBe(DEFAULT_CREATIVE_CENTER_URL)
    expect(link.getAttribute('target')).toBe('_blank')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
    const playground = screen.getByRole('link', { name: /Playground/ })
    expect(playground.getAttribute('target')).toBeNull()
  })
})

describe('creative center header link', () => {
  it('sits between Home and Console and opens in a new tab', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: wrapperWithStatus({}),
    })
    const titles = result.current.map((l) => l.title)
    expect(titles.slice(0, 3)).toEqual(['Home', 'Creative Center', 'Console'])
    const creative = result.current[1]
    expect(creative).toMatchObject({
      href: DEFAULT_CREATIVE_CENTER_URL,
      external: true,
    })

    render(<NavLinkItem link={creative} />)
    const anchor = screen.getByRole('link', { name: 'Creative Center' })
    expect(anchor.getAttribute('target')).toBe('_blank')
    expect(anchor.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('opens the address configured in system information', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: wrapperWithStatus({ creative_center_url: CONFIGURED_URL }),
    })
    expect(result.current[1]).toMatchObject({
      title: 'Creative Center',
      href: CONFIGURED_URL,
      external: true,
    })
  })

  it('is hidden when the configured address is empty', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: wrapperWithStatus({ creative_center_url: '  ' }),
    })
    expect(result.current.map((l) => l.title)).not.toContain('Creative Center')
  })

  it('is hidden when HeaderNavModules turns it off', () => {
    const { result } = renderHook(() => useTopNavLinks(), {
      wrapper: wrapperWithStatus({
        HeaderNavModules: JSON.stringify({ creative: false }),
      }),
    })
    expect(result.current.map((l) => l.title)).not.toContain('Creative Center')
  })
})
