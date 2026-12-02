// Unusual spending (Pocket Money, with Calendar, Places and Weather as
// context): expenses far above what is usual for their category, rare big
// ones, and categories that ran high in a month. Each says what it was
// compared with and what else was going on that day. A pattern worth a
// look, never a verdict.
import { Link, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { CatMonth, SpendingResponse, UnusualItem, UnusualView } from '../lib/types'
import { asOf, canOpen, day, money, monthName } from '../lib/insights'
import { todayISO, addDays } from '../lib/format'
import { Icon } from '../components/icons'
import { ReadinessCard, ReadinessNotes, TierBadge } from '../components/Readiness'
import { announceChange, useOnChange } from '../components/Layout'
import { MoneyPairCard, SpendLink } from './PairCard'
import { Counting } from './CashFlow'
import { NotUnusualButton, useUnusualSkip } from '../components/NotUnusual'
import { Empty, Loading, Segmented, Tabs, useAsync } from '../pocket-ui/ui'

type Range = '12m' | 'year' | 'last' | 'all'
type Part = 'items' | 'months' | 'review' | 'left'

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

export default function Spending() {
  const [sp, setSp] = useSearchParams()
  const range = (sp.get('range') as Range) || '12m'
  const part = (sp.get('part') as Part) || 'items'
  const set = (k: string, v: string) => { const n = new URLSearchParams(sp); n.set(k, v); setSp(n, { replace: true }) }
  const [from, to] = bounds(range)
  const { data, error, reload } = useAsync(() => api.get<SpendingResponse>(`${V1}/views/spending?from=${from}&to=${to}`), [from, to])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">Unusual spending <TierBadge tier={data.tier} /></h2>
          <p className="muted">Payments far above what you usually pay in their category, with what else happened that day. Worth a look, not a verdict. If one is normal for you, press <b>Not unusual</b> and it won't be flagged again.</p>
        </div>
        <Segmented size="sm" value={range} onChange={v => set('range', v)} options={[{ value: '12m', label: '12 months' }, { value: 'year', label: 'This year' }, { value: 'last', label: 'Last year' }, { value: 'all', label: 'All' }]} />
      </div>
      {!data.available || !data.view ? <>
        <ReadinessCard r={data.readiness} />
        <Link to="/sources" className="btn"><Icon name="layers" size={15} />Linked apps</Link>
      </> : <View v={data.view} data={data} cur={data.currency || 'EUR'} part={part} setPart={p => set('part', p)} reload={reload} />}
    </div>
  )
}

function View({ v, data, cur, part, setPart, reload }: { v: UnusualView; data: SpendingResponse; cur: string; part: Part; setPart: (p: Part) => void; reload: () => void }) {
  const stale = data.sources.filter(s => s.stale)
  const done = () => { reload(); announceChange() }
  const missing = (['calendar', 'places', 'weather'] as const).filter(k => !v.context[k])
  return (
    <>
      <ReadinessNotes r={data.readiness} />
      {stale.length > 0 && <div className="callout warn"><Icon name="alert" size={15} /><span>{stale.map(s => `The last ${s.name} pull failed; this shows the one from ${asOf(s.as_of)}.`).join(' ')}</span></div>}
      <p>{v.count === 0 ? 'No payments in this period.' : <>You spent <b className="tnum">{money(v.spent, cur, { whole: true })}</b> across {v.count.toLocaleString()} payments in this period. {v.items.length === 0 ? 'None stood out.' : <><b>{v.items.length}</b> stood out.</>}</>}</p>
      {missing.length > 0 && (
        <p className="muted small row" style={{ gap: 6 }}><Icon name="info" size={13} /><span>Link {missing.map(m => 'Pocket ' + m[0].toUpperCase() + m.slice(1)).join(', ')} to see more of what happened on those days.</span></p>
      )}
      <Tabs<Part> value={part} onChange={setPart} tabs={[
        { id: 'items', label: `Stood out (${v.items.length})` },
        { id: 'months', label: `Months that ran high (${v.months.length})` },
        { id: 'review', label: `To check (${v.pending.length})` },
        { id: 'left', label: `Left out (${v.left_out.length})` },
      ]} />
      {part === 'items' && (v.items.length ? <div className="stack">{v.items.map(it => <ItemCard key={it.key} it={it} cur={cur} />)}</div>
        : <Empty title="Nothing unusual" icon="check-circle">No expense in this period was far above its category’s usual amount{v.floor ? `, or above ${money(v.floor, cur, { whole: true })} for a rare one` : ''}.</Empty>)}
      {part === 'months' && (v.months.length ? <ul className="list">{v.months.map(m => <MonthRow key={m.month + m.category} m={m} cur={cur} />)}</ul> : <Empty title="No month ran high" icon="check-circle" />)}
      {part === 'review' && (v.pending.length ? <div className="stack">{v.pending.map(p => <MoneyPairCard key={p.key} p={p} cur={cur} onDone={done} />)}</div>
        : <Empty title="Nothing to review" icon="check-circle">Two Money expenses of the same day, amount and payee, with no shared id, show up here.</Empty>)}
      {part === 'left' && (v.left_out.length ? <ul className="list">{v.left_out.map(l => (
        <li key={l.key}><div className="list-row cost-row">
          <div className="cost-date muted small tnum">{day(l.date)}</div>
          <div className="grow"><div className="cost-title">{l.title}</div><div className="muted small">{l.note}</div><div className="cost-links"><SpendLink url={l.url} /></div></div>
          <div className="cost-amt tnum">{(l.original / 100).toLocaleString(undefined, { minimumFractionDigits: 2 })} {l.currency}</div>
        </div></li>
      ))}</ul> : <Empty title="Nothing left out" icon="check-circle" />)}
      <Skipped skipped={v.skipped} />
      <p className="muted small">Never flagged: payments under {money(v.floor, cur, { whole: true })} (5 % of a usual month){v.regular ? `, and ${v.regular} regular payments (the same payee, about the same amount, at least twice in the year before)` : ''}.{v.too_early ? ` ${v.too_early} payments are not judged yet, because their month has fewer than 3 full months of Money history before it.` : ''}</p>
      <Counting rules={data.rules} />
    </>
  )
}

