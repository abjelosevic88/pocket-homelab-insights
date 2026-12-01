// Months as bars: the confirmed total, and the unresolved amount stacked on
// top in a hatched lighter tone (never added into the total, only shown).
// Drawn 1:1 at the box's measured width.
import { useCallback, useMemo, useRef, useState } from 'react'
import type { Month } from '../lib/types'
import { moneyShort, money } from '../lib/insights'

export function useWidth(fallback: number) {
  const [w, setW] = useState(fallback)
  const ro = useRef<ResizeObserver | null>(null)
  const ref = useCallback((el: Element | null) => {
    ro.current?.disconnect(); ro.current = null
    if (!el) return
    const measure = () => { const cw = Math.round(el.getBoundingClientRect().width); if (cw > 0) setW(cw) }
    measure(); ro.current = new ResizeObserver(measure); ro.current.observe(el)
  }, [])
  return [ref, w] as const
}

const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

export function MonthBars({ months, currency, height = 190, fmt, fmtShort, label = 'Car costs by month', words = ['confirmed', 'to review'] }: { months: Month[]; currency: string; height?: number; fmt?: (n: number) => string; fmtShort?: (n: number) => string; label?: string; words?: [string, string] }) {
  const long = fmt || ((n: number) => money(n, currency))
  const short = fmtShort || ((n: number) => moneyShort(n, currency))
  const [ref, W] = useWidth(600)
  const [hover, setHover] = useState<number | null>(null)
  const L = 46, R = 8, T = 10, B = 24
  const H = height
  const geo = useMemo(() => {
    const max = Math.max(1, ...months.map(m => m.confirmed + m.unresolved))
    const step = Math.pow(10, Math.floor(Math.log10(max)))
    const top = Math.ceil(max / step) * step
    const n = Math.max(1, months.length)
    const slot = (W - L - R) / n
    const bw = Math.max(4, Math.min(34, slot * 0.62))
    const y = (v: number) => T + (H - T - B) * (1 - v / top)
    const ticks = [0, top / 2, top]
    const every = Math.max(1, Math.ceil(n / Math.max(1, Math.floor((W - L - R) / 44))))
    return { slot, bw, y, ticks, every, top }
  }, [months, W, H])
  return (
    <div className="chart" ref={ref} style={{ position: 'relative' }}>
      <svg viewBox={`0 0 ${W} ${H}`} width={W} height={H} role="img" aria-label={label}>
        {geo.ticks.map(t => (
          <g key={t}>
            <line className="grid" x1={L} x2={W - R} y1={geo.y(t)} y2={geo.y(t)} />
            <text className="tick" x={L - 6} y={geo.y(t) + 4} textAnchor="end">{short(t)}</text>
          </g>
        ))}
        <defs>
          <pattern id="mb-hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <rect width="6" height="6" fill="var(--warning-soft, rgba(217,119,6,.15))" />
            <line x1="0" y1="0" x2="0" y2="6" stroke="var(--warning, #d97706)" strokeWidth="2" />
          </pattern>
        </defs>
        {months.map((m, i) => {
          const x = L + i * geo.slot + (geo.slot - geo.bw) / 2
          const yc = geo.y(m.confirmed)
          const yu = geo.y(m.confirmed + m.unresolved)
          const [yy, mm] = m.month.split('-')
          return (
            <g key={m.month} onMouseEnter={() => setHover(i)} onMouseLeave={() => setHover(null)}>
              <rect x={L + i * geo.slot} y={T} width={geo.slot} height={H - T - B} fill="transparent" />
              {m.unresolved > 0 && <rect x={x} y={yu} width={geo.bw} height={Math.max(1, yc - yu)} rx={3} fill="url(#mb-hatch)" />}
              <rect className="bar" x={x} y={yc} width={geo.bw} height={Math.max(0, H - B - yc)} rx={3} fill="var(--accent)" opacity={hover === null || hover === i ? 1 : .55} />
              {i % geo.every === 0 && <text className="tick" x={x + geo.bw / 2} y={H - 7} textAnchor="middle">{MON[Number(mm) - 1]}{mm === '01' || i === 0 ? ` ’${yy.slice(2)}` : ''}</text>}
            </g>
          )
        })}
      </svg>
      {hover !== null && months[hover] && (
        <div className="chart-tip" style={{ left: Math.min(W - 90, Math.max(90, L + hover * geo.slot + geo.slot / 2)), top: 0 }}>
          <b>{MON[Number(months[hover].month.slice(5)) - 1]} {months[hover].month.slice(0, 4)}</b>
          <span>{long(months[hover].confirmed)} {words[0]}</span>
          {months[hover].unresolved > 0 && <span>+ {long(months[hover].unresolved)} {words[1]}</span>}
        </div>
      )}
    </div>
  )
}
