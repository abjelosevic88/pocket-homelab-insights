// The cash-flow forecast (Pocket Money): each category's median over the last
// six complete months, plus yearly subscriptions, always beside two simple
// baselines (last month, the same month last year), and backtested only on
// the Money snapshots Insights held at each forecast date.
import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { BacktestRow, CashFlowResponse, CashFlowView, FlowMonth, MonthForecast, Rule, Score } from '../lib/types'
import { asOf, day, money, moneyShort, monthName } from '../lib/insights'
import { Icon } from '../components/icons'
import { useWidth } from '../components/MonthBars'
import { ReadinessCard, ReadinessNotes, TierBadge } from '../components/Readiness'
import { announceChange, useOnChange } from '../components/Layout'
import { MoneyPairCard, SpendLink } from './PairCard'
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
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Cash flow <TierBadge tier={data.tier} /></h2>
        <p className="muted">From Pocket Money: what came in and went out each month, and a forecast for this month and the next two, always next to two simple guesses so you can see whether it is any better.</p>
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
  return (
    <>
      <ReadinessNotes r={data.readiness} />
      {stale.length > 0 && <div className="callout warn"><Icon name="alert" size={15} /><span>{stale.map(s => `The last ${s.name} pull failed; this shows the one from ${asOf(s.as_of)}.`).join(' ')}</span></div>}
      {fc.available ? (
        <div className="fc-months">{fc.months.map((m, i) => <ForecastCard key={m.month} m={m} cur={cur} first={i === 0} />)}</div>
      ) : <div className="callout"><Icon name="info" size={15} /><span>{fc.why}</span></div>}

      <div className="card"><div className="card-head"><h3>Money in minus money out, by month</h3></div><div className="card-body">
        <FlowChart history={v.history} forecast={fc.available ? fc.months : []} cur={cur} />
        <div className="flow-legend"><span><i className="in" />More came in than went out</span><span><i className="out" />More went out</span>{fc.available && <span><i className="fc" />Forecast</span>}</div>
      </div></div>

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
          <button type="button" className="linkish" onClick={() => setPart('backtest')}>Every month tested</button>
        </> : <div className="callout"><Icon name="hourglass" size={15} /><span>{v.backtest.why}</span></div>}
      </div></div>

      <Tabs<Part> value={part} onChange={setPart} tabs={[
        { id: 'forecast', label: 'How it was forecast' },
        { id: 'backtest', label: `Backtest (${v.backtest.rows.length})` },
        { id: 'months', label: `Months (${v.history.length})` },
        { id: 'review', label: `To review (${v.pending.length})` },
        { id: 'left', label: `Left out (${v.left_out.length})` },
      ]} />
      {part === 'forecast' && <Categories v={v} />}
      {part === 'backtest' && (v.backtest.rows.length ? <BacktestTable rows={v.backtest.rows} cur={cur} /> : <Empty title="No month tested yet" icon="hourglass">{v.backtest.why}</Empty>)}
      {part === 'months' && <Months list={v.history} cur={cur} />}
      {part === 'review' && (v.pending.length ? <div className="stack">{v.pending.map(p => <MoneyPairCard key={p.key} p={p} cur={cur} onDone={done} />)}</div> : <Empty title="Nothing to review" icon="check-circle">Two Money transactions of the same kind, day, amount and payee, with no shared id, show up here.</Empty>)}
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
    </>
  )
}

const SCORE_NAME: Record<Score['method'], string> = { forecast: 'The forecast', last_month: 'Guess: same as last month', last_year: 'Guess: same month last year' }

function bestScore(s: Score[]): string {
  const ok = s.filter(x => x.months > 0)
  if (!ok.length) return ''
  return ok.reduce((a, b) => (b.mae < a.mae ? b : a)).method
}

function ForecastCard({ m, cur, first }: { m: MonthForecast; cur: string; first: boolean }) {
  return (
    <div className="card fc-month"><div className="card-body">
      <div className="muted small">{monthName(m.month)}{first ? ' · this month' : ''}</div>
      <div className={`big-num tnum ${m.net < 0 ? 'num-neg' : ''}`}>{money(m.net, cur, { sign: true, whole: true })}</div>
      <div className="muted small">forecast: {money(m.income, cur, { whole: true })} in, {money(m.expense, cur, { whole: true })} out</div>
      <dl>
        {m.actual && <><dt>{m.partial ? 'So far' : 'Actual'}</dt><dd>{money(m.actual.net, cur, { sign: true, whole: true })}</dd></>}
        <dt>Same as last month</dt><dd>{m.last_month ? money(m.last_month.net, cur, { sign: true, whole: true }) : '—'}</dd>
        <dt>Same month last year</dt><dd>{m.last_year ? money(m.last_year.net, cur, { sign: true, whole: true }) : 'no data'}</dd>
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

