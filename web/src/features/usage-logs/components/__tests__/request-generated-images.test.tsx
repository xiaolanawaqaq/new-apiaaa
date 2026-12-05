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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { AxiosAdapter } from 'axios'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import type { GeneratedImage } from '../../types'
import { RequestGeneratedImages } from '../dialogs/request-generated-images'

const image: GeneratedImage = {
  id: 12,
  created_at: 1790000000,
  user_id: 7,
  username: 'alice',
  token_id: 3,
  token_name: 'prod',
  channel_id: 6,
  model_name: 'gpt-image-2.6',
  request_id: 'req-image-1',
  prompt: 'a red fox in snow',
  source_url: '',
  mime_type: 'image/png',
  size_bytes: 2048,
  expires_at: 0,
}

const originalAdapter = api.defaults.adapter
let queryClient: QueryClient
let respond: (url: URL) => unknown
const requests: URL[] = []
const adapter = vi.fn<AxiosAdapter>(async (config) => {
  const url = new URL(config.url ?? '', 'http://localhost')
  requests.push(url)
  return {
    data: respond(url),
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
  }
})

function renderSection(requestId = 'req-image-1') {
  return render(
    <QueryClientProvider client={queryClient}>
      <RequestGeneratedImages requestId={requestId} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  requests.length = 0
  respond = () => ({ success: true, data: [] })
  api.defaults.adapter = adapter
})

afterEach(() => {
  cleanup()
  queryClient.clear()
  api.defaults.adapter = originalAdapter
  vi.restoreAllMocks()
})

it('stays hidden when the request produced no image', async () => {
  const view = renderSection()

  await waitFor(() => expect(requests.length).toBe(1))
  expect(requests[0].pathname).toBe('/api/generated-images/by-request')
  expect(requests[0].searchParams.get('request_id')).toBe('req-image-1')
  expect(view.container).toBeEmptyDOMElement()
})

it('shows the stored images of a request with a link to each file', async () => {
  respond = () => ({ success: true, data: [image] })
  renderSection()

  const link = await screen.findByRole('link', { name: /a red fox in snow/i })
  expect(link).toHaveAttribute('href', '/api/generated-images/12/file')
  expect(
    screen.getByRole('img', { name: 'a red fox in snow' })
  ).toHaveAttribute('src', '/api/generated-images/12/file')
  expect(screen.getByText('Generated Images (1)')).toBeInTheDocument()
})

it('opens the original link instead of the stored file when the upstream only returned a link', async () => {
  respond = () => ({
    success: true,
    data: [{ ...image, source_url: 'https://cdn.example.com/a.png' }],
  })
  renderSection()

  const link = await screen.findByRole('link', { name: /a red fox in snow/i })
  expect(link).toHaveAttribute('href', 'https://cdn.example.com/a.png')
})

it('asks for nothing when the request id is empty', async () => {
  const user = userEvent.setup()
  const view = renderSection('')

  await user.click(document.body)
  expect(adapter).not.toHaveBeenCalled()
  expect(view.container).toBeEmptyDOMElement()
})
