// The confirm queue: possible duplicates across every date, one decision each.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { Blocked, Pair, SpendPair, WorkPair } from '../lib/types'
import { Icon } from '../components/icons'
import { announceChange, useOnChange } from '../components/Layout'
import { Empty, Loading, useAsync } from '../pocket-ui/ui'
import { MoneyPairCard, PairCardExport as PairCard, WorkPairCard } from './PairCard'

export default function Review() {
  const { data, error, reload } = useAsync(() => api.get<{ available: boolean; blocked?: Blocked[]; currency: string; pending: Pair[]; decided: Pair[]; work?: { available: boolean; pending: WorkPair[]; decided: WorkPair[] }; money?: { available: boolean; currency?: string; pending: SpendPair[]; decided: SpendPair[] } }>(`${V1}/queue`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const done = () => { reload(); announceChange() }
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Review</h2>
        <p className="muted">Two records that look the same (same day, same amount or length) but share no id could be one thing or two. Until you decide, they are shown beside the totals, never in them.</p>
      </div></div>
      <h3 className="group-h">Car costs: Garage and Money</h3>
      {!data.available ? (
        <div className="callout"><Icon name="lock" size={15} /><span>Not shown: {(data.blocked || []).map(b => `${b.name}: ${b.why}`).join('; ')}. <Link to="/sources">Linked apps</Link></span></div>
      ) : data.pending.length === 0 ? (
        <Empty title="Nothing to review" icon="check-circle">New possible duplicates show up here after a pull.</Empty>
      ) : (
        <div className="stack">{data.pending.map(p => <PairCard key={p.key} p={p} cur={data.currency} onDone={done} />)}</div>
      )}
      <h3 className="group-h">Work sessions: Pocket Time and Invoicing</h3>
      {!data.work?.available ? (
        <div className="callout"><Icon name="lock" size={15} /><span>Not shown: Pocket Invoicing is not linked and readable. <Link to="/projects">Project economics</Link></span></div>
      ) : data.work.pending.length === 0 ? (
        <Empty title="Nothing to review" icon="check-circle">A Time entry and an Invoicing entry on the same day with the same length, and no shared id, show up here.</Empty>
      ) : (
        <div className="stack">{data.work.pending.map(p => <WorkPairCard key={p.key} p={p} onDone={done} />)}</div>
      )}
      <h3 className="group-h">Money: the same transaction twice?</h3>
      {!data.money?.available ? (
        <div className="callout"><Icon name="lock" size={15} /><span>Not shown: Pocket Money is not linked and readable. <Link to="/sources">Linked apps</Link></span></div>
      ) : data.money.pending.length === 0 ? (
        <Empty title="Nothing to review" icon="check-circle">Two Money transactions of the same kind, day, amount and payee, with no shared id, show up here. Until you decide, the second is beside the cash-flow and spending totals, not in them.</Empty>
      ) : (
        <div className="stack">{data.money.pending.map(p => <MoneyPairCard key={p.key} p={p} cur={data.money?.currency || 'EUR'} onDone={done} />)}</div>
      )}
      {(data.decided.length > 0 || (data.work?.decided.length || 0) > 0 || (data.money?.decided.length || 0) > 0) && (
        <section className="stack">
          <h3 className="group-h">Reviewed</h3>
          {data.available && data.decided.map(p => <PairCard key={p.key} p={p} cur={data.currency} onDone={done} />)}
          {data.work?.available && data.work.decided.map(p => <WorkPairCard key={p.key} p={p} onDone={done} />)}
          {data.money?.available && data.money.decided.map(p => <MoneyPairCard key={p.key} p={p} cur={data.money?.currency || 'EUR'} onDone={done} />)}
        </section>
      )}
    </div>
  )
}
