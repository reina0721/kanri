const IPV4_OCTET_RE = /^(0|[1-9]\d{0,2})$/
const IPV6_GROUP_RE = /^[0-9a-fA-F]{1,4}$/
const PREFIX_RE = /^(0|[1-9]\d{0,2})$/

function isValidIpv4(raw: string): boolean {
  const parts = raw.split('.')
  if (parts.length !== 4) return false
  for (const part of parts) {
    if (!IPV4_OCTET_RE.test(part)) return false
    const num = Number(part)
    if (num < 0 || num > 255) return false
  }
  return true
}

function isValidIpv6(raw: string): boolean {
  if (!raw || raw.includes(':::')) return false
  const halves = raw.split('::')
  if (halves.length > 2) return false

  const parseGroups = (segment: string, allowTrailingIpv4: boolean): number | null => {
    if (!segment) return 0
    const parts = segment.split(':')
    let count = 0
    for (let i = 0; i < parts.length; i += 1) {
      const part = parts[i]
      if (!part) return null
      if (allowTrailingIpv4 && i === parts.length - 1 && part.includes('.')) {
        if (!isValidIpv4(part)) return null
        count += 2
      } else {
        if (!IPV6_GROUP_RE.test(part)) return null
        count += 1
      }
    }
    return count
  }

  if (halves.length === 1) {
    const total = parseGroups(halves[0], true)
    return total === 8
  }

  const left = parseGroups(halves[0], false)
  const right = parseGroups(halves[1], true)
  if (left === null || right === null) return false
  return left + right < 8
}

export function isValidIpAddress(raw: string): boolean {
  const s = raw.trim()
  if (!s) return false
  return isValidIpv4(s) || isValidIpv6(s)
}

export function isValidCidrOrIp(raw: string): boolean {
  const s = raw.trim()
  if (!s) return false
  const slashIdx = s.indexOf('/')
  if (slashIdx === -1) {
    return isValidIpv4(s) || isValidIpv6(s)
  }
  const rest = s.slice(slashIdx + 1)
  if (rest.includes('/') || !PREFIX_RE.test(rest)) return false
  const addr = s.slice(0, slashIdx)
  const prefix = Number(rest)
  if (isValidIpv4(addr)) {
    return prefix >= 0 && prefix <= 32
  }
  if (isValidIpv6(addr)) {
    return prefix >= 0 && prefix <= 128
  }
  return false
}

export function parseCidrListValue(raw: unknown): string[] {
  if (Array.isArray(raw)) {
    return raw
      .flatMap((entry) => String(entry).split(/[\s,;]+/))
      .map((s) => s.trim())
      .filter(Boolean)
  }
  if (typeof raw === 'string') {
    return raw
      .split(/[\s,;]+/)
      .map((s) => s.trim())
      .filter(Boolean)
  }
  return []
}
