import type { ComponentBrief, ProjectItem } from '../types'

export type BomSortMode = 'bom' | 'location'

export interface DisplayBomRow {
  key: string
  merged: boolean
  items: ProjectItem[]
  origIndex: number // 1-based index of first item in original BOM list
  location: string
  component: ComponentBrief | null
  name: string
  footprint: string
  bomNames: string[] // unique non-empty BOM item names in this group
  designator: string // non-empty designators joined by ', '
  qtyPerBoard: number
  needed: number
  neededParts: number[]
  occupied: number
  bought: number
  shortage: number
  allocatedCost: number
  shortageItems: ProjectItem[]
  noLoss: boolean
}

export function compareLocation(a: string, b: string): number {
  if (a && !b) return -1
  if (!a && b) return 1
  if (!a && !b) return 0
  return a.localeCompare(b, 'zh-CN', { numeric: true, sensitivity: 'base' })
}

function uniqueNames(items: ProjectItem[]): string[] {
  const seen = new Set<string>()
  const names: string[] = []
  for (const item of items) {
    const name = item.name?.trim()
    if (name && !seen.has(name)) {
      seen.add(name)
      names.push(name)
    }
  }
  return names
}

function joinDesignators(items: ProjectItem[]): string {
  return items
    .map((item) => item.designator?.trim() ?? '')
    .filter((value) => value.length > 0)
    .join(', ')
}

function buildRow(
  key: string,
  merged: boolean,
  items: ProjectItem[],
  origIndex: number,
  overrides?: { name?: string; footprint?: string },
): DisplayBomRow {
  const first = items[0]
  const component = first.component ?? null
  const neededParts = items.map((item) => item.needed)
  const shortageItems = items.filter((item) => item.shortage > 0)
  return {
    key,
    merged,
    items,
    origIndex,
    location: component?.location ?? '',
    component,
    name: overrides?.name ?? first.name,
    footprint: overrides?.footprint ?? first.footprint,
    bomNames: uniqueNames(items),
    designator: joinDesignators(items),
    qtyPerBoard: items.reduce((sum, item) => sum + item.qty_per_board, 0),
    needed: neededParts.reduce((sum, value) => sum + value, 0),
    neededParts,
    occupied: items.reduce((sum, item) => sum + item.occupied, 0),
    bought: items.reduce((sum, item) => sum + item.bought, 0),
    shortage: items.reduce((sum, item) => sum + item.shortage, 0),
    allocatedCost: items.reduce((sum, item) => sum + item.allocated_cost, 0),
    shortageItems,
    noLoss: items.every((item) => item.no_loss),
  }
}

export function buildDisplayBomRows(
  items: ProjectItem[],
  opts: { merge: boolean; sort: BomSortMode },
): DisplayBomRow[] {
  const rows: DisplayBomRow[] = []

  if (!opts.merge) {
    items.forEach((item, index) => {
      rows.push(buildRow('item:' + item.id, false, [item], index + 1))
    })
  } else {
    const groups = new Map<number, { items: ProjectItem[]; origIndex: number }>()
    items.forEach((item, index) => {
      if (item.component_id === null) {
        rows.push(buildRow('item:' + item.id, false, [item], index + 1))
        return
      }
      const existing = groups.get(item.component_id)
      if (existing) {
        existing.items.push(item)
      } else {
        groups.set(item.component_id, { items: [item], origIndex: index + 1 })
      }
    })
    for (const [componentId, group] of groups) {
      const first = group.items[0]
      const component = first.component ?? null
      rows.push(
        buildRow('comp:' + componentId, true, group.items, group.origIndex, {
          name: component?.name || first.name,
          footprint: component?.footprint || first.footprint,
        }),
      )
    }
  }

  rows.sort((a, b) => {
    if (opts.sort === 'location') {
      return compareLocation(a.location, b.location) || a.origIndex - b.origIndex
    }
    return a.origIndex - b.origIndex
  })
  return rows
}

const pickedStorageKey = (projectId: number): string => `bom-stock:picked:v1:${projectId}`

export function loadPickedIds(projectId: number): Set<number> {
  try {
    const raw = window.localStorage.getItem(pickedStorageKey(projectId))
    if (!raw) return new Set<number>()
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Set<number>()
    return new Set<number>(parsed.filter((value): value is number => typeof value === 'number' && Number.isFinite(value)))
  } catch {
    return new Set<number>()
  }
}

export function savePickedIds(projectId: number, ids: Set<number>): void {
  try {
    const key = pickedStorageKey(projectId)
    if (ids.size === 0) {
      window.localStorage.removeItem(key)
    } else {
      window.localStorage.setItem(key, JSON.stringify([...ids]))
    }
  } catch {
    /* storage unavailable */
  }
}

export function isRowPicked(row: DisplayBomRow, picked: Set<number>): boolean {
  return row.items.length > 0 && row.items.every((item) => picked.has(item.id))
}

export function isRowPartial(row: DisplayBomRow, picked: Set<number>): boolean {
  return row.items.some((item) => picked.has(item.id)) && !isRowPicked(row, picked)
}

export function toggleRowPicked(row: DisplayBomRow, picked: Set<number>): Set<number> {
  const next = new Set<number>(picked)
  if (isRowPicked(row, picked)) {
    for (const item of row.items) next.delete(item.id)
  } else {
    for (const item of row.items) next.add(item.id)
  }
  return next
}
