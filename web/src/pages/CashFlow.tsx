// Money (Pocket Money): a month in plain numbers and where the money went,
// money in and out by month, payments worth a look, and what to expect.
// The forecast's workings (its median table, the backtest against two
// simple guesses, every month, possible duplicates, what is left out) are
// folded under "Details" for whoever wants to check them.
import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { BacktestRow, CashFlowResponse, CashFlowView, FlowMonth, MonthForecast, MonthSummary, Rule, Score, SpendingResponse } from '../lib/types'
import { asOf, day, money, moneyShort, monthName } from '../lib/insights'
import { todayISO } from '../lib/format'
import { Icon } from '../components/icons'
import { useWidth } from '../components/MonthBars'
import { ReadinessCard, ReadinessNotes } from '../components/Readiness'
import { announceChange, useOnChange } from '../components/Layout'
import { MoneyPairCard, SpendLink } from './PairCard'
import { CatBar, monthWord } from './Home'
import { Empty, Loading, Tabs, useAsync } from '../pocket-ui/ui'

type Part = 'forecast' | 'backtest' | 'months' | 'review' | 'left'

export default function CashFlow() {
  const [sp, setSp] = useSearchParams()
  const part = (sp.get('part') as Part) || 'forecast'
  const setPart = (p: Part) => { const n = new URLSearchParams(sp); n.set('part', p); setSp(n, { replace: true }) }
  const { data, error, reload } = useAsync(() => api.get<CashFlowResponse>(`${V1}/views/cash-flow`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="money-page stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Money</h2>
        <p className="muted">From Pocket Money. Each payment counts once; moving money between your own accounts is not spending.</p>
      </div></div>
      {!data.available || !data.view ? <>
        <ReadinessCard r={data.readiness} />
        <Link to="/sources" className="btn"><Icon name="layers" size={15} />Linked apps</Link>
      </> : <View v={data.view} data={data} part={part} setPart={setPart} reload={reload} />}
    </div>
  )
}

function View({ v, data, part, setPart, reload }: { v: CashFlowView; data: CashFlowResponse; part: Part; setPart: (p: Part) => void; reload: () => void }) {
  const cur = v.currency
  const fc = v.forecast
  const stale = data.sources.filter(s => s.stale)
  const done = () => { reload(); announceChange() }
  const best = bestScore(v.backtest.scores)
  const [sp] = useSearchParams()
  const [details, setDetails] = useState(() => !!sp.get('part'))
  return (
    <>
      {stale.length > 0 && <div className="callout warn"><Icon name="alert" size={15} /><span>{stale.map(s => `The last ${s.name} read failed; this shows what it held on ${asOf(s.as_of)}.`).join(' ')}</span></div>}
      <MonthPanel cur={cur} />

      <div className="card"><div className="card-head"><h3>Money in and out, by month</h3></div><div className="card-body">
        <InOutChart history={v.history} forecast={fc.available ? fc.months.slice(0, 1) : []} cur={cur} />
        <div className="flow-legend"><span><i className="in" />Came in</span><span><i className="out" />Went out</span>{fc.available && <span><i className="fc" />Expected this month</span>}</div>
      </div></div>

      <Unusual cur={cur} />

      <section className="stack">
        <h3 className="group-h">What to expect</h3>
        {fc.available ? (
          <div className="fc-months">{fc.months.map((m, i) => <ForecastCard key={m.month} m={m} cur={cur} first={i === 0} />)}</div>
        ) : <div className="callout"><Icon name="info" size={15} /><span>{fc.why}</span></div>}
        <Link to="/analyses/runway" className="hub-card">
          <span className="tile-ico"><Icon name="hourglass" size={15} /></span>
          <div className="grow"><b>How long would the money last?</b><span className="muted small">Enter what you have; it replays your real weeks to show how long that lasts.</span></div>
          <Icon name="chevron-right" size={16} className="muted" />
        </Link>
      </section>

      <div className="card"><div className="card-body">
        <button type="button" className="linkish" onClick={() => setDetails(!details)}><Icon name={details ? 'chevron-down' : 'chevron-right'} size={14} />Details: how the forecast is made, how good it is, every month</button>
      </div></div>
      {details && <>
        <ReadinessNotes r={data.readiness} />
        <div className="card"><div className="card-head"><h3>Is the forecast any good?</h3></div><div className="card-body stack">
          {v.backtest.available ? <>
            <p className="muted small">Each past month was forecast again from the Money data Insights held on its first day, never from what came in later, and compared with what happened. The average miss on money in minus money out, over {v.backtest.scores[0]?.months} {v.backtest.scores[0]?.months === 1 ? 'month' : 'months'}:</p>
            <div className="score-row">{v.backtest.scores.map(s => (
              <div key={s.method} className={`score ${best === s.method ? 'best' : ''}`}>
                <div className="kpi-l">{SCORE_NAME[s.method]}</div>
                <div className="kpi-v tnum">{s.months ? money(s.mae, cur, { whole: true }) : '—'}</div>
                <div className="kpi-s muted small">{s.months ? `off on average, over ${s.months} ${s.months === 1 ? 'month' : 'months'}${best === s.method ? ' · closest' : ''}` : 'no month to compare'}</div>
              </div>
            ))}</div>
            {best && best !== 'forecast' && <p className="small">Here a simple guess did better than the forecast. That happens with irregular income or one-off costs; the forecast is still shown, and so is the guess.</p>}
          </> : <div className="callout"><Icon name="hourglass" size={15} /><span>{v.backtest.why}</span></div>}
        </div></div>
        <div className="card"><div className="card-head"><h3>Money in minus money out</h3></div><div className="card-body">
          <FlowChart history={v.history} forecast={fc.available ? fc.months : []} cur={cur} />
          <div className="flow-legend"><span><i className="in" />More came in than went out</span><span><i className="out" />More went out</span>{fc.available && <span><i className="fc" />Forecast</span>}</div>
        </div></div>
        <Tabs<Part> value={part} onChange={setPart} tabs={[
          { id: 'forecast', label: 'How it was forecast' },
          { id: 'backtest', label: `Backtest (${v.backtest.rows.length})` },
          { id: 'months', label: `Months (${v.history.length})` },
          { id: 'review', label: `To check (${v.pending.length})` },
          { id: 'left', label: `Left out (${v.left_out.length})` },
        ]} />
        {part === 'forecast' && <Categories v={v} />}
        {part === 'backtest' && (v.backtest.rows.length ? <BacktestTable rows={v.backtest.rows} cur={cur} /> : <Empty title="No month tested yet" icon="hourglass">{v.backtest.why}</Empty>)}
        {part === 'months' && <Months list={v.history} cur={cur} />}
        {part === 'review' && (v.pending.length ? <div className="stack">{v.pending.map(p => <MoneyPairCard key={p.key} p={p} cur={cur} onDone={done} />)}</div> : <Empty title="Nothing to check" icon="check-circle">Two Money payments of the same kind, day, amount and payee, with no shared id, show up here.</Empty>)}
        {part === 'left' && <div className="stack">
          {v.left_out.length ? <ul className="list">{v.left_out.map(l => (
            <li key={l.key}><div className="list-row cost-row">
              <div className="cost-date muted small tnum">{day(l.date)}</div>
              <div className="grow"><div className="cost-title">{l.title}</div><div className="muted small">{l.note}</div><div className="cost-links"><SpendLink url={l.url} /></div></div>
              <div className="cost-amt tnum">{(l.original / 100).toLocaleString(undefined, { minimumFractionDigits: 2 })} {l.currency}</div>
            </div></li>
          ))}</ul> : <Empty title="Nothing left out" icon="check-circle" />}
          {v.transfers > 0 && <p className="muted small">{v.transfers} transfers between your own accounts are not counted: they move money, they do not spend or earn it.</p>}
        </div>}
        <Counting rules={data.rules} />
      </>}
    </>
  )
}

/** One month: what went out and came in, against a usual month, and where it went. Steps back and forth. */
function MonthPanel({ cur }: { cur: string }) {
  const today = todayISO()
  const thisMonth = today.slice(0, 7)
  const lastMonth = (() => { const d = new Date(Number(today.slice(0, 4)), Number(today.slice(5, 7)) - 2, 1); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}` })()
  const [sp, setSp] = useSearchParams()
  const month = sp.get('month') || lastMonth
  const { data } = useAsync(() => api.get<{ available: boolean; currency: string; month: MonthSummary; first: string; last: string }>(`${V1}/views/money/month?month=${month}`), [month])
  const step = (n: number) => {
    const d = new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)) - 1 + n, 1)
    const m = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
    const q = new URLSearchParams(sp); q.set('month', m); setSp(q, { replace: true })
  }
  if (!data) return <div className="card"><div className="card-body"><Loading /></div></div>
  if (!data.available) return null
  const m = data.month
  const word = monthWord(m.month, today)
  const partial = m.month === thisMonth
  const cats = m.categories
  const max = Math.max(1, ...cats.map(c => Math.max(c.amount, partial ? 0 : c.usual)))
  const usualKnown = m.usual_months.length > 0 && !partial
  const d = m.spent - m.usual_spent
  return (
    <div className="card"><div className="card-body stack">
      <div className="month-step">
        <button type="button" className="btn ghost icon-only sm" onClick={() => step(-1)} disabled={!!data.first && m.month <= data.first} aria-label="Month before"><Icon name="chevron-left" size={16} /></button>
        <h3>{word}{partial ? ' so far' : ''}</h3>
        <button type="button" className="btn ghost icon-only sm" onClick={() => step(1)} disabled={m.month >= thisMonth} aria-label="Month after"><Icon name="chevron-right" size={16} /></button>
      </div>
      {m.count === 0 ? <p className="muted">Nothing was logged in Pocket Money in {word}.</p> : <>
        <p className="home-lead">You spent <b className="tnum">{money(m.spent, cur, { whole: true })}</b>{m.income > 0 && <> and received <b className="tnum">{money(m.income, cur, { whole: true })}</b></>}.</p>
        {usualKnown && m.usual_spent > 0 && (
          <p className="home-line">
            {Math.abs(d) < m.usual_spent * 0.05 ? <span className="diff same">About as much as a usual month</span>
              : <span className={`diff ${d > 0 ? 'up' : 'down'}`}><Icon name={d > 0 ? 'arrow-up' : 'arrow-down'} size={13} />{money(Math.abs(d), cur, { whole: true })} {d > 0 ? 'more' : 'less'} than a usual month</span>}
            <span className="muted">Usual: about {money(m.usual_spent, cur, { whole: true })}, the middle of {m.usual_months.map(x => monthName(x, true)).join(', ')}.</span>
          </p>
        )}
        {!usualKnown && !partial && <p className="muted small">Not enough months before this one to say what is usual.</p>}
        {cats.length > 0 && <>
          <div className="muted small">Where it went{usualKnown ? ' (the line marks a usual month)' : ''}</div>
          <div className="cat-bars">{cats.map(c => <CatBar key={c.category} c={c} max={max} cur={cur} usualKnown={usualKnown} />)}</div>
        </>}
      </>}
    </div></div>
  )
}

/** Unusual payments of the last 12 months, as one line that opens the list. */
function Unusual({ cur }: { cur: string }) {
  const t = todayISO()
  const from = (() => { const d = new Date(t); d.setDate(d.getDate() - 364); return d.toISOString().slice(0, 10) })()
  const { data } = useAsync(() => api.get<SpendingResponse>(`${V1}/views/spending?from=${from}&to=${t}`), [])
  const v = data?.view
  if (!v) return null
  const top = v.items.slice().sort((a, b) => b.amount - a.amount).slice(0, 3)
  return (
    <Link to="/spending" className="hub-card">
      <span className="tile-ico"><Icon name="zap" size={15} /></span>
      <div className="grow">
        <b>{v.items.length === 0 ? 'Nothing unusual in the last 12 months' : `${v.items.length} unusual ${v.items.length === 1 ? 'payment' : 'payments'} in the last 12 months`}</b>
        <span className="muted small">{v.items.length === 0 ? 'No payment was far above what you usually pay in its category.' : top.map(i => `${i.title} ${money(i.amount, cur, { whole: true })}`).join(' · ')}</span>
      </div>
      <Icon name="chevron-right" size={16} className="muted" />
    </Link>
  )
}

/** Money in and out side by side per month; this month's expected totals hatched behind what came so far. */
function InOutChart({ history, forecast, cur }: { history: FlowMonth[]; forecast: MonthForecast[]; cur: string }) {
  const [ref, W] = useWidth(600)
  const [hover, setHover] = useState<number | null>(null)
  const H = 210, L = 52, R = 8, T = 10, B = 24
  const rows = useMemo(() => {
    const out = history.slice(-12).map(h => ({ month: h.month, income: h.income, expense: h.expense, fcIn: 0, fcOut: 0 }))
    for (const f of forecast) {
      const r = out.find(o => o.month === f.month)
      if (r) { r.fcIn = f.income; r.fcOut = f.expense } else out.push({ month: f.month, income: 0, expense: 0, fcIn: f.income, fcOut: f.expense })
    }
    return out
  }, [history, forecast])
  if (!rows.length) return <p className="muted">No months yet.</p>
  const max = Math.max(1, ...rows.flatMap(r => [r.income, r.expense, r.fcIn, r.fcOut]))
  const y = (v: number) => T + (H - T - B) * (1 - v / max)
  const slot = (W - L - R) / rows.length
  const bw = Math.max(3, Math.min(16, slot * 0.32))
  const every = Math.max(1, Math.ceil(rows.length / Math.max(1, Math.floor((W - L - R) / 44))))
  return (
    <div className="chart" ref={ref}>
      <svg viewBox={`0 0 ${W} ${H}`} width={W} height={H} role="img" aria-label="Money in and out by month">
        <defs>
          <pattern id="io-in" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="var(--surface)" /><line x1="0" y1="0" x2="0" y2="6" stroke="var(--flow-in)" strokeWidth="2" /></pattern>
          <pattern id="io-out" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="var(--surface)" /><line x1="0" y1="0" x2="0" y2="6" stroke="var(--flow-out)" strokeWidth="2" /></pattern>
        </defs>
        {[0, max / 2, max].map(t => <g key={t}><line className="grid" x1={L} x2={W - R} y1={y(t)} y2={y(t)} /><text className="tick" x={L - 6} y={y(t) + 4} textAnchor="end">{moneyShort(t, cur)}</text></g>)}
        {rows.map((r, i) => {
          const x0 = L + i * slot + slot / 2 - bw - 1
          const bar = (x: number, v: number, fill: string, hatch?: string, fc?: number) => <>
            {!!fc && fc > v && <rect x={x} y={y(fc)} width={bw} height={Math.max(1, y(v) - y(fc))} rx={2} fill={`url(#${hatch})`} />}
            <rect x={x} y={y(v)} width={bw} height={Math.max(v ? 1 : 0, H - B - y(v))} rx={2} fill={fill} opacity={hover === null || hover === i ? 1 : .55} />
          </>
          return (
            <g key={r.month} onMouseEnter={() => setHover(i)} onMouseLeave={() => setHover(null)}>
              <rect x={L + i * slot} y={T} width={slot} height={H - T - B} fill="transparent" />
              {bar(x0, r.income, 'var(--flow-in)', 'io-in', r.fcIn)}
              {bar(x0 + bw + 2, r.expense, 'var(--flow-out)', 'io-out', r.fcOut)}
              {i % every === 0 && <text className="tick" x={L + i * slot + slot / 2} y={H - 7} textAnchor="middle">{monthName(r.month, true)}{r.month.endsWith('-01') || i === 0 ? ` ’${r.month.slice(2, 4)}` : ''}</text>}
            </g>
          )
        })}
      </svg>
      {hover !== null && rows[hover] && (
        <div className="chart-tip" style={{ left: Math.min(W - 100, Math.max(100, L + hover * slot + slot / 2)), top: 0 }}>
          <b>{monthName(rows[hover].month)}</b>
          <span>{money(rows[hover].income, cur, { whole: true })} came in{rows[hover].fcIn ? ` (about ${money(rows[hover].fcIn, cur, { whole: true })} expected)` : ''}</span>
          <span>{money(rows[hover].expense, cur, { whole: true })} went out{rows[hover].fcOut ? ` (about ${money(rows[hover].fcOut, cur, { whole: true })} expected)` : ''}</span>
        </div>
      )}
    </div>
  )
}

