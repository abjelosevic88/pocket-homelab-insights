// Places, people and things across apps (plan stage 7, fuzzy links): what
// waits for the person, what is linked, what they kept apart.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { APP_ICON, appShort, canOpen } from '../lib/insights'
import { Icon } from '../components/icons'
import { announceChange, useOnChange } from '../components/Layout'
import { Empty, Loading, Tabs, useAsync, useToast } from '../pocket-ui/ui'
import { fmtDate } from '../lib/format'

type Group = { class: string; app: string; app_name: string; key: string; name: string; records: number; first?: string; last?: string; city?: string; country?: string; emails?: string; detail?: string; url?: string }
type Item = { pair: string; score: number; reason: string; sure: boolean; decision?: string; a: Group; b: Group }
type Entity = { id: string; name: string; apps: number; records: number; auto: number; decided: number; groups: Group[] }
type MatchClass = { class: 'place' | 'person' | 'thing'; available: boolean; why?: string; tier: string; mentions: number; pending: Item[]; linked: Item[]; rejected: Item[]; entities: Entity[] }

const CLASS: Record<string, { title: string; icon: string; one: string; many: string; hint: string }> = {
  place: { title: 'Places', icon: 'pin', one: 'place', many: 'places', hint: 'Pocket Places, payees in Money, calendar locations, trails, trips and photo spots' },
  person: { title: 'People', icon: 'users', one: 'person', many: 'people', hint: 'Contacts, who calendar events were with, mail senders and recipients, clients' },
  thing: { title: 'Things', icon: 'package', one: 'thing', many: 'things', hint: 'projects in Projects and Time, items in Inventory, vehicles in Garage' },
}

function Side({ g }: { g: Group }) {
  const when = g.first && g.last ? (g.first === g.last ? fmtDate(g.first) : `${fmtDate(g.first)} – ${fmtDate(g.last)}`) : ''
  const where = [g.city, g.country].filter(Boolean).join(', ')
  return (
    <div className="pair-side">
      <div className="muted small"><Icon name={APP_ICON[g.app] || 'layers'} size={12} /> In {appShort(g.app)}{g.detail ? ` · ${g.detail}` : ''}</div>
      <div><b>{g.name || g.key}</b></div>
      <div className="muted small">{g.records} {g.records === 1 ? 'record' : 'records'}{when ? ` · ${when}` : ''}{where ? ` · ${where}` : ''}{g.emails ? ` · ${g.emails.split(' ').length} address${g.emails.split(' ').length === 1 ? '' : 'es'}` : ''}</div>
      {g.url && canOpen(g.url) ? <a className="open-link" href={g.url} target="_blank" rel="noreferrer" title={`Open in ${g.app_name}`}>{appShort(g.app)}<Icon name="external" size={12} /></a> : <span className="open-link off">{appShort(g.app)}</span>}
    </div>
  )
}

function MatchCard({ it, onDone }: { it: Item; onDone: () => void }) {
  const { toast } = useToast()
  const [busy, setBusy] = useState(false)
  const decide = async (outcome: '' | 'same' | 'separate') => {
    setBusy(true)
    try {
      await api.put(`${V1}/matches`, { pair: it.pair, outcome })
      toast(outcome === 'same' ? 'Linked' : outcome === 'separate' ? 'Kept apart' : 'Back to the queue')
      announceChange(); onDone()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const state = it.decision === 'same' ? 'linked by you' : it.decision === 'separate' ? 'kept apart' : it.sure ? 'linked automatically' : ''
  return (
    <div className="card pair"><div className="card-body">
      <div className="pair-head"><span className="muted small">{it.reason} · {Math.round(it.score * 100)} %</span>{state && <span className={`badge ${it.decision === 'separate' ? 'accent' : ''}`}>{state}</span>}</div>
      <div className="pair-sides"><Side g={it.a} /><Side g={it.b} /></div>
      <div className="row wrap pair-actions">
        {!it.decision && !it.sure ? <>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('same')}><Icon name="link" size={14} />The same</button>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('separate')}><Icon name="x" size={14} />Different</button>
        </> : !it.decision && it.sure ? (
          <button type="button" className="btn ghost sm" disabled={busy} onClick={() => decide('separate')}><Icon name="x" size={14} />Not the same</button>
        ) : <button type="button" className="btn ghost sm" disabled={busy} onClick={() => decide('')}><Icon name="undo" size={14} />Undo</button>}
      </div>
    </div></div>
  )
}

