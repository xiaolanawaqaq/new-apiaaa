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
import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, expect, test } from 'vitest'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { useCommonLogsColumns } from '../common-logs-columns'

function wrapper(props: { children: ReactNode }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return (
    <QueryClientProvider client={client}>{props.children}</QueryClientProvider>
  )
}

function setRole(role: number) {
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      user: { id: 7, username: 'someone', role },
      accessToken: 'test-access-token',
      accessExpiresAt: Math.floor(Date.now() / 1000) + 3600,
      bootstrapState: 'complete',
    },
  }))
}

function columnIds(isAdminView: boolean): string[] {
  const { result } = renderHook(
    () => useCommonLogsColumns(isAdminView, false),
    { wrapper }
  )
  // TanStack derives a column id from accessorKey only once the table is
  // built, so either field names the column.
  return result.current.map((column) => {
    const def: { id?: string; accessorKey?: string } = column
    return String(def.id ?? def.accessorKey)
  })
}

beforeEach(() => {
  useAuthStore.getState().auth.reset()
})

test('an administrator keeps the IP column in their own log view', () => {
  setRole(ROLE.ADMIN)
  // isAdminView is false for the "only mine" scope, which is the case here.
  expect(columnIds(false)).toContain('ip')
})

test('a regular user never gets the IP column', () => {
  setRole(ROLE.USER)
  expect(columnIds(false)).not.toContain('ip')
  expect(columnIds(true)).not.toContain('ip')
})

test('the root account sees the address in either view', () => {
  setRole(ROLE.SUPER_ADMIN)
  expect(columnIds(false)).toContain('ip')
  expect(columnIds(true)).toContain('ip')
})
