import type { Component, ProjectItem } from '../types'
import { canonicalCandidates, unitEqMatch } from './units'

export interface BindCandidate {
  component: Component
  score: number
  tags: string[]
}

const DESIGNATOR_CATS: Array<[string, string]> = [
  ['LED', 'LED'],
  ['SW', '开关'],
  ['CN', '连接器'],
  ['BT', '电池'],
  ['TP', '测试点'],
  ['CR', '晶振'],
  ['R', '电阻'],
  ['C', '电容'],
  ['L', '电感'],
  ['U', 'IC'],
  ['D', '二极管'],
  ['Q', '晶体管'],
  ['J', '连接器'],
  ['P', '连接器'],
  ['X', '晶振'],
  ['Y', '晶振'],
  ['F', '保险丝'],
  ['T', '变压器'],
  ['B', '电池'],
  ['K', '开关'],
  ['M', '电机'],
]

const SMD_SIZE_RE = /(?:^|[^0-9])(0201|0402|0603|0805|1206|1210|1812|2010|2512)(?:[^0-9]|$)/
const SMD_PREFIX_RE = /^([rclf]|led-?)(0201|0402|0603|0805|1206|1210|1812|2010|2512)$/i

function norm(s: string): string {
  return String(s || '')
    .trim()
    .toLowerCase()
    .replace(/\u3000/g, '')
    .replace(/\s+/g, '')
    .replace(/[µμ]/g, 'u')
    .replace(/Ω|Ω|ω|欧姆|欧|ohm/g, '')
}

function stripVariantSuffix(s: string): string {
  return s.replace(/_\d+$/, '')
}

function tokenize(s: string): string[] {
  return String(s || '')
    .toLowerCase()
    .replace(/[µμ]/g, 'u')
    .split(/[\s\-_/,，;；()（）×*+·]+/)
    .map((t) => t.trim())
    .filter((t) => t.length >= 2)
}

function bigrams(s: string): Set<string> {
  const out = new Set<string>()
  for (let i = 0; i < s.length - 1; i++) {
    out.add(s.slice(i, i + 2))
  }
  return out
}

function diceSimilarity(a: string, b: string): number {
  if (!a || !b) return 0
  if (a === b) return 1
  if (a.length < 2 || b.length < 2) return 0
  const ba = bigrams(a)
  const bb = bigrams(b)
  let hit = 0
  for (const g of ba) {
    if (bb.has(g)) hit++
  }
  return (2 * hit) / (ba.size + bb.size)
}

function isSubsequence(needle: string, hay: string): boolean {
  let i = 0
  for (let j = 0; j < hay.length && i < needle.length; j++) {
    if (hay[j] === needle[i]) i++
  }
  return i === needle.length
}

function inferCategory(name: string, designator: string): string {
  const d = String(designator || '').trim().toUpperCase()
  if (d) {
    for (const [prefix, cat] of DESIGNATOR_CATS) {
      if (prefix.length > 1 && d.startsWith(prefix)) return cat
    }
    const ch = d[0]
    for (const [prefix, cat] of DESIGNATOR_CATS) {
      if (prefix.length === 1 && prefix === ch) return cat
    }
  }
  const cans = canonicalCandidates(name)
  for (const c of cans) {
    if (c.endsWith('Ω')) return '电阻'
    if (c.endsWith('F')) return '电容'
    if (c.endsWith('H')) return '电感'
  }
  return ''
}

function filterCandidatesByCategory(cans: Set<string>, category: string): Set<string> {
  if (category === '电容') {
    const out = new Set<string>()
    for (const c of cans) if (c.endsWith('F')) out.add(c)
    return out
  }
  if (category === '电阻') {
    const out = new Set<string>()
    for (const c of cans) if (c.endsWith('Ω')) out.add(c)
    return out
  }
  if (category === '电感') {
    const out = new Set<string>()
    for (const c of cans) if (c.endsWith('H')) out.add(c)
    return out
  }
  return cans
}

function intersects(a: Set<string>, b: Set<string>): boolean {
  for (const v of a) {
    if (b.has(v)) return true
  }
  return false
}

