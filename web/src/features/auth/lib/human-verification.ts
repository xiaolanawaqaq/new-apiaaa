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
import { api } from '@/lib/api'

/** The three kinds of self-hosted check the server can issue. */
export type VerificationMode = 'image' | 'slider' | 'pow'

export interface VerificationChallenge {
  id: string
  mode: VerificationMode
  image?: string
  width?: number
  height?: number
  seed?: string
  difficulty?: number
  expires_in: number
}

export interface VerificationAnswer {
  id: string
  answer: string
}

export interface VerificationChallengeResponse {
  success: boolean
  message?: string
  data?: {
    required: boolean
    challenge: VerificationChallenge | null
  }
}

/** Fetch a challenge for one scene; `required` is false while the feature is off. */
export async function getVerificationChallenge(
  scene: string
): Promise<{ required: boolean; challenge: VerificationChallenge | null }> {
  const response = await api.get<VerificationChallengeResponse>(
    '/api/verification/challenge',
    { params: { scene } }
  )
  const data = response.data?.data
  return {
    required: Boolean(data?.required),
    challenge: data?.challenge ?? null,
  }
}

/**
 * solveProofOfWork finds the nonce whose SHA-256 starts with the requested
 * number of zero hex digits. It yields to the event loop so the page stays
 * responsive while it runs.
 */
export async function solveProofOfWork(
  seed: string,
  difficulty: number,
  signal?: AbortSignal
): Promise<string> {
  const target = '0'.repeat(difficulty)
  const encoder = new TextEncoder()
  const deadline = Date.now() + 15000
  let nonce = 0
  while (Date.now() < deadline) {
    for (let batch = 0; batch < 2000; batch++, nonce++) {
      if (signal?.aborted) throw new Error('aborted')
      const digest = await crypto.subtle.digest(
        'SHA-256',
        encoder.encode(`${seed}:${nonce}`)
      )
      const hex = [...new Uint8Array(digest)]
        .map((byte) => byte.toString(16).padStart(2, '0'))
        .join('')
      if (hex.startsWith(target)) return String(nonce)
    }
    await new Promise((resolve) => setTimeout(resolve, 0))
  }
  throw new Error('proof of work timed out')
}
