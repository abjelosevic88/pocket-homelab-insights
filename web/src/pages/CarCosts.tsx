// Car costs (Garage + Money, counted once): the first cross-app view, and the
// one to check by hand. Every total splits into confirmed, to review and
// left out, and every part opens its records.
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { CarResponse, CarView, Line } from '../lib/types'
import { asOf, day, money } from '../lib/insights'
import { OpenLink, PairCardExport as PairCard } from './PairCard'
import { todayISO, addDays } from '../lib/format'
import { Icon } from '../components/icons'
import { HBars } from '../components/Chart'
import { MonthBars } from '../components/MonthBars'
import { announceChange, useOnChange } from '../components/Layout'
import { Empty, Loading, Segmented, Tabs, useAsync } from '../pocket-ui/ui'

type Range = '12m' | 'year' | 'last' | 'all'
type Part = 'counted' | 'review' | 'reviewed' | 'left'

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

export default function CarCosts() {
  const [sp, setSp] = useSearchParams()
  const range = (sp.get('range') as Range) || '12m'
  const part = (sp.get('part') as Part) || 'counted'
  const set = (k: string, v: string) => { const n = new URLSearchParams(sp); n.set(k, v); setSp(n, { replace: true }) }
  const [from, to] = bounds(range)
  const { data, error, reload } = useAsync(() => api.get<CarResponse>(`${V1}/views/car-costs?from=${from}&to=${to}`), [from, to])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">Car costs</h2>
          <p className="muted">From Pocket Garage and Pocket Money. A Garage record and the Money payment it was booked as are one cost, counted once.</p>
        </div>
        <Segmented size="sm" value={range} onChange={v => set('range', v)} options={[{ value: '12m', label: '12 months' }, { value: 'year', label: 'This year' }, { value: 'last', label: 'Last year' }, { value: 'all', label: 'All' }]} />
      </div>
      {!data.available ? <Blocked data={data} /> : <View v={data.view!} data={data} part={part} setPart={p => set('part', p)} reload={reload} />}
    </div>
  )
}

function Blocked({ data }: { data: CarResponse }) {
  return (
    <div className="card"><div className="card-body stack">
      <div className="row"><Icon name="lock" size={18} /><h3>Not shown</h3></div>
      <p className="muted">This view needs both apps, linked and up to date with Pocket Core. Right now:</p>
      <ul className="steps-list">{(data.blocked || []).map(b => <li key={b.app}><b>{b.name}</b>: {b.why}</li>)}</ul>
      <Link to="/sources" className="btn"><Icon name="layers" size={15} />Linked apps</Link>
    </div></div>
  )
}

