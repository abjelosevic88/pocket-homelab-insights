// The approved aggregate view: what an AI connection was told at Tier B
// (whole finished months, fixed groups, small groups left out), worked out
// again now. Answers that use Tier B data link here, never to the records.
import { Link, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { hours, money } from '../lib/insights'
import { Icon } from '../components/icons'
import { TierBadge } from '../components/Readiness'
import { Card, Loading, Segmented, useAsync } from '../pocket-ui/ui'

type Part = { amount: number; paid?: number; minutes?: number; count: number }
type Totals = { confirmed: Part; unresolved: Part; left_out: Part }
type ViewData = {
  measure: { id: string; name: string; doc: string; view: string; values: string[] }
  available: boolean; why?: string; tier?: string; currency?: string; min_group?: number; groups?: string[]
  result?: { range: { from: string; to: string; text: string }; total: Totals; groups?: ({ key: string } & Totals)[]; suppressed?: string; group?: string }
}

export default function AIView() {
  const [sp, setSp] = useSearchParams()
  const q = sp.toString()
  const { data, error } = useAsync(() => api.get<ViewData>(`${V1}/ai/view?${q}`), [q])
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const m = data.measure
  const value = (p: Part) => {
    const out: string[] = []
    if (m.values.includes('amount')) out.push(money(p.amount, data.currency || 'EUR'))
    if (m.values.includes('paid') && p.paid !== undefined) out.push(`paid ${money(p.paid, data.currency || 'EUR')}`)
    if (m.values.includes('minutes') && p.minutes !== undefined) out.push(hours(p.minutes, true))
    out.push(`${p.count.toLocaleString()} ${p.count === 1 ? 'record' : 'records'}`)
    return out.join(' · ')
  }
  const setGroup = (g: string) => { const n = new URLSearchParams(sp); if (g) n.set('group', g); else n.delete('group'); setSp(n, { replace: true }) }
  const r = data.result
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="sparkles" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">{m.name} {data.tier && <TierBadge tier={data.tier} />}</h2>
          <p className="muted">The approved totals an AI connection is given: whole finished months, fixed groups, and only groups of at least {data.min_group} records{m.id !== 'car_cost' && m.id !== 'events' ? ' and people' : ''}. Worked out again now. <Link to="/ai">Pocket AI</Link> · <Link to={m.view}>The full view, with its records</Link></p>
        </div>
        {data.groups && <Segmented size="sm" value={sp.get('group') || ''} onChange={setGroup} options={[{ value: '', label: 'Total' }, ...data.groups.map(g => ({ value: g, label: g.charAt(0).toUpperCase() + g.slice(1) }))]} />}
      </div>
      {!data.available || !r ? <div className="callout"><Icon name="lock" size={15} /><span>{data.why || 'Not available.'}</span></div> : <>
        <Card title={r.range.text} sub={m.doc}>
          <div className="ai-parts">
            <div><div className="muted small">Counted</div><div className="big">{value(r.total.confirmed)}</div></div>
            <div><div className="muted small">To review (not added in)</div><div>{value(r.total.unresolved)}</div></div>
            <div><div className="muted small">Left out</div><div>{value(r.total.left_out)}</div></div>
          </div>
          {r.suppressed && <p className="muted small mt"><Icon name="eye-off" size={13} /> {r.suppressed}</p>}
        </Card>
        {r.groups && r.groups.length > 0 && <Card title={`By ${r.group}`} flush>
          <table className="table compact"><thead><tr><th>{r.group}</th><th className="num">Counted</th><th className="num">To review</th></tr></thead><tbody>
            {r.groups.map(g => <tr key={g.key}><td>{g.key}</td><td className="num">{value(g.confirmed)}</td><td className="num muted">{g.unresolved.count ? value(g.unresolved) : '—'}</td></tr>)}
          </tbody></table>
        </Card>}
      </>}
    </div>
  )
}