const SCORE_NAME: Record<Score['method'], string> = { forecast: 'The forecast', last_month: 'Guess: same as last month', last_year: 'Guess: same month last year' }

function bestScore(s: Score[]): string {
  const ok = s.filter(x => x.months > 0)
  if (!ok.length) return ''
  return ok.reduce((a, b) => (b.mae < a.mae ? b : a)).method
}

function ForecastCard({ m, cur, first }: { m: MonthForecast; cur: string; first: boolean }) {
  const left = m.net >= 0
  return (
    <div className="card fc-month"><div className="card-body">
      <div className="muted small">{monthName(m.month)}{first ? ', this month' : ''}</div>
      <div className={`big-num tnum ${left ? '' : 'num-neg'}`}>{money(Math.abs(m.net), cur, { whole: true })}</div>
      <div className="small">{left ? 'likely left over' : 'likely short'}: about {money(m.income, cur, { whole: true })} in, {money(m.expense, cur, { whole: true })} out</div>
      <dl>
        {m.actual && <><dt>{m.partial ? 'So far' : 'What happened'}</dt><dd>{money(m.actual.net, cur, { sign: true, whole: true })}</dd></>}
        <dt>Last month</dt><dd>{m.last_month ? money(m.last_month.net, cur, { sign: true, whole: true }) : '—'}</dd>
        <dt>A year before</dt><dd>{m.last_year ? money(m.last_year.net, cur, { sign: true, whole: true }) : 'no data'}</dd>
      </dl>
      {m.yearly.length > 0 && <p className="muted small mt">Includes {m.yearly.map(y => `${y.title} (${money(y.amount, cur, { whole: true })}, yearly)`).join(', ')}.</p>}
    </div></div>
  )
}

