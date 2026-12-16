export interface PasswordPolicyHint {
  passwordMinLength?: number
  passwordRequireUppercase?: boolean
  passwordRequireLowercase?: boolean
  passwordRequireDigit?: boolean
  passwordRequireSymbol?: boolean
}

const UPPER = 'ABCDEFGHJKLMNPQRSTUVWXYZ'
const LOWER = 'abcdefghijkmnopqrstuvwxyz'
const DIGITS = '23456789'
const SYMBOLS = '!@#$%^&*-_=+'

function pickChar(charset: string): string {
  const buf = new Uint32Array(1)
  crypto.getRandomValues(buf)
  return charset[buf[0] % charset.length]
}

export function generateCompliantPassword(policy?: PasswordPolicyHint): string {
  const minLen = Math.max(12, Math.min(32, Number(policy?.passwordMinLength || 12)))
  const required: string[] = [
    pickChar(UPPER),
    pickChar(LOWER),
    pickChar(DIGITS),
    pickChar(SYMBOLS),
  ]
  const all = UPPER + LOWER + DIGITS + SYMBOLS
  while (required.length < minLen) {
    required.push(pickChar(all))
  }
  // Fisher-Yates shuffle with CSPRNG
  const rand = new Uint32Array(required.length)
  crypto.getRandomValues(rand)
  for (let i = required.length - 1; i > 0; i--) {
    const j = rand[i] % (i + 1)
    const tmp = required[i]
    required[i] = required[j]
    required[j] = tmp
  }
  return required.join('')
}
