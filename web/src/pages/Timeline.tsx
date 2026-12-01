// The timeline: everything you did, from every linked app, in time order.
// Records that share an id (a Garage repair and the Money payment it was
// booked as; a Pocket Time entry and the Invoicing entry it became) show as
// one thing, with both originals.
import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { TimelineItem, TimelineResponse } from '../lib/types'
import { APP_ICON, APP_NAME, canOpen, hours, money } from '../lib/insights'
import { addDays, fmtDate, todayISO, weekday } from '../lib/format'
import { Icon } from '../components/icons'
import { ReadinessCard, ReadinessNotes, TierBadge } from '../components/Readiness'
import { useOnChange } from '../components/Layout'
import { Empty, Loading, Segmented, useAsync, useDebounce } from '../pocket-ui/ui'

export default function Timeline() {
  const [sp, setSp] = useSearchParams()
  const to = sp.get('to') || todayISO()
  const span = Number(sp.get('days') || 14)
  const from = addDays(to, -(span - 1))
  const app = sp.get('app') || ''
  const [q, setQ] = useState('')
  const dq = useDebounce(q, 250)
  const set = (k: string, v: string) => { const n = new URLSearchParams(sp); if (v) n.set(k, v); else n.delete(k); setSp(n, { replace: true }) }
  const { data, error, reload } = useAsync(() => api.get<TimelineResponse>(`${V1}/timeline?from=${from}&to=${to}&app=${app}&q=${encodeURIComponent(dq)}`), [from, to, app, dq])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const apps = Object.keys(APP_NAME)
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">Timeline <TierBadge tier={data.tier} /></h2>
          <p className="muted">Everything from your linked apps, in time order. A record in two apps that share an id is one thing.</p>
        </div>
        <Segmented size="sm" value={span} onChange={v => set('days', String(v))} options={[{ value: 7, label: 'Week' }, { value: 14, label: '2 weeks' }, { value: 31, label: 'Month' }, { value: 92, label: 'Quarter' }]} />
      </div>
      {!data.available ? <ReadinessCard r={data.readiness} /> : <>
        <ReadinessNotes r={data.readiness} />
        <div className="row wrap">
          <button type="button" className="btn ghost sm" onClick={() => set('to', addDays(to, -span))}><Icon name="chevron-left" size={14} />Earlier</button>
          <span className="muted small">{fmtDate(from)} – {fmtDate(to)}</span>
          <button type="button" className="btn ghost sm" disabled={to >= todayISO()} onClick={() => set('to', addDays(to, span) > todayISO() ? '' : addDays(to, span))}>Later<Icon name="chevron-right" size={14} /></button>
          <span className="spacer" />
          <select value={app} onChange={e => set('app', e.target.value)} aria-label="App">
            <option value="">Every app</option>
            {apps.map(a => <option key={a} value={a}>{APP_NAME[a]}{data.counts?.[a] ? ` (${data.counts[a]})` : ''}</option>)}
          </select>
          <input type="search" placeholder="Search" value={q} onChange={e => setQ(e.target.value)} style={{ maxWidth: 180 }} />
        </div>
        {(data.days || []).length === 0 ? <Empty title="Nothing in these days" icon="activity">Earlier days may have records; the coverage calendar shows which days each app has.</Empty> : (data.days || []).map(d => (
          <section key={d.date} className="tl-day">
            <h4>{weekday(d.date, true)}, {fmtDate(d.date)}</h4>
            <div className="card">{d.items.map(it => <Item key={it.key} it={it} />)}</div>
          </section>
        ))}
      </>}
    </div>
  )
}

function Open({ it }: { it: TimelineItem }) {
  const name = (APP_NAME[it.app] || it.app).replace('Pocket ', '')
  if (!canOpen(it.url)) return <span className="open-link off" title="Demo data has no original to open">{name}</span>
  return <a className="open-link" href={it.url} target="_blank" rel="noreferrer" title={`Open in ${APP_NAME[it.app] || it.app}`}>{name}<Icon name="external" size={12} /></a>
}

function Item({ it }: { it: TimelineItem }) {
  const amount = it.amount != null && it.amount !== 0 ? money(it.amount, it.currency) : ''
  const time = /T\d\d:\d\d/.test(it.ts) ? new Date(it.ts).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' }) : ''
  return (
    <div className="tl-item">
      <span className="tl-ico"><Icon name={APP_ICON[it.app] || 'dot'} size={15} /></span>
      <div>
        <div>{it.title}</div>
        <div className="muted small">{[time, it.detail].filter(Boolean).join(' · ')}</div>
        <div className="cost-links"><Open it={it} />{(it.with || []).map(w => <Open key={w.key} it={w} />)}</div>
        {it.with && it.with.length > 0 && <div className="tl-with">Also in {it.with.map(w => APP_NAME[w.app] || w.app).join(', ')} (they share an id): one thing, counted once.</div>}
      </div>
      <div className="cost-amt tnum">{it.minutes ? hours(it.minutes) : amount}</div>
    </div>
  )
}
