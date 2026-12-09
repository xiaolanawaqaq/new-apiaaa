import { createHash } from 'node:crypto'

import { afterEach, describe, expect, it, vi } from 'vitest'

import { sha256Hex, solveProofOfWork } from '../human-verification'

describe('sha256Hex', () => {
  it('matches the platform digest for the payloads a challenge hashes', () => {
    const encoder = new TextEncoder()
    for (const value of ['', 'abc', 'seed:0', 'abc123:4096', 'x'.repeat(200)]) {
      const expected = createHash('sha256').update(value).digest('hex')
      expect(sha256Hex(encoder.encode(value))).toBe(expected)
    }
  })

  it('handles inputs longer than one block, where padding spans blocks', () => {
    const encoder = new TextEncoder()
    for (const length of [55, 56, 63, 64, 65, 119, 120]) {
      const value = 'a'.repeat(length)
      const expected = createHash('sha256').update(value).digest('hex')
      expect(sha256Hex(encoder.encode(value))).toBe(expected)
    }
  })
})

describe('solveProofOfWork', () => {
  afterEach(() => vi.unstubAllGlobals())

  // A plain-HTTP page has no crypto.subtle at all, which is exactly the case
  // that used to throw and read as a timeout.
  it('still solves the challenge when crypto.subtle is unavailable', async () => {
    vi.stubGlobal('crypto', {})
    const seed = 'plain-http-seed'
    const difficulty = 2
    const nonce = await solveProofOfWork(seed, difficulty)
    const hex = createHash('sha256').update(`${seed}:${nonce}`).digest('hex')
    expect(hex.startsWith('0'.repeat(difficulty))).toBe(true)
  })

  it('produces a nonce the server accepts', async () => {
    const seed = 'server-seed-value'
    const difficulty = 2
    const nonce = await solveProofOfWork(seed, difficulty)
    const hex = createHash('sha256').update(`${seed}:${nonce}`).digest('hex')
    expect(hex.startsWith('0'.repeat(difficulty))).toBe(true)
  })
})
