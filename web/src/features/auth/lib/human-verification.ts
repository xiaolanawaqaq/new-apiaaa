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

/** SHA-256 round constants. */
const SHA256_K = [
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1,
  0x923f82a4, 0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3,
  0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786,
  0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147,
  0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
  0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
  0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a,
  0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208,
  0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]

/**
 * sha256Hex is a plain SHA-256. Browsers only expose crypto.subtle in a secure
 * context, so a site served over plain HTTP has none; without this fallback the
 * proof-of-work could never be solved there.
 */
export function sha256Hex(input: Uint8Array): string {
  const h = [
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c,
    0x1f83d9ab, 0x5be0cd19,
  ]
  const bitLength = input.length * 8
  const paddedLength = ((input.length + 9 + 63) >> 6) << 6
  const padded = new Uint8Array(paddedLength)
  padded.set(input)
  padded[input.length] = 0x80
  const view = new DataView(padded.buffer)
  view.setUint32(paddedLength - 8, Math.floor(bitLength / 0x100000000))
  view.setUint32(paddedLength - 4, bitLength >>> 0)

  const w = new Uint32Array(64)
  for (let offset = 0; offset < paddedLength; offset += 64) {
    for (let index = 0; index < 16; index++) {
      w[index] = view.getUint32(offset + index * 4)
    }
    for (let index = 16; index < 64; index++) {
      const s0 =
        ((w[index - 15] >>> 7) | (w[index - 15] << 25)) ^
        ((w[index - 15] >>> 18) | (w[index - 15] << 14)) ^
        (w[index - 15] >>> 3)
      const s1 =
        ((w[index - 2] >>> 17) | (w[index - 2] << 15)) ^
        ((w[index - 2] >>> 19) | (w[index - 2] << 13)) ^
        (w[index - 2] >>> 10)
      w[index] = (w[index - 16] + s0 + w[index - 7] + s1) >>> 0
    }

    let [a, b, c, d, e, f, g, hh] = h
    for (let index = 0; index < 64; index++) {
      const S1 =
        ((e >>> 6) | (e << 26)) ^
        ((e >>> 11) | (e << 21)) ^
        ((e >>> 25) | (e << 7))
      const ch = (e & f) ^ (~e & g)
      const temp1 = (hh + S1 + ch + SHA256_K[index] + w[index]) >>> 0
      const S0 =
        ((a >>> 2) | (a << 30)) ^
        ((a >>> 13) | (a << 19)) ^
        ((a >>> 22) | (a << 10))
      const maj = (a & b) ^ (a & c) ^ (b & c)
      const temp2 = (S0 + maj) >>> 0

      hh = g
      g = f
      f = e
      e = (d + temp1) >>> 0
      d = c
      c = b
      b = a
      a = (temp1 + temp2) >>> 0
    }
    h[0] = (h[0] + a) >>> 0
    h[1] = (h[1] + b) >>> 0
    h[2] = (h[2] + c) >>> 0
    h[3] = (h[3] + d) >>> 0
    h[4] = (h[4] + e) >>> 0
    h[5] = (h[5] + f) >>> 0
    h[6] = (h[6] + g) >>> 0
    h[7] = (h[7] + hh) >>> 0
  }

  return h.map((value) => value.toString(16).padStart(8, '0')).join('')
}

/** webCryptoDigest returns SHA-256 through the platform when it is available. */
function webCryptoDigest(): SubtleCrypto | null {
  if (typeof crypto === 'undefined') return null
  return crypto.subtle ?? null
}

/**
 * solveProofOfWork finds the nonce whose SHA-256 starts with the requested
 * number of zero hex digits. It uses the platform digest when the page is in a
 * secure context and falls back to the bundled implementation otherwise, so it
 * works on a plain-HTTP deployment too. It yields to the event loop so the page
 * stays responsive.
 */
export async function solveProofOfWork(
  seed: string,
  difficulty: number,
  signal?: AbortSignal
): Promise<string> {
  const target = '0'.repeat(difficulty)
  const encoder = new TextEncoder()
  const subtle = webCryptoDigest()
  const deadline = Date.now() + 15000
  let nonce = 0
  while (Date.now() < deadline) {
    for (let batch = 0; batch < 2000; batch++, nonce++) {
      if (signal?.aborted) throw new Error('aborted')
      const payload = encoder.encode(`${seed}:${nonce}`)
      let hex: string
      if (subtle) {
        const digest = await subtle.digest('SHA-256', payload)
        hex = Array.prototype.map
          .call(new Uint8Array(digest), (byte: number) =>
            byte.toString(16).padStart(2, '0')
          )
          .join('')
      } else {
        hex = sha256Hex(payload)
      }
      if (hex.startsWith(target)) return String(nonce)
    }
    await new Promise((resolve) => setTimeout(resolve, 0))
  }
  throw new Error('proof-of-work did not finish in time')
}