function EntityRow({ e }: { e: Entity }) {
  return (
    <div className="ai-row">
      <div className="grow">
        <div><b>{e.name}</b> <span className="muted small">· {e.apps} apps · {e.records} records{e.decided ? ` · ${e.decided} confirmed by you` : ''}{e.auto ? ` · ${e.auto} linked automatically` : ''}</span></div>
        <div className="muted small">{e.groups.map((g, i) => (
          <span key={g.app + g.key}>{i > 0 && ' · '}{g.url && canOpen(g.url) ? <a href={g.url} target="_blank" rel="noreferrer">{appShort(g.app)}: {g.name}</a> : <>{appShort(g.app)}: {g.name}</>} ({g.records})</span>
        ))}</div>
      </div>
    </div>
  )
}

type Tab = 'pending' | 'linked' | 'rejected'

function ClassSection({ c, onDone }: { c: MatchClass; onDone: () => void }) {
  const [tab, setTab] = useState<Tab>('pending')
  const meta = CLASS[c.class]
  return (
    <section className="stack">
      <h3 className="group-h"><Icon name={meta.icon} size={15} /> {meta.title} <span className="muted small">· Tier {c.tier}{c.available ? ` · ${c.mentions} names in your apps` : ''}</span></h3>
      {!c.available ? (
        <div className="callout"><Icon name="info" size={15} /><span>{c.why}. Matched from {meta.hint}. <Link to="/sources">Linked apps</Link></span></div>
      ) : <>
        {c.entities.length > 0 && <div className="card"><div className="card-body stack tight">
          <div className="muted small">The same {meta.one} in more than one app: each is one {meta.one} in the views, and every record still opens on its own.</div>
          {c.entities.slice(0, 50).map(e => <EntityRow key={e.id} e={e} />)}
          {c.entities.length > 50 && <div className="muted small">and {c.entities.length - 50} more</div>}
        </div></div>}
        <Tabs<Tab> value={tab} onChange={setTab} tabs={[
          { id: 'pending', label: `To confirm (${c.pending.length})` },
          { id: 'linked', label: `Linked (${c.linked.length})` },
          { id: 'rejected', label: `Kept apart (${c.rejected.length})` },
        ]} />
        {(() => {
          const list = tab === 'pending' ? c.pending : tab === 'linked' ? c.linked : c.rejected
          if (list.length === 0) return <Empty title={tab === 'pending' ? 'Nothing to confirm' : 'None'} icon="check-circle">{tab === 'pending' ? `Two ${meta.many} from different apps with close names (or near each other) show up here. Until you decide, they are not linked.` : ''}</Empty>
          return <div className="stack">{list.slice(0, 100).map(it => <MatchCard key={it.pair} it={it} onDone={onDone} />)}{list.length > 100 && <p className="muted small">Showing the first 100 of {list.length}, the surest first.</p>}</div>
        })()}
      </>}
    </section>
  )
}

export default function Matches() {
  const { data, error, reload } = useAsync(() => api.get<{ classes: MatchClass[]; pending: number }>(`${V1}/matches`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Places, people and things</h2>
        <p className="muted">The same café in Places, Money and your calendar; the same person in Contacts, Mail and your events; the same project in Projects and Time. A shared id or e-mail address links them at once. Close names wait here for you: say whether they are the same. Your answers are kept and applied again on every rebuild.</p>
      </div></div>
      {data.classes.map(c => <ClassSection key={c.class} c={c} onDone={reload} />)}
    </div>
  )
}
