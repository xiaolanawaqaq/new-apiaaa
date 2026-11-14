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
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { Channels } from '../index'
import type { Channel, ChannelHealthItem } from '../types'

const clients: QueryClient[] = []

function channel(id: number): Channel {
  return {
    id,
    type: 1,
    key: '',
    status: 1,
    name: `Channel ${id}`,
    created_time: 0,
    test_time: 0,
    response_time: 0,
    other: '',
    balance: 0,
    balance_updated_time: 0,
    models: 'gpt-4o',
    group: 'default',
    used_quota: 0,
    other_info: '',
    remark: '',
    max_input_tokens: 0,
    channel_info: {
      is_multi_key: false,
      multi_key_size: 0,
      multi_key_polling_index: 0,
      multi_key_mode: 'random',
    },
    settings: '{}',
  }
}

function healthItem(id: number, status: number): ChannelHealthItem {
  return {
    id,
    name: `Channel ${id}`,
    type: 1,
    status,
    groups: ['default'],
    priority: 0,
    weight: 0,
    response_time: 0,
    test_time: 0,
    dispatch: {
      attempts: 4,
      successes: 2,
      failures: 2,
      temporary_failures: 2,
      balance_exhausted: 0,
      in_flight: 0,
      ewma_latency_ms: 1200,
      last_error_status: 502,
      last_success_at: 0,
      last_failure_at: 0,
      updated_at: 0,
    },
  }
}

function mockChannelsApi(overrides: { health?: () => Promise<unknown> } = {}) {
  return vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/channel/health') {
      if (overrides.health) {
        return { data: await overrides.health() }
      }
      return {
        data: {
          success: true,
          data: {
            items: [
              healthItem(2, 2),
              healthItem(3, 3),
              healthItem(4, 2),
              healthItem(5, 1),
            ],
            counts: { enabled: 1, auto_disabled: 1, manual_disabled: 2 },
            total: 4,
          },
        },
      }
    }
    if (url === '/api/channel/ops') {
      return {
        data: { success: true, data: { retry_times: 0 } },
      }
    }
    if (url === '/api/channel' || url === '/api/channel/search') {
      return {
        data: {
          success: true,
          data: {
            items: Array.from({ length: 7 }, (_, index) => channel(index + 1)),
            total: 7,
            type_counts: { 1: 7 },
          },
        },
      }
    }
    if (url === '/api/channel/priority/order') {
      return {
        data: {
          success: true,
          data: { revision: 'test', items: [], changes: [] },
        },
      }
    }
    if (url === '/api/group/') {
      return { data: { success: true, data: ['default'] } }
    }
    return { data: { success: true, data: [] } }
  })
}

async function mountChannels() {
  const root = createRootRoute()
  const authenticated = createRoute({
    getParentRoute: () => root,
    id: '_authenticated',
  })
  const channels = createRoute({
    getParentRoute: () => authenticated,
    path: '/channels/',
    validateSearch: (search) => ({ page: 1, pageSize: 100, ...search }),
    component: () => <Channels />,
  })
  const router = createRouter({
    routeTree: root.addChildren([authenticated.addChildren([channels])]),
    history: createMemoryHistory({ initialEntries: ['/channels/'] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await screen.findByRole('region', { name: 'Channels' })
}

beforeEach(() => {
  localStorage.clear()
  localStorage.setItem('channels:view-mode', 'card')
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'test',
    display_name: 'Test',
    role: 100,
    group: 'default',
  })
})

afterEach(() => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  vi.restoreAllMocks()
  localStorage.clear()
})

test('channel health starts collapsed so the list gets the remaining height', async () => {
  mockChannelsApi()
  await mountChannels()

  const health = screen.getByRole('button', { name: 'Expand' })
  expect(health).toHaveAttribute('aria-expanded', 'false')
  // Collapsed summary keeps the counts reachable without expanding.
  expect(await screen.findByText(/1 Enabled/)).toBeVisible()
})

test('expanding channel health keeps a separate scrollable list and footer pagination', async () => {
  mockChannelsApi()
  await mountChannels()

  await userEvent.setup().click(screen.getByRole('button', { name: 'Expand' }))
  const collapse = await screen.findByRole('button', { name: 'Collapse' })
  expect(collapse).toHaveAttribute('aria-expanded', 'true')
  expect(await screen.findByText('Needs attention')).toBeVisible()

  const list = screen.getByRole('region', { name: 'Channels' })
  // The list must sit inside a height-constrained flex wrapper that yields the
  // remaining space, rather than being sized to the whole content box.
  let constrained = list.parentElement
  while (constrained && !constrained.className.includes('overflow-hidden')) {
    constrained = constrained.parentElement
  }
  expect(constrained).not.toBeNull()
  expect(constrained?.className).toContain('min-h-0')
  expect(constrained?.className).toContain('flex-1')

  // Pagination lives in the page footer, outside the scrolling list.
  const footerPager = screen.getByRole('button', { name: 'Go to next page' })
  expect(list.contains(footerPager)).toBe(false)
  expect(footerPager).toBeVisible()
})

test('collapsing channel health again returns the full height to the list', async () => {
  mockChannelsApi()
  await mountChannels()
  const user = userEvent.setup()

  await user.click(screen.getByRole('button', { name: 'Expand' }))
  await screen.findByText('Needs attention')
  await user.click(screen.getByRole('button', { name: 'Collapse' }))

  await waitFor(() =>
    expect(screen.queryByText('Needs attention')).not.toBeInTheDocument()
  )
  expect(screen.getByRole('button', { name: 'Expand' })).toHaveAttribute(
    'aria-expanded',
    'false'
  )
})

test('channel health load failure stays collapsed and leaves the list usable', async () => {
  mockChannelsApi({
    health: async () => ({ success: false, message: 'health unavailable' }),
  })
  await mountChannels()

  expect(screen.getByRole('button', { name: 'Expand' })).toHaveAttribute(
    'aria-expanded',
    'false'
  )
  const list = screen.getByRole('region', { name: 'Channels' })
  expect(await within(list).findAllByText(/Channel 1/)).not.toHaveLength(0)
})
