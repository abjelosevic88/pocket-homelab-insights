// The coverage calendar: apps by days, so a gap in logging is not mistaken
// for a change in your life. A complete day with nothing, a missing or stale
// pull, and a hidden source look different.
import { useCallback, useRef, useState } from 'react'
import { api, V1 } from '../lib/api'
import type { Coverage as Cov } from '../lib/types'
import { APP_ICON } from '../lib/insights'
import { fmtDate } from '../lib/format'
import { Icon } from '../components/icons'
import { useOnChange } from '../components/Layout'
import { Loading, Segmented, useAsync } from '../pocket-ui/ui'

const TEXT = { records: 'records', zero: 'a complete day with nothing', stale: 'after the last complete pull (missing or stale)', hidden: 'hidden: switched off, Core silent, or waiting for a fresh pull' }

function useWidth(fallback: number) {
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

export default function Coverage() {
  const [days, setDays] = useState(91)
  const { data, error, reload } = useAsync(() => api.get<Cov>(`${V1}/coverage?days=${days}`), [days])
  useOnChange(reload)
  const [ref, W] = useWidth(700)
  const [tip, setTip] = useState<string>('')
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">Coverage</h2>
          <p className="muted">How many records each app has for each day. Read a gap here before you read a drop in a chart.</p>
        </div>
        <Segmented size="sm" value={days} onChange={setDays} options={[{ value: 31, label: 'Month' }, { value: 91, label: '3 months' }, { value: 366, label: 'Year' }]} />
      </div>
      {error && <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>}
      {!data ? <Loading /> : (
        <div className="card"><div className="card-body" ref={ref}>
          {data.apps.map(a => {
            const max = Math.max(1, ...a.counts)
            const n = data.dates.length
            // one row while the cells stay at least 8px; else wrap into rows
            const fit = Math.floor((W - 44) / n) - 1
            const cell = fit >= 8 ? Math.min(14, fit) : 9
            const gap = 2
            const perRow = fit >= 8 ? n : Math.max(7, Math.floor((W - 44) / (cell + gap)))
            const rows = Math.ceil(n / perRow)
            const width = Math.min(n, perRow) * (cell + gap)
            const height = rows * (cell + gap)
            return (
              <div key={a.app} className="cov-app">
                <div className="cov-head"><Icon name={APP_ICON[a.app] || 'layers'} size={14} /><b>{a.name}</b>{a.why && <span className="muted small">· {a.why}</span>}</div>
                <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} role="img" aria-label={`${a.name} by day`} onMouseLeave={() => setTip('')}>
                  {a.days.map((d, i) => (
                    <rect key={i} x={(i % perRow) * (cell + gap)} y={Math.floor(i / perRow) * (cell + gap) + 1} width={cell} height={cell} rx={Math.min(3, cell / 3)}
                      className={`cov-${d}`} style={d === 'records' ? { opacity: .35 + .65 * (a.counts[i] / max) } : undefined}
                      onMouseEnter={() => setTip(`${a.name.replace('Pocket ', '')}, ${fmtDate(data.dates[i])}: ${d === 'records' ? `${a.counts[i]} records` : TEXT[d]}`)}
                      onClick={() => setTip(`${a.name.replace('Pocket ', '')}, ${fmtDate(data.dates[i])}: ${d === 'records' ? `${a.counts[i]} records` : TEXT[d]}`)} />
                  ))}
                </svg>
              </div>
            )
          })}
          <div className="muted small cov-tip">{tip || `${fmtDate(data.from)} – ${fmtDate(data.to)}`}</div>
          <div className="legend">
            <span><i className="cov-records" />records</span>
            <span><i className="cov-zero" />complete, nothing that day</span>
            <span><i className="cov-stale" />missing or stale</span>
            <span><i className="cov-hidden" />hidden</span>
          </div>
        </div></div>
      )}
    </div>
  )
}
