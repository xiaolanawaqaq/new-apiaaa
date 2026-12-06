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
import { expect, test } from 'vitest'

import { relayChainClient } from '../relay-chain'

test('returns the user address a relay put first in the chain', () => {
  expect(relayChainClient('120.239.48.134, 10.0.0.6')).toBe('120.239.48.134')
  expect(relayChainClient('82.148.230.250, 10.0.0.6')).toBe('82.148.230.250')
})

test('skips the relay private hops that never name the end user', () => {
  expect(relayChainClient('10.0.0.6, 120.239.48.134')).toBe('120.239.48.134')
  expect(relayChainClient('192.168.1.5, 172.16.4.1, 203.0.113.9')).toBe(
    '203.0.113.9'
  )
})

test('ignores placeholders and malformed hops', () => {
  expect(relayChainClient('unknown, 120.239.48.134')).toBe('120.239.48.134')
  expect(relayChainClient('"120.239.48.134"')).toBe('120.239.48.134')
  expect(relayChainClient('not-an-ip, 10.0.0.6')).toBe('')
})

test('returns nothing when the chain has no public address', () => {
  expect(relayChainClient('')).toBe('')
  expect(relayChainClient(undefined)).toBe('')
  expect(relayChainClient('10.0.0.6, 192.168.1.1')).toBe('')
})

test('keeps a global IPv6 client', () => {
  expect(relayChainClient('2408:8207:1234::1, fd00::1')).toBe(
    '2408:8207:1234::1'
  )
})