/** Net per month as bars from a zero line; forecast months hatched. */
function FlowChart({ history, forecast, cur }: { history: FlowMonth[]; forecast: MonthForecast[]; cur: string }) {
  const [ref, W] = useWidth(600)
  const [hover, setHover] = useState<number | null>(null)
  const H = 200, L = 52, R = 8, T = 10, B = 24
  const bars = useMemo(() => {
    const seen = new Set<string>()
    const out: { month: string; net: number; income: number; expense: number; fc: boolean; partial: boolean }[] = []
    for (const h of history.slice(-18)) { out.push({ month: h.month, net: h.net, income: h.income, expense: h.expense, fc: false, partial: false }); seen.add(h.month) }
    for (const f of forecast) {
      const i = out.findIndex(o => o.month === f.month)
      const row = { month: f.month, net: f.net, income: f.income, expense: f.expense, fc: true, partial: f.partial }
      if (i >= 0) out[i] = row
      else out.push(row)
    }
    return out
  }, [history, forecast])
  if (!bars.length) return <p className="muted">No months yet.</p>
  const hi = Math.max(0, ...bars.map(b => b.net)), lo = Math.min(0, ...bars.map(b => b.net))
  const span = Math.max(1, hi - lo)
  const y = (v: number) => T + (H - T - B) * (hi - v) / span
  const slot = (W - L - R) / bars.length
  const bw = Math.max(4, Math.min(30, slot * 0.62))
  const every = Math.max(1, Math.ceil(bars.length / Math.max(1, Math.floor((W - L - R) / 44))))
  const ticks = [hi, 0, lo].filter((t, i, a) => a.indexOf(t) === i)
  return (
    <div className="chart" ref={ref}>
      <svg viewBox={`0 0 ${W} ${H}`} width={W} height={H} role="img" aria-label="Money in minus money out, by month">
        <defs>
          <pattern id="fc-in" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="var(--surface)" /><line x1="0" y1="0" x2="0" y2="6" stroke="var(--flow-in)" strokeWidth="2.4" /></pattern>
          <pattern id="fc-out" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="var(--surface)" /><line x1="0" y1="0" x2="0" y2="6" stroke="var(--flow-out)" strokeWidth="2.4" /></pattern>
        </defs>
        {ticks.map(t => <g key={t}><line className="grid" x1={L} x2={W - R} y1={y(t)} y2={y(t)} style={t === 0 ? { stroke: 'var(--border-strong)' } : undefined} /><text className="tick" x={L - 6} y={y(t) + 4} textAnchor="end">{moneyShort(t, cur)}</text></g>)}
        {bars.map((b, i) => {
          const x = L + i * slot + (slot - bw) / 2
          const top = y(Math.max(0, b.net)), bot = y(Math.min(0, b.net))
          const pos = b.net >= 0
          return (
            <g key={b.month} onMouseEnter={() => setHover(i)} onMouseLeave={() => setHover(null)}>
              <rect x={L + i * slot} y={T} width={slot} height={H - T - B} fill="transparent" />
              <rect x={x} y={top} width={bw} height={Math.max(1, bot - top)} rx={3}
                fill={b.fc ? `url(#${pos ? 'fc-in' : 'fc-out'})` : pos ? 'var(--flow-in)' : 'var(--flow-out)'}
                stroke={b.fc ? (pos ? 'var(--flow-in)' : 'var(--flow-out)') : 'none'} strokeWidth={b.fc ? 1.2 : 0}
                opacity={hover === null || hover === i ? 1 : .55} />
              {i % every === 0 && <text className="tick" x={x + bw / 2} y={H - 7} textAnchor="middle">{monthName(b.month, true)}{b.month.endsWith('-01') || i === 0 ? ` ’${b.month.slice(2, 4)}` : ''}</text>}
            </g>
          )
        })}
      </svg>
      {hover !== null && bars[hover] && (
        <div className="chart-tip" style={{ left: Math.min(W - 100, Math.max(100, L + hover * slot + slot / 2)), top: 0 }}>
          <b>{monthName(bars[hover].month)}{bars[hover].fc ? ' · forecast' : ''}</b>
          <span>{money(bars[hover].income, cur, { whole: true })} in</span>
          <span>{money(bars[hover].expense, cur, { whole: true })} out</span>
          <span><b>{money(bars[hover].net, cur, { sign: true, whole: true })}</b></span>
        </div>
      )}
    </div>
  )
}

