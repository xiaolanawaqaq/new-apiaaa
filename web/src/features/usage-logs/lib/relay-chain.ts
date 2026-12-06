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

/** A private or loopback address is a hop inside someone's own network. */
function isPublicIp(value: string): boolean {
  const ip = value.trim()
  if (ip.includes(':')) {
    // IPv6: only the global unicast range names a real client here.
    return /^2[0-9a-f]{3}:|^3[0-9a-f]{3}:/.test(ip)
  }
  const parts = ip.split('.')
  if (parts.length !== 4) return false
  const octets = parts.map((part) => Number(part))
  if (
    octets.some((octet) => !Number.isInteger(octet) || octet < 0 || octet > 255)
  ) {
    return false
  }
  const [first, second] = octets
  if (first === 10 || first === 127 || first === 0) return false
  if (first === 172 && second >= 16 && second <= 31) return false
  if (first === 192 && second === 168) return false
  if (first === 169 && second === 254) return false
  return true
}

/**
 * relayChainClient returns the address a relay claims for its own user: the
 * leftmost public address in the forwarded chain. A relay often appends its
 * private hops, which never name the end user.
 *
 * Logs written before the backend picked the client out of the chain still
 * carry the raw chain, so deriving it here shows the right address for them too.
 */
export function relayChainClient(forwardedFor: string | undefined): string {
  if (!forwardedFor) return ''
  for (const hop of forwardedFor.split(',')) {
    const candidate = hop.trim().replaceAll(/^"|"$/g, '')
    if (candidate === '' || /^unknown$/i.test(candidate)) continue
    if (!isPublicIp(candidate)) continue
    return candidate
  }
  return ''
}