function View({ v, data, part, setPart, reload }: { v: CarView; data: CarResponse; part: Part; setPart: (p: Part) => void; reload: () => void }) {
  const cur = v.currency
  const stale = (data.sources || []).filter(s => s.stale)
  return (
    <>
      <div className="parts">
        <button type="button" className={`part-card ${part === 'counted' ? 'on' : ''}`} onClick={() => setPart('counted')}>
          <span className="part-l">Confirmed</span>
          <span className="part-v tnum">{money(v.confirmed, cur)}</span>
          <span className="part-s">{v.lines.length} {v.lines.length === 1 ? 'cost' : 'costs'}, each counted once</span>
        </button>
        <button type="button" className={`part-card unresolved ${part === 'review' ? 'on' : ''}`} onClick={() => setPart('review')}>
          <span className="part-l">To review</span>
          <span className="part-v tnum">{money(v.unresolved, cur)}</span>
          <span className="part-s">{v.pending.length ? `${v.pending.length} possible ${v.pending.length === 1 ? 'duplicate' : 'duplicates'}, not in the total` : 'nothing waiting'}</span>
        </button>
        <button type="button" className={`part-card leftout ${part === 'left' ? 'on' : ''}`} onClick={() => setPart('left')}>
          <span className="part-l">Left out</span>
          <span className="part-v tnum">{v.left_out}</span>
          <span className="part-s">{v.left_out ? 'no date or another currency' : 'nothing left out'}</span>
        </button>
      </div>
      {stale.length > 0 && <div className="callout warn"><Icon name="alert" size={15} /><span>{stale.map(s => `The last ${s.name} pull failed (${s.detail || 'see Linked apps'}); this shows the previous one, from ${asOf(s.as_of)}.`).join(' ')}</span></div>}

      {v.months.length > 0 && (
        <div className="card"><div className="card-body">
          <MonthBars months={v.months} currency={cur} />
          <div className="legend"><span><i style={{ background: 'var(--accent)' }} />Confirmed</span>{v.unresolved > 0 && <span><i className="hatch" />To review (not in the total)</span>}</div>
        </div></div>
      )}
      {v.lines.length > 0 && (
        <div className="two-col">
          <div className="card"><div className="card-head"><h3>By vehicle</h3></div><div className="card-body"><HBars items={v.by_vehicle.map(g => ({ label: g.name, value: g.amount / 100, hint: `${g.count}` }))} format={n => money(n * 100, cur, { whole: true })} /></div></div>
          <div className="card"><div className="card-head"><h3>By kind</h3></div><div className="card-body"><HBars items={v.by_kind.map(g => ({ label: g.name, value: g.amount / 100, hint: `${g.count}` }))} format={n => money(n * 100, cur, { whole: true })} /></div></div>
        </div>
      )}

      <Tabs<Part> value={part} onChange={setPart} tabs={[
        { id: 'counted', label: `Counted (${v.lines.length})` },
        { id: 'review', label: `To review (${v.pending.length})` },
        { id: 'reviewed', label: `Reviewed (${v.decided.length})` },
        { id: 'left', label: `Left out (${v.excluded.length})` },
      ]} />
      {part === 'counted' && (v.lines.length ? <ul className="list">{v.lines.map(l => <LineRow key={l.key} l={l} cur={cur} />)}</ul> : <Empty title="No car costs in this period" icon="wrench" />)}
      {part === 'review' && (v.pending.length ? <div className="stack">{v.pending.map(p => <PairCard key={p.key} p={p} cur={cur} onDone={() => { reload(); announceChange() }} />)}</div> : <Empty title="Nothing to review" icon="check-circle">Every Money payment in a car category is either linked to its Garage record or clearly separate.</Empty>)}
      {part === 'reviewed' && (v.decided.length ? <div className="stack">{v.decided.map(p => <PairCard key={p.key} p={p} cur={cur} onDone={() => { reload(); announceChange() }} />)}</div> : <Empty title="Nothing reviewed yet" icon="review" />)}
      {part === 'left' && (v.excluded.length ? <ul className="list">{v.excluded.map(l => <LineRow key={l.key} l={l} cur={cur} left />)}</ul> : <Empty title="Nothing left out" icon="check-circle" />)}

      <Counting v={v} />
    </>
  )
}

function LineRow({ l, cur, left }: { l: Line; cur: string; left?: boolean }) {
  return (
    <li>
      <div className="list-row cost-row">
        <div className="cost-date muted small tnum">{day(l.date)}</div>
        <div className="grow">
          <div className="cost-title">{l.title}</div>
          <div className="muted small">{l.vehicle ? `${l.vehicle} · ` : ''}{l.detail.replace(/^Garage · .*$/, 'Garage')}{l.note ? ` · ${l.note}` : ''}</div>
          <div className="cost-links"><OpenLink l={l} />{(l.with || []).map(w => <OpenLink key={w.key} l={w} />)}</div>
          {l.with && l.with.length > 0 && <div className="muted small">{l.with.map(w => `${w.title} (${w.note})`).join(' · ')}</div>}
        </div>
        <div className="cost-amt tnum">{left ? (l.original || '—') : money(l.amount, cur)}</div>
      </div>
    </li>
  )
}

function Counting({ v }: { v: CarView }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="card"><div className="card-body">
      <button type="button" className="linkish" onClick={() => setOpen(!open)}><Icon name={open ? 'chevron-down' : 'chevron-right'} size={14} />How this is counted</button>
      {open && <div className="recap mt">
        <p><b>One row is one cost:</b> a Garage service record, repair, upgrade, expense or fill-up, or a Money expense in a car category. A Garage record and the Money payment it was booked as share an id and count once ({v.parts.garage_and_money} here); {v.parts.garage_only} are only in Garage, {v.parts.money_only} only in Money{v.parts.same_by_review ? `, and ${v.parts.same_by_review} more were counted once because you said so` : ''}.</p>
        <p><b>The date</b> is the day it happened: Garage’s date, or Money’s for costs only in Money. <b>The currency</b> is {v.currency}; a payment in another currency counts with Money’s {v.currency} amount, else it is left out and listed.</p>
        <p><b>To review</b> is a Money expense in a car category on the same day and with the same amount as a Garage cost, but not linked to it. It is never added in and never dropped until you decide.</p>
        <p><b>Car categories in Money:</b> {v.car_categories.length ? v.car_categories.map(c => c.name).join(', ') : 'none found'}{v.car_categories.length && !v.car_categories[0].chosen ? ' (found by name; choose them yourself in Settings → Car costs)' : ''}.</p>
      </div>}
    </div></div>
  )
}
