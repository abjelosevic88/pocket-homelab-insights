// One app's ready-made view: its records over a range, totalled the same
// way as every other view, by month and by its natural groups.
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { AppRec, AppViewData, AppViewResponse } from '../lib/types'
import { APP_ICON, asOf, canOpen, day, hours, money, moneyShort } from '../lib/insights'
import { todayISO, addDays } from '../lib/format'
import { Icon } from '../components/icons'
import { MonthBars } from '../components/MonthBars'
import { TierBadge } from '../components/Readiness'
import { useOnChange } from '../components/Layout'
import { Empty, Loading, Segmented, Tabs, useAsync } from '../pocket-ui/ui'

type Range = '12m' | 'year' | 'last' | 'all'
type Part = 'records' | 'review' | 'left'

function bounds(r: Range): [string, string] {
  const t = todayISO()
  const y = Number(t.slice(0, 4))
  switch (r) {
    case 'year': return [`${y}-01-01`, t]
    case 'last': return [`${y - 1}-01-01`, `${y - 1}-12-31`]
    case 'all': return ['', '']
  }
  return [addDays(t, -364), t]
}

export default function AppView() {
  const { app = '' } = useParams()
  const [sp, setSp] = useSearchParams()
  const range = (sp.get('range') as Range) || '12m'
  const part = (sp.get('part') as Part) || 'records'
  const set = (k: string, v: string) => { const n = new URLSearchParams(sp); n.set(k, v); setSp(n, { replace: true }) }
  const [from, to] = bounds(range)
  const { data, error, reload } = useAsync(() => api.get<AppViewResponse>(`${V1}/views/app/${app}?from=${from}&to=${to}`), [app, from, to])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name={APP_ICON[app] || 'layers'} size={18} /></span>
        <div className="grow">
          <h2 className="home-title">{data.name} <TierBadge tier={data.tier} /></h2>
          <p className="muted">{data.sources.map(s => `As of ${asOf(s.as_of)}${s.stale ? ' (the last pull failed)' : ''}${s.demo ? ' · invented demo data' : ''}`).join(' · ') || 'Not read yet'} · <Link to="/views">All views</Link></p>
        </div>
        <Segmented size="sm" value={range} onChange={v => set('range', v)} options={[{ value: '12m', label: '12 months' }, { value: 'year', label: 'This year' }, { value: 'last', label: 'Last year' }, { value: 'all', label: 'All' }]} />
      </div>
      {!data.available || !data.view ? (
        <div className="callout"><Icon name="lock" size={15} /><span>Not shown: {data.failed ? `a check failed (${data.failed})` : (data.blocked || []).map(b => b.why).join('; ') || 'not linked'}. <Link to="/sources">Linked apps</Link></span></div>
      ) : <Body v={data.view} part={part} setPart={p => set('part', p)} />}
    </div>
  )
}

function fmtValue(v: AppViewData, n: number, whole = true): string {
  if (v.unit === 'money') return money(n, v.currency || 'EUR', { whole })
  if (v.unit === 'minutes') return hours(n, true)
  return n.toLocaleString()
}