function scoreTargetMatch(
  target: Pick<ProjectItem, 'name' | 'footprint' | 'designator'>,
  comp: Component,
): { score: number; tags: string[] } {
  let score = 0
  const tags: string[] = []

  const tName = norm(target.name)
  const cName = norm(comp.name)
  const tCat = inferCategory(target.name, target.designator)

  // 1. Name / value / alias relevance
  if (tName && cName && tName === cName) {
    score += 100
    tags.push('同名')
  } else if (tName && comp.alias_list.some((a) => norm(a) === tName)) {
    score += 90
    tags.push('别名')
  } else {
    const tCan = filterCandidatesByCategory(canonicalCandidates(target.name), tCat)
    const cCan = filterCandidatesByCategory(canonicalCandidates(comp.name), comp.category)
    let unitHit = tCan.size > 0 && intersects(tCan, cCan)
    if (!unitHit && tCan.size > 0) {
      for (const alias of comp.alias_list) {
        const aCan = filterCandidatesByCategory(canonicalCandidates(alias), comp.category)
        if (intersects(tCan, aCan)) {
          unitHit = true
          break
        }
      }
    }
    if (unitHit) {
      score += 82
      tags.push('同值')
    } else if (tName.length >= 2 && cName.length >= 2) {
      if (cName.startsWith(tName) || tName.startsWith(cName)) {
        score += 62
        tags.push('名称相近')
      } else if (cName.includes(tName) || tName.includes(cName)) {
        score += 52
        tags.push('名称相近')
      } else {
        const dice = diceSimilarity(tName, cName)
        const tTokens = tokenize(target.name)
        const cTokens = new Set(tokenize(comp.name + ' ' + comp.alias_list.join(' ')))
        let overlap = 0
        for (const tok of tTokens) {
          if (cTokens.has(tok)) overlap++
        }
        const fuzzy = Math.round(dice * 48) + Math.min(24, overlap * 12)
        if (fuzzy >= 18) {
          score += fuzzy
          tags.push('名称相近')
        }
      }
    }
  }

  // 2. Footprint relevance
  const tFoot = stripVariantSuffix(norm(target.footprint))
  const cFoot = stripVariantSuffix(norm(comp.footprint))
  if (tFoot && cFoot) {
    if (tFoot === cFoot) {
      score += 45
      tags.push('同封装')
    } else {
      const tSize = target.footprint.match(SMD_SIZE_RE)?.[1]
      const cSize = comp.footprint.match(SMD_SIZE_RE)?.[1]
      const tPref = tFoot.match(SMD_PREFIX_RE)?.[1]?.toLowerCase()
      const cPref = cFoot.match(SMD_PREFIX_RE)?.[1]?.toLowerCase()
      if (tSize && cSize && tSize === cSize) {
        if (tPref && cPref && tPref !== cPref) {
          score += 8
        } else {
          score += 30
          tags.push('同尺寸')
        }
      } else if (
        (tFoot.length >= 3 && cFoot.includes(tFoot)) ||
        (cFoot.length >= 3 && tFoot.includes(cFoot))
      ) {
        score += 24
        tags.push('封装相近')
      } else {
        const tFToks = tokenize(target.footprint)
        const cFToks = new Set(tokenize(comp.footprint))
        let fHit = 0
        for (const tok of tFToks) {
          if (cFToks.has(tok)) fHit++
        }
        if (fHit > 0) {
          score += Math.min(22, fHit * 11)
          tags.push('封装相近')
        }
      }
    }
  }

  // 3. Inferred category relevance
  if (tCat && comp.category === tCat) {
    score += 18
    if (tags.length < 3) tags.push('同类')
  }

  return { score, tags }
}

function scoreSearchTerm(term: string, comp: Component, hay: string, hayNorm: string): number {
  const tLower = term.toLowerCase()
  const tNorm = norm(term)
  const cNameNorm = norm(comp.name)
  if (cNameNorm && cNameNorm === tNorm) return 100
  if (cNameNorm && cNameNorm.startsWith(tNorm)) return 85
  if (hay.includes(tLower) || (tNorm && hayNorm.includes(tNorm))) return 70
  if (unitEqMatch(term, hay)) return 65
  if (tNorm.length >= 2 && isSubsequence(tNorm, hayNorm)) return 40
  if (tNorm.length >= 3) {
    const dice = diceSimilarity(tNorm, cNameNorm)
    if (dice >= 0.45) return Math.round(dice * 50)
  }
  return 0
}

export function scoreBindTargets(
  target: Pick<ProjectItem, 'name' | 'footprint' | 'designator'> | null,
  components: Component[],
): BindCandidate[] {
  return components.map((component) => {
    const match = target ? scoreTargetMatch(target, component) : { score: 0, tags: [] }
    return { component, score: match.score, tags: match.tags.slice(0, 3) }
  })
}

export function rankBindCandidates(candidates: BindCandidate[], query: string): BindCandidate[] {
  const terms = query
    .trim()
    .split(/\s+/)
    .map((t) => t.trim())
    .filter(Boolean)

  const results: BindCandidate[] = []

  for (const candidate of candidates) {
    const comp = candidate.component
    let totalScore = candidate.score

    if (terms.length > 0) {
      const hay = [
        comp.name,
        comp.footprint,
        comp.category,
        comp.location,
        comp.aliases,
        comp.alias_list.join(' '),
      ]
        .join(' ')
        .toLowerCase()
      const hayNorm = norm(hay)

      let queryScore = 0
      let allMatched = true
      for (const term of terms) {
        const s = scoreSearchTerm(term, comp, hay, hayNorm)
        if (s <= 0) {
          allMatched = false
          break
        }
        queryScore += s
      }
      if (!allMatched) continue
      totalScore = queryScore * 2 + candidate.score
    }

    results.push({ component: comp, score: totalScore, tags: candidate.tags })
  }

  results.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score
    const aHas = a.component.qty > 0 ? 1 : 0
    const bHas = b.component.qty > 0 ? 1 : 0
    if (bHas !== aHas) return bHas - aHas
    return a.component.name.localeCompare(b.component.name, 'zh-CN')
  })

  return results
}
