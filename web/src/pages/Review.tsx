// The confirm queue: possible duplicates across every date, one decision each.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { Blocked, Pair } from '../lib/types'
import { Icon } from '../components/icons'
import { announceChange, useOnChange } from '../components/Layout'
import { Empty, Loading, useAsync } from '../pocket-ui/ui'
import { PairCardExport as PairCard } from './PairCard'

export default function Review() {
  const { data, error, reload } = useAsync(() => api.get<{ available: boolean; blocked?: Blocked[]; currency: string; pending: Pair[]; decided: Pair[] }>(`${V1}/queue`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const done = () => { reload(); announceChange() }
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Review</h2>
        <p className="muted">A Money payment on the same day and with the same amount as a Garage record, but not linked to it, could be the same payment or a second one. Until you decide, it is shown beside the total, never in it.</p>
      </div></div>
      {!data.available ? (
        <div className="callout"><Icon name="lock" size={15} /><span>Not shown: {(data.blocked || []).map(b => `${b.name}: ${b.why}`).join('; ')}. <Link to="/sources">Linked apps</Link></span></div>
      ) : data.pending.length === 0 ? (
        <Empty title="Nothing to review" icon="check-circle">New possible duplicates show up here after a pull.</Empty>
      ) : (
        <div className="stack">{data.pending.map(p => <PairCard key={p.key} p={p} cur={data.currency} onDone={done} />)}</div>
      )}
      {data.available && data.decided.length > 0 && (
        <section className="stack">
          <h3 className="group-h">Reviewed</h3>
          {data.decided.map(p => <PairCard key={p.key} p={p} cur={data.currency} onDone={done} />)}
        </section>
      )}
    </div>
  )
}