function Categories({ v }: { v: CashFlowView }) {
  const fc = v.forecast, cur = v.currency
  if (!fc.available) return <Empty title="No forecast yet" icon="hourglass">{fc.why}</Empty>
  return (
    <div className="card"><div className="card-body stack">
      <p className="muted small">Made on {day(fc.made_on)} from {fc.window.map(m => monthName(m)).join(', ')}. For each category: its total in each of those months, and the median (the middle value: one unusual month barely moves it). The forecast is the sum of the medians{fc.months.some(m => m.yearly.length) ? ', plus a yearly subscription in the month it falls due' : ''}.</p>
      <div className="table-wrap"><table className="table compact econ">
        <thead><tr><th>Category</th>{fc.window.map(m => <th key={m} className="num">{monthName(m, true)}</th>)}<th className="num">Median</th></tr></thead>
        <tbody>
          {fc.categories.map(c => (
            <tr key={c.kind + c.category}>
              <td className="wrap">{c.category}<div className="muted small">{c.kind === 'income' ? 'in' : 'out'}</div></td>
              {c.window.map((w, i) => <td key={i} className="num muted">{w ? moneyShort(w, cur) : '—'}</td>)}
              <td className="num"><b>{money(c.median, cur, { whole: true })}</b></td>
            </tr>
          ))}
          <tr><td><b>Money in</b></td>{fc.window.map(m => <td key={m} />)}<td className="num"><b>{money(fc.income, cur, { whole: true })}</b></td></tr>
          <tr><td><b>Money out</b></td>{fc.window.map(m => <td key={m} />)}<td className="num"><b>{money(fc.expense, cur, { whole: true })}</b></td></tr>
        </tbody>
      </table></div>
      {fc.months.flatMap(m => m.yearly).length > 0 && <ul className="list">{fc.months.flatMap(m => m.yearly.map(y => (
        <li key={m.month + y.key}><div className="list-row cost-row">
          <div className="cost-date muted small">{monthName(m.month)}</div>
          <div className="grow"><div className="cost-title">{y.title}</div><div className="muted small">{y.note}</div><div className="cost-links"><SpendLink url={y.url} /></div></div>
          <div className="cost-amt tnum">{money(y.amount, cur)}</div>
        </div></li>
      )))}</ul>}
    </div></div>
  )
}

