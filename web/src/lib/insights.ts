// Small helpers shared by the Insights pages.
import { fmtDate, fmtDateTime } from './format'

/** Minor units → "1,234.50 EUR" (the currency's own symbol where the browser knows it). */
export function money(minor: number, currency: string, opts: { sign?: boolean; whole?: boolean } = {}): string {
  const v = minor / 100
  try {
    const s = new Intl.NumberFormat(undefined, { style: 'currency', currency: currency || 'EUR', maximumFractionDigits: opts.whole ? 0 : 2, minimumFractionDigits: opts.whole ? 0 : 2 }).format(Math.abs(v))
    return (v < 0 ? '−' : opts.sign && v > 0 ? '+' : '') + s
  } catch {
    return `${v.toFixed(opts.whole ? 0 : 2)} ${currency}`
  }
}

/** A short money label for chart ticks: "€1.2k". */
export function moneyShort(minor: number, currency: string): string {
  const v = minor / 100
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: currency || 'EUR', notation: 'compact', maximumFractionDigits: 1 }).format(v)
  } catch {
    return String(Math.round(v))
  }
}

export const APP_NAME: Record<string, string> = { garage: 'Pocket Garage', money: 'Pocket Money', time: 'Pocket Time', invoicing: 'Pocket Invoicing', calendar: 'Pocket Calendar', places: 'Pocket Places', weather: 'Pocket Weather' }
export const APP_ICON: Record<string, string> = { garage: 'wrench', money: 'wallet', time: 'clock', invoicing: 'receipt', calendar: 'calendar', places: 'pin', weather: 'cloud' }

/** An app's short name ("Money"). */
export function appShort(app: string): string { return (APP_NAME[app] || app).replace('Pocket ', '') }

/** A month key "2026-11" → "Nov 2026" (or "Nov" with short). */
export function monthName(m: string, short = false): string {
  const [y, mm] = m.split('-').map(Number)
  if (!y || !mm) return m
  const d = new Date(y, mm - 1, 1)
  return d.toLocaleDateString(undefined, short ? { month: 'short' } : { month: 'short', year: 'numeric' })
}

/** Minutes → "12 h 30 min" (or "12.5 h" with short). */
export function hours(min: number, short = false): string {
  if (!min) return short ? '0 h' : '0 min'
  if (short) return `${(min / 60).toLocaleString(undefined, { maximumFractionDigits: min >= 6000 ? 0 : 1 })} h`
  const h = Math.floor(min / 60), m = min % 60
  return h ? (m ? `${h.toLocaleString()} h ${m} min` : `${h.toLocaleString()} h`) : `${m} min`
}

export const TIER_TEXT: Record<string, string> = { A: 'Tier A', B: 'Tier B', C: 'Tier C' }

export const STATE_TEXT: Record<string, string> = {
  never: 'Not pulled yet', complete: 'Up to date', missing: 'Last pull failed', revoked: 'Switched off', running: 'Pulling…',
}

export function asOf(iso: string): string { return iso ? fmtDateTime(iso) : '—' }
export function day(iso: string): string { return iso ? fmtDate(iso) : 'no date' }

/** Opens only real addresses (demo data has none). */
export function canOpen(url: string): boolean { return /^https?:\/\//.test(url) }
