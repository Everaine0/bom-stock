export function fmtNum(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (!Number.isFinite(n)) return '0'
  return n.toLocaleString('zh-CN')
}

export function fmtMoney(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (!Number.isFinite(n)) return '¥0.00'
  return '¥' + n.toFixed(2)
}

export function fmtUnitPrice(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (!Number.isFinite(n) || n === 0) return '—'
  if (Math.abs(n) < 0.01) {
    return '¥' + n.toFixed(4).replace(/0+$/, '').replace(/\.$/, '')
  }
  return '¥' + n.toFixed(4).replace(/(\.\d{2,}?)0+$/, '$1')
}

export function fmtDate(value: string | null | undefined): string {
  return (value || '').slice(0, 16)
}

export const projectStatusName: Record<string, string> = {
  draft: '草稿',
  in_progress: '进行中',
  completed: '已完成',
}

export const projectStatusTag: Record<string, string> = {
  draft: 'gray',
  in_progress: 'blue',
  completed: 'green',
}

export const logTypeName: Record<string, string> = {
  in: '入库',
  out: '出库',
  occupy: '占用',
  return: '退回',
  purchase: '采购',
  loss: '损耗',
}

export const logTypeTag: Record<string, string> = {
  in: 'green',
  out: 'org',
  occupy: 'blue',
  return: 'org',
  purchase: 'green',
  loss: 'red',
}