function BacktestTable({ rows, cur }: { rows: BacktestRow[]; cur: string }) {
  const n = (v: number | null | undefined) => v === null || v === undefined ? '—' : money(v, cur, { whole: true })
  return (
    <div className="card"><div className="table-wrap"><table className="table compact econ">
      <thead><tr><th>Month</th><th>From the data held on</th><th className="num">Forecast</th><th className="num">Actual</th><th className="num">Forecast off by</th><th className="num">Last month off by</th><th className="num">Last year off by</th></tr></thead>
      <tbody>{rows.slice().reverse().map(r => r.skipped ? (
        <tr key={r.month}><td>{monthName(r.month)}</td><td colSpan={6} className="muted small">{r.skipped}</td></tr>
      ) : (
        <tr key={r.month}>
          <td>{monthName(r.month)}</td>
          <td className="muted small">{asOf(r.snapshot_at)}</td>
          <td className="num">{money(r.forecast.net, cur, { sign: true, whole: true })}</td>
          <td className="num">{money(r.actual.net, cur, { sign: true, whole: true })}</td>
          <td className="num"><b>{n(r.err_forecast)}</b></td>
          <td className="num">{n(r.err_last_month)}</td>
          <td className="num">{n(r.err_last_year)}</td>
        </tr>
      ))}</tbody>
    </table></div></div>
  )
}

