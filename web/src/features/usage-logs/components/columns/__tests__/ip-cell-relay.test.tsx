import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { beforeAll, expect, test, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import type { UsageLog } from '../../../data/schema'
import { useCommonLogsColumns } from '../common-logs-columns'
import { UsageLogsProvider } from '../../usage-logs-provider'

vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})

let i18n: ReturnType<typeof createInstance>
beforeAll(async () => {
  i18n = createInstance()
  await i18n.init({ lng: 'en', resources: { en }, interpolation: { escapeValue: false } })
})

// The real row from production: the relay forwarded its own client, then its
// private hop.
const log: UsageLog = {
  id: 22967,
  user_id: 2,
  created_at: 1796510460,
  type: 2,
  content: '',
  username: 'xiao',
  token_name: 'landam',
  model_name: 'deepseek-v4.1-flash',
  quota: 0,
  prompt_tokens: 0,
  completion_tokens: 0,
  use_time: 1,
  is_stream: false,
  channel: 8,
  channel_name: '',
  token_id: 5,
  group: 'default',
  ip: '82.157.178.5',
  other: JSON.stringify({
    admin_info: { forwarded_for: '120.239.48.134, 10.0.0.6' },
  }),
  request_id: 'req-x',
  upstream_request_id: '',
}

function Cells() {
  const columns = useCommonLogsColumns(true, false)
  // TanStack derives the id from accessorKey only once a table is built.
  const column = columns.find((item) => {
    const def: { id?: string; accessorKey?: string } = item
    return (def.id ?? def.accessorKey) === 'ip'
  }) as unknown as { cell: unknown }
  const renderCell = column.cell as (ctx: {
    row: { original: UsageLog }
  }) => React.ReactNode
  return <div>{renderCell({ row: { original: log } })}</div>
}

test('the IP cell shows the relay user address under the recorded IP', () => {
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      user: { id: 1, username: 'root', role: ROLE.SUPER_ADMIN },
      accessToken: 'x',
      accessExpiresAt: Math.floor(Date.now() / 1000) + 3600,
      bootstrapState: 'complete',
    },
  }))
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <Cells />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByText('82.157.178.5')).toBeVisible()
  expect(screen.getByText(/120\.239\.48\.134/)).toBeVisible()
})
