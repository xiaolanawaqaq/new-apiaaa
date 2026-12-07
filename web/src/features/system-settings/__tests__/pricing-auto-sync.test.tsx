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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { PricingAutoSyncCard } from '../models/pricing-auto-sync-card'

const channels = [
  {
    id: 7,
    name: 'Upstream',
    base_url: 'https://upstream.example.com',
    status: 1,
  },
]

const baseOptions: Record<string, string> = {
  PricingAutoSyncEnabled: 'false',
  PricingAutoSyncIntervalHours: '24',
  PricingAutoSyncChannelIDs: '[]',
  PricingAutoSyncIncludePresets: 'true',
  PricingAutoSyncAddModels: 'false',
  PricingAutoSyncLastRun: '0',
  PricingAutoSyncLastResult: '',
}

function optionsPayload(values: Record<string, string>) {
  return {
    data: {
      success: true,
      message: '',
      data: Object.entries(values).map(([key, value]) => ({ key, value })),
    },
  }
}

function mockApi(initial: Record<string, string> = baseOptions) {
  const store = { ...initial }
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/option/') return optionsPayload(store)
    if (url === '/api/ratio_sync/channels') {
      return { data: { success: true, message: '', data: channels } }
    }
    throw new Error(`Unexpected GET ${url}`)
  })
  const put = vi.spyOn(api, 'put').mockImplementation(async (_url, body) => {
    const update = body as { key: string; value: string | boolean | number }
    store[update.key] = String(update.value)
    return { data: { success: true, message: '' } }
  })
  return { get, put, store }
}

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <PricingAutoSyncCard />
    </QueryClientProvider>
  )
}

describe('automatic upstream price sync settings', () => {
  it('shows the saved schedule and the last run summary', async () => {
    mockApi({
      ...baseOptions,
      PricingAutoSyncEnabled: 'true',
      PricingAutoSyncIntervalHours: '12',
      PricingAutoSyncChannelIDs: '[9,41]',
      PricingAutoSyncLastRun: '1765000000',
      PricingAutoSyncLastResult: JSON.stringify({
        ran_at: 1765000000,
        applied: 3,
        unchanged: 2,
        created_models: ['m'],
        errors: [{ source: 'Upstream(7)', error: 'boom' }],
        sources: ['Upstream(7)'],
      }),
    })
    renderCard()

    expect(await screen.findByLabelText('Sync interval (hours)')).toHaveValue(
      12
    )
    expect(
      screen.getByRole('switch', { name: 'Enable scheduled sync' })
    ).toBeChecked()
    expect(screen.getByText('Selected channel IDs: 9, 41')).toBeVisible()
    expect(screen.getByText('3 prices applied')).toBeVisible()
    expect(screen.getByText('2 unchanged')).toBeVisible()
    expect(screen.getByText('1 models created')).toBeVisible()
    expect(screen.getByText(/Last run:/)).not.toHaveTextContent('Never')

    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Failed sources (1)' }))
    expect(screen.getByText('Upstream(7)')).toBeVisible()
    expect(screen.getByText(': boom')).toBeVisible()
  })

  it('hides the interval while scheduled sync is disabled', async () => {
    mockApi()
    renderCard()

    expect(
      await screen.findByRole('switch', { name: 'Enable scheduled sync' })
    ).not.toBeChecked()
    expect(screen.queryByLabelText('Sync interval (hours)')).toBeNull()
    expect(screen.getByText('No sync has run yet.')).toBeVisible()
  })

  it('persists toggles and the interval through the option API', async () => {
    const { put } = mockApi()
    renderCard()
    const user = userEvent.setup()

    const saveButton = await screen.findByRole('button', {
      name: 'Save settings',
    })
    expect(saveButton).toBeDisabled()

    await user.click(screen.getByRole('switch', { name: 'Enable scheduled sync' }))
    const interval = screen.getByLabelText('Sync interval (hours)')
    await user.clear(interval)
    await user.type(interval, '6')
    await user.click(saveButton)

    await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
    expect(put).toHaveBeenCalledWith('/api/option/', {
      key: 'PricingAutoSyncEnabled',
      value: true,
    })
    expect(put).toHaveBeenCalledWith('/api/option/', {
      key: 'PricingAutoSyncIntervalHours',
      value: '6',
    })
    await waitFor(() => expect(saveButton).toBeDisabled())
  })

  it('rejects an interval outside the supported range', async () => {
    mockApi({ ...baseOptions, PricingAutoSyncEnabled: 'true' })
    renderCard()
    const user = userEvent.setup()

    const interval = await screen.findByLabelText('Sync interval (hours)')
    await user.clear(interval)
    await user.type(interval, '0')

    expect(
      screen.getByText(
        'Sync interval must be a whole number between 1 and 168 hours.'
      )
    ).toBeVisible()
    expect(screen.getByRole('button', { name: 'Save settings' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Sync now' })).toBeDisabled()
  })

  it('runs the sync now and refreshes the displayed last result', async () => {
    const result = {
      ran_at: 1765000100,
      applied: 5,
      unchanged: 1,
      created_models: [],
      errors: [],
      sources: ['Upstream(7)'],
    }
    const { store } = mockApi({
      ...baseOptions,
      PricingAutoSyncEnabled: 'true',
    })
    const post = vi.spyOn(api, 'post').mockImplementation(async (url) => {
      expect(url).toBe('/api/ratio_sync/auto/run')
      store.PricingAutoSyncLastRun = String(result.ran_at)
      store.PricingAutoSyncLastResult = JSON.stringify(result)
      return { data: { success: true, message: '', data: result } }
    })
    renderCard()
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'Sync now' }))

    expect(post).toHaveBeenCalledWith('/api/ratio_sync/auto/run', {})
    expect(await screen.findByText('5 prices applied')).toBeVisible()
  })

  it('shows the backend message when the sync fails', async () => {
    mockApi({ ...baseOptions, PricingAutoSyncEnabled: 'true' })
    vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: false,
        message: 'No enabled channels available',
      },
    })
    renderCard()
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'Sync now' }))

    expect(
      await screen.findByText('No enabled channels available')
    ).toBeVisible()
  })
})
