// The confirm queue: possible duplicates across every date, one decision each.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { Blocked, Pair, SpendPair, WorkPair } from '../lib/types'
import { Icon } from '../components/icons'
import { announceChange, useOnChange } from '../components/Layout'
import { Empty, Loading, useAsync, useToast } from '../pocket-ui/ui'
import { MoneyPairCard, PairCardExport as PairCard, WorkPairCard } from './PairCard'
import { canOpen, hours, money } from '../lib/insights'
import { fmtDate } from '../lib/format'

type CleanItem = { kind: 'car' | 'money' | 'work' | 'project_client' | 'match'; key: string; date?: string; title: string; detail: string; amount?: number; currency?: string; minutes?: number; stake: string; urls?: string[]; project_id?: number; client_id?: number; client?: string }
type FieldTip = { id: string; app: string; app_name: string; field: string; text: string; missing: number; of: number; share: number; helps: string; url?: string }
type Quality = { cleanup: CleanItem[]; waiting: number; resolved: number; field: FieldTip | null; also: FieldTip[] }

const REVIEW_URL: Record<string, string> = { car: '/views/car-costs/review', money: '/views/spending/review', work: '/views/projects/review', match: '/matches' }
const KIND: Record<string, string> = { car: 'Car cost', money: 'Money', work: 'Work session', project_client: 'Project', match: 'Across apps' }

/** The data quality loop: this week's cleanup and the one field worth logging. */
export function QualityPanel({ onDone }: { onDone?: () => void }) {
  const { toast } = useToast()
  const { data, reload } = useAsync(() => api.get<Quality>(`${V1}/quality`), [])
  useOnChange(reload)
  if (!data) return null
  const decide = async (it: CleanItem, outcome: 'same' | 'separate' | 'yes' | 'no') => {
    try {
      if (it.kind === 'project_client') await api.put(`${V1}/views/projects/clients`, { project_id: it.project_id, client_id: outcome === 'yes' ? it.client_id : 0 })
      else await api.put(`${V1}${REVIEW_URL[it.kind]}`, { pair: it.key, outcome })
      announceChange(); onDone?.()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  return (
    <div className="stack">
      <div className="card"><div className="card-body stack">
        <div className="row">
          <Icon name="check-circle" size={17} />
          <h3 className="grow">This week's cleanup</h3>
          <span className="muted small">{data.waiting} waiting{data.resolved ? ` · ${data.resolved} reviewed in the last 7 days` : ''}</span>
        </div>
        {data.cleanup.length === 0 ? <p className="muted small">Nothing waits for a decision. New possible duplicates and suggestions show up here after a pull.</p> : <>
          <p className="muted small">Of everything waiting, the {data.cleanup.length} that move your totals most, a few of each kind. Each decision is kept and applied again on every rebuild.</p>
          <div className="stack tight">{data.cleanup.map(it => (
            <div key={it.kind + it.key} className="ai-row">
              <div className="grow">
                <div><span className="muted small">{KIND[it.kind]}{it.date ? ' · ' + fmtDate(it.date) : ''}</span> <b>{it.title}</b> {it.amount ? <span className="tnum">{money(it.amount, it.currency || 'EUR')}</span> : it.minutes ? <span className="tnum">{hours(it.minutes)}</span> : null}</div>
                <div className="muted small">{it.detail} · {it.stake}{(it.urls || []).filter(canOpen).map((u, i) => <span key={u}> · <a href={u} target="_blank" rel="noopener noreferrer">record {i + 1}</a></span>)}</div>
              </div>
              {it.kind === 'project_client' ? <>
                <button type="button" className="btn sm primary" onClick={() => decide(it, 'yes')}>Yes, {it.client || 'that client'}</button>
                <button type="button" className="btn sm ghost" onClick={() => decide(it, 'no')}>Not client work</button>
              </> : <>
                <button type="button" className="btn sm" onClick={() => decide(it, 'same')}>Same</button>
                <button type="button" className="btn sm" onClick={() => decide(it, 'separate')}>Separate</button>
              </>}
            </div>
          ))}</div>
        </>}
      </div></div>
      {data.field && <div className="callout info"><Icon name="edit" size={15} /><span className="grow"><b>One field worth logging:</b> {data.field.text}{data.field.url && canOpen(data.field.url) ? <> <a href={data.field.url} target="_blank" rel="noopener noreferrer">Open {data.field.app_name}</a></> : null}
        {data.also.length > 0 && <span className="muted small"><br />Next: {data.also.map(a => `${a.field} in ${a.app_name.replace('Pocket ', '')} (${Math.round(a.share * 100)} %)`).join(' · ')}</span>}</span></div>}
    </div>
  )
}

export default function Review() {
  const { data, error, reload } = useAsync(() => api.get<{ available: boolean; blocked?: Blocked[]; currency: string; pending: Pair[]; decided: Pair[]; work?: { available: boolean; pending: WorkPair[]; decided: WorkPair[] }; money?: { available: boolean; currency?: string; pending: SpendPair[]; decided: SpendPair[] } }>(`${V1}/queue`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const done = () => { reload(); announceChange() }
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">To check</h2>
        <p className="muted">These look like the same thing entered twice: same day, same amount (or the same length of work), but not linked. Say whether each is one thing or two. Until you do, the second one is shown beside the totals, never added in.</p>
      </div></div>
      <QualityPanel onDone={reload} />
      <div className="callout info"><Icon name="users" size={15} /><span className="grow">The same place, person or thing in two apps (a café in Places and Money, a person in Contacts and Mail) is confirmed under <Link to="/matches">Places, people and things</Link>.</span></div>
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
