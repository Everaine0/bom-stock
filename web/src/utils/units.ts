/**
 * Unit-equivalent parsing used by the local component search.
 * Case is inspected before comparing so `1M` (mega) never equals `1mΩ` (milli).
 */

const NUM = '[0-9]+(?:\\.[0-9]+)?'
const CAP_RE = new RegExp(`(${NUM})(p|n|u|m)f`, 'i')
const IND_RE = new RegExp(`(${NUM})(n|u|m)h`, 'i')
const MILLI_RE = new RegExp(`^(${NUM})m(?:Ω|Ω|ω|ohm|r|R)$`)
const MEGA_RE = new RegExp(`^(${NUM})(?:M|[mM]eg|[mM][eE][gG])(?:Ω|Ω|ω|ohm)?$`)
const BARE_MEGA_RE = new RegExp(`^(${NUM})m$`)
const KILO_RE = new RegExp(`^(${NUM})(?:k|K)(?:Ω|Ω|ω|ohm)?$`)
const OHM_RE = new RegExp(`^(${NUM})(?:r|R)?(?:Ω|Ω|ω|ohm)?$`)
const SHORTHAND_R = /^(\d+)[rR](\d+)$/
const SHORTHAND_K = /^(\d+)[kK](\d+)$/
const SHORTHAND_M = /^(\d+)[mM](\d+)$/
const EIA_RE = /^\d{3,4}$/
const TOKEN_RE = /[0-9]+(?:\.[0-9]+)?(?:r\d+)?(?:meg|[pnum]f|[num]h|[km](?:Ω|ohm)?|Ω|ohm)?/gi

export type UnitKind = 'cap' | 'res' | 'ind'

export interface ParsedUnit {
  kind: UnitKind
  base: number
}

function canonNumber(value: number): string {
  if (!Number.isFinite(value)) return ''
  const rounded = Number(value.toPrecision(10))
  if (rounded === 0) return '0'
  return String(rounded)
}

function add(out: Set<string>, value: number, unit: 'F' | 'H' | 'Ω'): void {
  if (!Number.isFinite(value)) return
  out.add(canonNumber(value) + unit)
}

function normalizeRaw(value: string): string {
  return value
    .trim()
    .replace(/\u3000/g, '')
    .replace(/ /g, '')
    .replace(/[µμ]/g, 'u')
}

export function canonicalCandidates(value: string): Set<string> {
  const out = new Set<string>()
  const t = normalizeRaw(value || '')
  if (!t) return out

  const cap = t.match(CAP_RE)
  if (cap) {
    const v = Number(cap[1])
    const mult: Record<string, number> = { p: 1e-12, n: 1e-9, u: 1e-6, m: 1e-3 }
    if (Number.isFinite(v)) add(out, v * (mult[cap[2].toLowerCase()] ?? 1), 'F')
  }

  const ind = t.match(IND_RE)
  if (ind) {
    const v = Number(ind[1])
    const mult: Record<string, number> = { n: 1e-9, u: 1e-6, m: 1e-3 }
    if (Number.isFinite(v)) add(out, v * (mult[ind[2].toLowerCase()] ?? 1), 'H')
  }

  let m = t.match(MILLI_RE)
  if (m) add(out, Number(m[1]) * 1e-3, 'Ω')
  m = t.match(MEGA_RE)
  if (m) add(out, Number(m[1]) * 1e6, 'Ω')
  m = t.match(BARE_MEGA_RE)
  if (m) add(out, Number(m[1]) * 1e6, 'Ω')
  m = t.match(KILO_RE)
  if (m) add(out, Number(m[1]) * 1e3, 'Ω')
  m = t.match(OHM_RE)
  if (m) add(out, Number(m[1]), 'Ω')

  m = t.match(SHORTHAND_R)
  if (m) add(out, Number(m[1]) + Number('0.' + m[2]), 'Ω')
  m = t.match(SHORTHAND_K)
  if (m) add(out, (Number(m[1]) + Number('0.' + m[2])) * 1e3, 'Ω')
  m = t.match(SHORTHAND_M)
  if (m) add(out, (Number(m[1]) + Number('0.' + m[2])) * 1e6, 'Ω')

  if (EIA_RE.test(t)) {
    const n = Number(t)
    const mantissa = Math.floor(n / 10)
    const exponent = n % 10
    const value = mantissa * Math.pow(10, exponent)
    add(out, value * 1e-12, 'F')
    add(out, value, 'Ω')
    add(out, n, 'Ω')
  }

  return out
}

export function parseNumUnit(value: string): ParsedUnit | null {
  const t = normalizeRaw(value || '')
  if (!t) return null

  let m = t.match(/^(\d+\.?\d*)(p|n|u|m)f$/i)
  if (m) {
    const mult: Record<string, number> = { p: 1, n: 1e3, u: 1e6, m: 1e9 }
    return { kind: 'cap', base: Number(m[1]) * (mult[m[2].toLowerCase()] ?? 1) }
  }
  m = t.match(/^(\d+\.?\d*)(n|u|m)h$/i)
  if (m) {
    const mult: Record<string, number> = { n: 1, u: 1e3, m: 1e6 }
    return { kind: 'ind', base: Number(m[1]) * (mult[m[2].toLowerCase()] ?? 1) }
  }
  // Lowercase m with an explicit ohm/R unit is milli, not mega.
  m = t.match(/^(\d+\.?\d*)m(?:Ω|Ω|ω|ohm|r|R)$/)
  if (m) return { kind: 'res', base: Number(m[1]) * 1e-3 }
  m = t.match(/^(\d+\.?\d*)(?:M|[mM]eg|[mM][eE][gG])(?:Ω|Ω|ω|ohm)?$/)
  if (m) return { kind: 'res', base: Number(m[1]) * 1e6 }
  m = t.match(/^(\d+\.?\d*)m$/)
  if (m) return { kind: 'res', base: Number(m[1]) * 1e6 }
  m = t.match(/^(\d+\.?\d*)M$/)
  if (m) return { kind: 'res', base: Number(m[1]) * 1e6 }
  m = t.match(/^(\d+\.?\d*)(?:k|K)(?:Ω|Ω|ω|ohm)?$/)
  if (m) return { kind: 'res', base: Number(m[1]) * 1e3 }
  m = t.match(/^(\d+)r(\d+)$/i)
  if (m) return { kind: 'res', base: Number(m[1]) + Number('0.' + m[2]) }
  m = t.match(/^(\d+\.?\d*)(?:r|R)?(?:Ω|Ω|ω|ohm)?$/)
  if (m) return { kind: 'res', base: Number(m[1]) }
  return null
}

function intersects(a: Set<string>, b: Set<string>): boolean {
  for (const value of a) {
    if (b.has(value)) return true
  }
  return false
}

export function unitEqMatch(query: string, text: string): boolean {
  const queryCandidates = canonicalCandidates(query)
  if (queryCandidates.size === 0) return false
  const matches = String(text || '').match(TOKEN_RE)
  if (!matches) return false
  return matches.some((token) => intersects(queryCandidates, canonicalCandidates(token)))
}