function ItemCard({ it, cur }: { it: UnusualItem; cur: string }) {
  return (
    <div className="card unusual-item"><div className="card-body">
      <div className="row" style={{ alignItems: 'flex-start' }}>
        <div className="grow">
          <div className="cost-title"><b className="tnum">{money(it.amount, cur)}</b>{it.title !== it.category ? <> to {it.title}</> : null}</div>
          <div className="muted small">{day(it.date)} · {it.category || 'No category'}</div>
        </div>
      </div>
      <div className="why">{it.rule === 'category'
        ? <>A payment in {it.category} is usually about {money(it.median, cur, { whole: true })} (the middle of your {it.history} {it.category} payments in the year before). Only payments above {money(it.threshold, cur, { whole: true })} are flagged.</>
        : <>You rarely pay for {it.category} ({it.history} {it.history === 1 ? 'time' : 'times'} in the year before), and this is bigger than 9 in 10 of all your payments that year (above {money(it.threshold, cur, { whole: true })}).</>}</div>
      {it.signals.length > 0 && <div className="signals">{it.signals.map((s, i) => <span key={i}>{s}</span>)}</div>}
      <div className="cost-links mt">
        <SpendLink url={it.url} />
        {it.place && <SpendLink url={it.place_url} app="Places" />}
        {it.day_url && (canOpen(it.day_url) ? <a className="open-link" href={it.day_url} target="_blank" rel="noreferrer" title="That day in Pocket Calendar">Calendar<Icon name="external" size={12} /></a> : <span className="open-link off">Calendar</span>)}
        <span className="push"><NotUnusualButton payee={it.title} category={it.category} /></span>
      </div>
    </div></div>
  )
}

/** What the person said is never unusual, each with a way to take it back. */
function Skipped({ skipped }: { skipped: number }) {
  const k = useUnusualSkip()
  if (!k.cats.length && !k.payees.length) return null
  return (
    <div className="card"><div className="card-body stack">
      <div className="small"><b>You said these are not unusual</b>{skipped ? <span className="muted"> · {skipped} {skipped === 1 ? 'payment' : 'payments'} in this period not judged</span> : null}</div>
      <div className="skip-list">
        {k.cats.map(c => <span key={'c' + c} className="skip-chip"><Icon name="tag" size={12} />{c}<button type="button" onClick={() => k.unskipCategory(c)} aria-label={`Flag ${c} again`} title="Flag again"><Icon name="x" size={12} /></button></span>)}
        {k.payees.map(p => <span key={'p' + p} className="skip-chip"><Icon name="user" size={12} />{p}<button type="button" onClick={() => k.unskipPayee(p)} aria-label={`Flag payments to ${p} again`} title="Flag again"><Icon name="x" size={12} /></button></span>)}
      </div>
    </div></div>
  )
}

function MonthRow({ m, cur }: { m: CatMonth; cur: string }) {
  return (
    <li><div className="list-row cost-row">
      <div className="cost-date muted small">{monthName(m.month)}{m.partial ? ' (so far)' : ''}</div>
      <div className="grow">
        <div className="cost-title">{m.category}</div>
        <div className="muted small">{m.why}</div>
        <div className="muted small">The months before: {m.window.map(w => money(w, cur, { whole: true })).join(' · ')}</div>
      </div>
      <div className="cost-amt tnum">{money(m.total, cur, { whole: true })}<div className="muted small">{m.count} expenses</div></div>
    </div></li>
  )
}