function Body({ v, part, setPart }: { v: AppViewData; part: Part; setPart: (p: Part) => void }) {
  const fmt = (n: number) => fmtValue(v, n)
  const short = (n: number) => v.unit === 'money' ? moneyShort(n, v.currency || 'EUR') : v.unit === 'minutes' ? hours(n, true) : String(n)
  return (
    <>
      <div className="parts">
        <button type="button" className={`part-card ${part === 'records' ? 'on' : ''}`} onClick={() => setPart('records')}>
          <span className="part-l">{v.measure}</span>
          <span className="part-v tnum">{fmt(v.parts.confirmed.value)}</span>
          <span className="part-s">{v.parts.confirmed.note}{v.income !== undefined ? ` · ${money(v.income, v.currency || 'EUR', { whole: true })} came in` : ''}</span>
        </button>
        <button type="button" className={`part-card unresolved ${part === 'review' ? 'on' : ''}`} onClick={() => setPart('review')}>
          <span className="part-l">To review</span>
          <span className="part-v tnum">{v.parts.unresolved.count ? fmt(v.parts.unresolved.value) : '—'}</span>
          <span className="part-s">{v.parts.unresolved.count ? `${v.parts.unresolved.count} waiting, not in the total` : 'nothing waiting'}</span>
        </button>
        <button type="button" className={`part-card leftout ${part === 'left' ? 'on' : ''}`} onClick={() => setPart('left')}>
          <span className="part-l">Left out</span>
          <span className="part-v tnum">{v.parts.left_out.count}</span>
          <span className="part-s">{v.parts.left_out.count ? 'each says why' : 'nothing left out'}</span>
        </button>
      </div>
      {v.stats.length > 0 && <div className="kpis">{v.stats.map(s => <div key={s.label} className="kpi"><span className="kpi-l">{s.label}</span><span className="kpi-v tnum">{s.value}</span></div>)}</div>}
      {v.months.length > 0 && (
        <div className="card"><div className="card-head"><h3>{v.measure} by month</h3></div><div className="card-body">
          <MonthBars months={v.months.map(m => ({ month: m.key, confirmed: m.value, unresolved: 0 }))} currency={v.currency || 'EUR'} height={170} label={`${v.measure} by month`} fmt={fmt} fmtShort={short} words={['', '']} />
        </div></div>
      )}
      {v.groups.some(g => g.rows.length) && (
        <div className="two-col">{v.groups.filter(g => g.rows.length).map(g => {
          const top = Math.max(1, ...g.rows.map(r => v.unit === 'day' ? r.count : r.value))
          return (
            <div key={g.title} className="card"><div className="card-head"><h3>{g.title}</h3></div><div className="card-body group-bars">
              {g.rows.slice(0, 10).map(r => {
                const val = v.unit === 'day' ? r.count : r.value
                return (
                  <div key={r.key} className="group-bar">
                    <span className="ellipsis" title={r.label}>{r.label}</span>
                    <span className="track"><span className="fill" style={{ width: `${Math.max(2, 100 * val / top)}%` }} /></span>
                    <span className="tnum muted">{v.unit === 'day' ? `${r.count} d` : fmt(r.value)}</span>
                  </div>
                )
              })}
              {g.rows.length > 10 && <span className="muted small">and {g.rows.length - 10} more</span>}
            </div></div>
          )
        })}</div>
      )}
      <Tabs<Part> value={part} onChange={setPart} tabs={[
        { id: 'records', label: `Records (${v.records.length + v.more})` },
        { id: 'review', label: `To review (${v.unresolved.length})` },
        { id: 'left', label: `Left out (${v.left_out.length})` },
      ]} />
      {part === 'records' && (v.records.length ? <>
        <Recs list={v.records} v={v} />
        {v.more > 0 && <p className="muted small">The newest {v.records.length} are listed; {v.more} older ones are in the totals.</p>}
      </> : <Empty title="No records in this period" icon="inbox" />)}
      {part === 'review' && (v.unresolved.length ? <Recs list={v.unresolved} v={v} /> : <Empty title="Nothing to review" icon="check-circle">{v.parts.unresolved.note}</Empty>)}
      {part === 'left' && (v.left_out.length ? <Recs list={v.left_out} v={v} /> : <Empty title="Nothing left out" icon="check-circle" />)}
    </>
  )
}

function Recs({ list, v }: { list: AppRec[]; v: AppViewData }) {
  return (
    <ul className="list">{list.map(r => (
      <li key={r.key}><div className="list-row cost-row">
        <div className="cost-date muted small tnum">{day(r.date)}</div>
        <div className="grow">
          <div className="cost-title">{canOpen(r.url) ? <a href={r.url} target="_blank" rel="noreferrer">{r.title}</a> : r.title}</div>
          <div className="muted small">{r.detail}{r.note ? ` · ${r.note}` : ''}</div>
        </div>
        <div className="cost-amt tnum">{r.value === null ? '' : v.unit === 'money' ? money(r.value, r.currency || v.currency || 'EUR') : v.unit === 'minutes' ? (r.value ? hours(r.value) : 'all day') : ''}</div>
      </div></li>
    ))}</ul>
  )
}
