// The wider analyses (plan 9.2 to 9.7): one declaration each on the server,
// one generic page here.
import type { Blocked, Readiness, Stamp } from './types'
import { money, hours } from './insights'
import { fmtDate } from './format'

export interface WideColumn { key: string; label: string; kind: string; wide?: boolean }
export interface WideTile { label: string; agg: string; col?: string; kind: string; section?: string; where_col?: string; where_val?: string; note?: string }
export interface WideChart { kind: 'hbar' | 'bars' | 'line' | 'heat' | 'scatter'; title: string; x: string; y: string; v?: string; series?: string; y_kind: string; section?: string; top?: number }
export interface WideSection { key: string; title: string; doc?: string }
export interface WideSetting { key: string; label: string; kind: string; doc?: string; per_row?: string; section?: string }
export interface WideAnalysis {
  id: string; name: string; area: string; doc: string; method: string; caveat?: string; apps: string[]; optional: string[]
  columns: WideColumn[]; tiles: WideTile[]; charts: WideChart[]; sections: WideSection[]; page?: string; output: boolean; settings?: WideSetting[]
}
export interface WideRef { app: string; label: string; url?: string }
export type WideRow = Record<string, unknown> & { section?: string; title?: string; url?: string; refs?: WideRef[]; currency?: string }
export interface WideResponse {
  analysis: WideAnalysis; tier: string; apps_used: string[]; sources: Stamp[]; readiness: Readiness; currency: string
  available: boolean; blocked?: Blocked[]; failed?: string; rows: WideRow[]; total: number
}
export interface WideCard { id: string; name: string; area: string; doc: string; path: string; apps: string[]; state: Readiness['state']; missing?: string; tier: string; rows: number }
export interface WideList { areas: WideSection[]; analyses: WideCard[] }

const num = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : typeof v === 'string' && v !== '' && !Number.isNaN(Number(v)) ? Number(v) : null)

/** A value of a column, as text. */
export function fmtCell(kind: string, v: unknown, currency: string): string {
  if (v === null || v === undefined || v === '') return ''
  const n = num(v)
  switch (kind) {
    case 'money': return n === null ? '' : money(n, currency, { whole: Math.abs(n) >= 100000 })
    case 'minutes': return n === null ? '' : hours(Math.round(n), n >= 6000)
    case 'int': return n === null ? String(v) : Math.round(n).toLocaleString()
    case 'num': return n === null ? String(v) : n.toLocaleString(undefined, { maximumFractionDigits: 1 })
    case 'days': return n === null ? '' : `${Math.round(n).toLocaleString()} d`
    case 'pct': return n === null ? '' : `${Math.round(n * 100)} %`
    case 'score': return n === null ? '' : (n >= 0 ? '+' : '−') + Math.abs(n).toFixed(2)
    case 'date': return typeof v === 'string' ? fmtDate(v) : String(v)
    case 'tags': return Array.isArray(v) ? v.join(', ') : String(v)
  }
  return Array.isArray(v) ? v.join(', ') : String(v)
}

/** A tile's value over the rows. */
export function tileValue(t: WideTile, rows: WideRow[]): number | string | null {
  let rs = t.section ? rows.filter(r => r.section === t.section) : rows
  if (t.where_col) rs = rs.filter(r => String(r[t.where_col!] ?? '') === (t.where_val ?? ''))
  const vals = t.col ? rs.map(r => num(r[t.col!])).filter((x): x is number => x !== null) : []
  switch (t.agg) {
    case 'count': return rs.length
    case 'sum': return vals.reduce((a, b) => a + b, 0)
    case 'max': return vals.length ? Math.max(...vals) : null
    case 'min': return vals.length ? Math.min(...vals) : null
    case 'avg': return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : null
    case 'distinct': return new Set(rs.map(r => String(r[t.col || 'title'] ?? ''))).size
    case 'first': return rs.length && t.col ? (rs[0][t.col] as string | number) ?? null : null
  }
  return null
}

export const AREA_ICON: Record<string, string> = { '9.2': 'wallet', '9.3': 'note', '9.4': 'activity', '9.5': 'pin', '9.6': 'star', '9.7': 'gauge' }