function Months({ list, cur }: { list: FlowMonth[]; cur: string }) {
  if (!list.length) return <Empty title="No months yet" icon="calendar" />
  return (
    <div className="card"><div className="table-wrap"><table className="table compact econ">
      <thead><tr><th>Month</th><th className="num">In</th><th className="num">Out</th><th className="num">In − out</th><th className="num">To review</th><th className="num">Left out</th></tr></thead>
      <tbody>{list.slice().reverse().map(m => (
        <tr key={m.month}>
          <td>{monthName(m.month)}</td>
          <td className="num">{money(m.income, cur, { whole: true })}</td>
          <td className="num">{money(m.expense, cur, { whole: true })}</td>
          <td className={`num ${m.net < 0 ? 'num-neg' : ''}`}><b>{money(m.net, cur, { sign: true, whole: true })}</b></td>
          <td className="num muted">{m.unresolved ? money(m.unresolved, cur, { whole: true }) : '—'}</td>
          <td className="num muted">{m.left_out || '—'}</td>
        </tr>
      ))}</tbody>
    </table></div></div>
  )
}

export function Counting({ rules }: { rules: Rule[] }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="card"><div className="card-body">
      <button type="button" className="linkish" onClick={() => setOpen(!open)}><Icon name={open ? 'chevron-down' : 'chevron-right'} size={14} />How this is counted</button>
      {open && <div className="recap mt">{rules.map(r => (
        <div key={r.id} className="mt">
          <p><b>{r.name}.</b> {r.grain}</p>
          <p className="muted small"><b>Date:</b> {r.date} <b>Currency:</b> {r.currency} <b>Joins:</b> {r.joins} <b>Traced by:</b> {r.trace}</p>
          <p className="muted small"><b>Confirmed:</b> {r.confirmed} <b>To review:</b> {r.unresolved} <b>Left out:</b> {r.left_out}</p>
        </div>
      ))}</div>}
    </div></div>
  )
}

