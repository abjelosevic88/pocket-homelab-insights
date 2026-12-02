// How long the money lasts (plan 9.2): the runway analysis's weekly history,
// framed like every analysis, with a simulator on top: the person enters
// today's balance and what might change, and their real past weeks are
// replayed many times. A simulation of past weeks, not a prediction.
import { useState } from 'react'
import { api, V1 } from '../lib/api'
import { money, moneyShort } from '../lib/insights'
import { fmtDate } from '../lib/format'
import type { WideResponse } from '../lib/wide'
import { AnalysisBody } from './Analysis'
import { LineChart } from '../components/Chart'
import { Icon } from '../components/icons'
import { useOnChange } from '../components/Layout'
import { Empty, Loading, errMsg, useAsync } from '../pocket-ui/ui'

interface RunwayMonth { month: number; p10: number; p50: number; p90: number }
interface Simulation {
  ok: boolean; reason?: string; from?: string; to?: string; weeks: number; block_weeks: number
  balance: number; extra_monthly: number; income_change: number; runs: number; seed: number
  months: RunwayMonth[]; below_zero: number; below_zero_runs: number; first_below_month: number; median_week: number
}
interface SimResponse { available: boolean; reason?: string; currency: string; simulation?: Simulation }

export default function Runway() {
  const { data, error, reload } = useAsync(() => api.get<WideResponse>(`${V1}/analyses/runway`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return <AnalysisBody data={data} reload={reload}><Simulator currency={data.currency} /></AnalysisBody>
}

/** "1234.5" or "1234,50" → minor units; null when it is not a number. */
function toMinor(s: string): number | null {
  const t = s.trim().replace(/\s/g, '').replace(',', '.')
  if (!t) return null
  const n = Number(t)
  return Number.isFinite(n) ? Math.round(n * 100) : null
}

function Simulator({ currency }: { currency: string }) {
  const [balance, setBalance] = useState('')
  const [extra, setExtra] = useState('')
  const [income, setIncome] = useState('')
  const [months, setMonths] = useState(12)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [res, setRes] = useState<SimResponse | null>(null)

  const run = async (e?: React.FormEvent) => {
    e?.preventDefault()
    const b = toMinor(balance)
    if (b === null) { setErr('Enter your balance today: Money does not know it.'); return }
    const x = toMinor(extra) ?? 0
    const pct = income.trim() ? Number(income.replace(',', '.')) : 0
    if (!Number.isFinite(pct)) { setErr('Income change: a percent, like 10 or -20.'); return }
    setBusy(true); setErr('')
    try {
      const q = new URLSearchParams({ balance: String(b), extra_monthly: String(x), income_change: String(pct), months: String(months), runs: '2000' })
      setRes(await api.get<SimResponse>(`${V1}/analyses/runway/simulate?${q}`))
    } catch (e2) { setErr(errMsg(e2)) } finally { setBusy(false) }
  }

  const sim = res?.simulation
  const cur = res?.currency || currency
  const last = sim?.months[sim.months.length - 1]
  return (
    <div className="card"><div className="card-head"><h3>Try it: replay your past weeks</h3></div><div className="card-body stack">
      <form className="stack" onSubmit={run}>
        <div className="kpis">
          <label className="field"><span className="label">Balance today ({currency})</span>
            <input inputMode="decimal" value={balance} onChange={e => setBalance(e.target.value)} placeholder="e.g. 2500" aria-label="Balance today" />
            <span className="help">All your accounts together; Money's export has no balances.</span></label>
          <label className="field"><span className="label">Each month, more (+) or less (−)</span>
            <input inputMode="decimal" value={extra} onChange={e => setExtra(e.target.value)} placeholder="e.g. -300" aria-label="Monthly change" />
            <span className="help">A new rent, a subscription you stop, a raise.</span></label>
          <label className="field"><span className="label">Income up or down (%)</span>
            <input inputMode="decimal" value={income} onChange={e => setIncome(e.target.value)} placeholder="e.g. -20" aria-label="Income change in percent" />
            <span className="help">Applied to every replayed week's income.</span></label>
          <label className="field"><span className="label">Months ahead</span>
            <select className="input" value={months} onChange={e => setMonths(Number(e.target.value))} aria-label="Months ahead">
              {[3, 6, 12, 24].map(m => <option key={m} value={m}>{m}</option>)}
            </select></label>
        </div>
        <div className="form-actions"><button className="btn primary" type="submit" disabled={busy}>{busy ? 'Replaying…' : 'Replay'}</button></div>
      </form>
      {err && <div className="callout danger"><Icon name="alert" size={15} /><span>{err}</span></div>}
      {res && !res.available && <Empty title="Not enough weeks yet" icon="hourglass">{res.reason}</Empty>}
      {sim && sim.ok && last && <>
        <div className="kpis">
          <div className="kpi"><span className="kpi-l">Runs below zero</span><span className="kpi-v tnum">{Math.round(sim.below_zero * 100)} %</span></div>
          <div className="kpi"><span className="kpi-l">Middle case, month {last.month}</span><span className="kpi-v tnum">{money(last.p50, cur, { whole: true })}</span></div>
          <div className="kpi" title="1 run in 10 ended lower"><span className="kpi-l">Bad case (1 in 10)</span><span className="kpi-v tnum">{money(last.p10, cur, { whole: true })}</span></div>
          <div className="kpi" title="1 run in 10 ended higher"><span className="kpi-l">Good case (1 in 10)</span><span className="kpi-v tnum">{money(last.p90, cur, { whole: true })}</span></div>
        </div>
        <p className="muted small">
          {sim.below_zero_runs > 0
            ? `In ${sim.below_zero_runs.toLocaleString()} of ${sim.runs.toLocaleString()} runs your balance dropped below zero at some point, usually in month ${sim.first_below_month}.`
            : `In none of the ${sim.runs.toLocaleString()} runs did your balance drop below zero.`}
          {' '}A typical week leaves {money(sim.median_week, cur, { sign: true })}.
        </p>
        <LineChart points={[{ x: 'Today', y: sim.balance, y2: sim.balance }, ...sim.months.map(m => ({ x: `Month ${m.month}`, y: m.p50, y2: m.p10 }))]}
          format={v => moneyShort(v, cur)} xFormat={x => x} goal={0} goalLabel="zero" height={200} />
        <p className="muted small">The solid line is the middle run; the second line the bad case (1 run in 10 ended lower). The table has the good case too.</p>
        <div className="table-wrap"><table className="table compact">
          <thead><tr><th>Month</th><th className="num">Bad (1 in 10)</th><th className="num">Middle</th><th className="num">Good (1 in 10)</th></tr></thead>
          <tbody>{sim.months.map(m => (
            <tr key={m.month}><td>{m.month}</td>
              <td className={`num ${m.p10 < 0 ? 'neg' : ''}`}>{money(m.p10, cur, { whole: true })}</td>
              <td className="num"><b>{money(m.p50, cur, { whole: true })}</b></td>
              <td className="num">{money(m.p90, cur, { whole: true })}</td></tr>
          ))}</tbody>
        </table></div>
        <div className="callout"><Icon name="info" size={15} /><span>
          A simulation of your past weeks, not a prediction. It replayed {sim.weeks} whole weeks ({sim.from ? fmtDate(sim.from) : ''} to {sim.to ? fmtDate(sim.to) : ''}), {sim.block_weeks} weeks in a row at a time, {sim.runs.toLocaleString()} times. Seed {sim.seed}: the same inputs give the same result.
        </span></div>
      </>}
    </div></div>
  )
}
