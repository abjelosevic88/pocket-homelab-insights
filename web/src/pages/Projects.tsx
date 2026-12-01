// Project economics (Pocket Time + Pocket Invoicing): what client work
// earns. Hours count each session once across both apps; an invoice's
// amount stays whole however many sessions were billed on it. Every total
// splits into confirmed, to review and left out, and every part opens its
// records. Shown only when the readiness check passes.
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { ProjectResponse, ProjectView, Rule, WorkLine, InvoiceLine } from '../lib/types'
import { asOf, canOpen, day, hours, money } from '../lib/insights'
import { todayISO, addDays } from '../lib/format'
import { Icon } from '../components/icons'
import { MonthBars } from '../components/MonthBars'
import { ReadinessCard, ReadinessNotes, TierBadge } from '../components/Readiness'
import { announceChange, useOnChange } from '../components/Layout'
import { WorkLink, WorkPairCard } from './PairCard'
import { Empty, Loading, Segmented, Tabs, useAsync, useToast } from '../pocket-ui/ui'

type Range = '12m' | 'year' | 'last' | 'all'
type Part = 'clients' | 'invoices' | 'sessions' | 'review' | 'reviewed' | 'left' | 'projects'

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

export default function Projects() {
  const [sp, setSp] = useSearchParams()
  const range = (sp.get('range') as Range) || '12m'
  const part = (sp.get('part') as Part) || 'clients'
  const set = (k: string, v: string) => { const n = new URLSearchParams(sp); n.set(k, v); setSp(n, { replace: true }) }
  const [from, to] = bounds(range)
  const { data, error, reload } = useAsync(() => api.get<ProjectResponse>(`${V1}/views/projects?from=${from}&to=${to}`), [from, to])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">Project economics <TierBadge tier={data.tier} /></h2>
          <p className="muted">From Pocket Invoicing and Pocket Time. A session in both apps counts once; an invoice’s amount stays whole however many sessions were billed on it.</p>
        </div>
        <Segmented size="sm" value={range} onChange={v => set('range', v)} options={[{ value: '12m', label: '12 months' }, { value: 'year', label: 'This year' }, { value: 'last', label: 'Last year' }, { value: 'all', label: 'All' }]} />
      </div>
      {!data.available || !data.view ? (
        <>
          <ReadinessCard r={data.readiness} />
          <Link to="/sources" className="btn"><Icon name="layers" size={15} />Linked apps</Link>
        </>
      ) : <View v={data.view} data={data} part={part} setPart={p => set('part', p)} reload={reload} />}
    </div>
  )
}

function View({ v, data, part, setPart, reload }: { v: ProjectView; data: ProjectResponse; part: Part; setPart: (p: Part) => void; reload: () => void }) {
  const cur = v.currency
  const stale = (data.sources || []).filter(s => s.stale)
  const done = () => { reload(); announceChange() }
  const leftCount = v.excluded.length + v.excluded_invoices.length
  return (
    <>
      <ReadinessNotes r={data.readiness} />
      {stale.length > 0 && <div className="callout warn"><Icon name="alert" size={15} /><span>{stale.map(s => `The last ${s.name} pull failed (${s.detail || 'see Linked apps'}); this shows the previous one, from ${asOf(s.as_of)}.`).join(' ')}</span></div>}
      <div className="parts">
        <button type="button" className={`part-card ${part === 'sessions' ? 'on' : ''}`} onClick={() => setPart('sessions')}>
          <span className="part-l">Hours worked</span>
          <span className="part-v tnum">{hours(v.minutes, true)}</span>
          <span className="part-s">{v.lines.length} sessions, each counted once</span>
        </button>
        <button type="button" className={`part-card unresolved ${part === 'review' ? 'on' : ''}`} onClick={() => setPart('review')}>
          <span className="part-l">To review</span>
          <span className="part-v tnum">{hours(v.unresolved_minutes, true)}</span>
          <span className="part-s">{v.pending.length ? `${v.pending.length} possible ${v.pending.length === 1 ? 'duplicate' : 'duplicates'}, not in the hours` : 'nothing waiting'}</span>
        </button>
        <button type="button" className={`part-card leftout ${part === 'left' ? 'on' : ''}`} onClick={() => setPart('left')}>
          <span className="part-l">Left out</span>
          <span className="part-v tnum">{leftCount}</span>
          <span className="part-s">{leftCount ? 'running, drafts, cancelled, no rate' : 'nothing left out'}</span>
        </button>
      </div>
      <div className="kpis">
        <button type="button" className="kpi linkish-block" onClick={() => setPart('invoices')}><span className="kpi-l">Invoiced, before tax</span><span className="kpi-v tnum">{money(v.invoiced, cur, { whole: true })}</span><span className="kpi-s">{v.invoices.length} invoices · {money(v.gross, cur, { whole: true })} with tax</span></button>
        <div className="kpi"><span className="kpi-l">Paid</span><span className="kpi-v tnum">{money(v.paid, cur, { whole: true })}</span><span className="kpi-s">{v.outstanding > 0 ? `${money(v.outstanding, cur, { whole: true })} still open` : 'nothing open'}</span></div>
        <div className="kpi"><span className="kpi-l">Effective hourly rate</span><span className="kpi-v tnum">{v.rate_minutes ? `${money(v.rate, cur)}/h` : '—'}</span><span className="kpi-s">{v.rate_minutes ? `${money(v.rate_invoiced, cur, { whole: true })} over ${hours(v.rate_minutes, true)} billed` : 'no invoice has sessions on it'}</span></div>
        <div className="kpi"><span className="kpi-l">Billable, not invoiced</span><span className="kpi-v tnum">{hours(v.unbilled_minutes, true)}</span><span className="kpi-s">{hours(v.billed_minutes, true)} billed so far</span></div>
      </div>

      {v.months.length > 0 && (
        <div className="two-col">
          <div className="card"><div className="card-head"><h3>Hours by month</h3></div><div className="card-body">
            <MonthBars months={v.months.map(m => ({ month: m.month, confirmed: m.minutes, unresolved: m.unresolved }))} currency={cur} height={170} label="Hours by month" fmt={n => hours(n)} fmtShort={n => hours(n, true)} words={['worked', 'to review']} />
          </div></div>
          <div className="card"><div className="card-head"><h3>Invoiced by month</h3></div><div className="card-body">
            <MonthBars months={v.months.map(m => ({ month: m.month, confirmed: m.invoiced, unresolved: 0 }))} currency={cur} height={170} label="Invoiced by month" words={['invoiced', '']} />
          </div></div>
        </div>
      )}

      <Tabs<Part> value={part} onChange={setPart} tabs={[
        { id: 'clients', label: `Clients (${v.clients.length})` },
        { id: 'invoices', label: `Invoices (${v.invoices.length})` },
        { id: 'sessions', label: `Sessions (${v.lines.length})` },
        { id: 'review', label: `To review (${v.pending.length})` },
        { id: 'reviewed', label: `Reviewed (${v.decided.length})` },
        { id: 'left', label: `Left out (${leftCount})` },
        { id: 'projects', label: `Time projects (${v.projects.length})` },
      ]} />
      {part === 'clients' && <Clients v={v} />}
      {part === 'invoices' && (v.invoices.length ? <Invoices list={v.invoices} cur={cur} /> : <Empty title="No invoices in this period" icon="receipt" />)}
      {part === 'sessions' && (v.lines.length ? <ul className="list">{v.lines.map(l => <SessionRow key={l.key} l={l} />)}</ul> : <Empty title="No sessions in this period" icon="clock" />)}
      {part === 'review' && (v.pending.length ? <div className="stack">{v.pending.map(p => <WorkPairCard key={p.key} p={p} onDone={done} />)}</div> : <Empty title="Nothing to review" icon="check-circle">Every Pocket Time entry is either the same session as an Invoicing entry (they share an id) or clearly separate.</Empty>)}
      {part === 'reviewed' && (v.decided.length ? <div className="stack">{v.decided.map(p => <WorkPairCard key={p.key} p={p} onDone={done} />)}</div> : <Empty title="Nothing reviewed yet" icon="review" />)}
      {part === 'left' && (leftCount ? <div className="stack">
        {v.excluded.length > 0 && <ul className="list">{v.excluded.map(l => <SessionRow key={l.key} l={l} />)}</ul>}
        {v.excluded_invoices.length > 0 && <Invoices list={v.excluded_invoices} cur={cur} left />}
      </div> : <Empty title="Nothing left out" icon="check-circle" />)}
      {part === 'projects' && <TimeProjects v={v} clients={data.all_clients || []} onDone={done} />}
      {v.other_minutes > 0 && <p className="muted small">Not counted as client work: {hours(v.other_minutes)} in {v.other_sessions} Pocket Time sessions with no client and not billable (practice, admin, personal projects).</p>}

      <Counting v={v} rules={data.rules} />
    </>
  )
}

function Clients({ v }: { v: ProjectView }) {
  const cur = v.currency
  if (!v.clients.length) return <Empty title="No client work in this period" icon="users" />
  return (
    <div className="card"><div className="table-wrap">
      <table className="table econ compact">
        <thead><tr><th>Client</th><th className="num">Hours</th><th className="num">Billed</th><th className="num">Not invoiced</th><th className="num">Invoiced</th><th className="num">Paid</th><th className="num">Rate</th></tr></thead>
        <tbody>{v.clients.map(c => (
          <tr key={c.key}>
            <td className="wrap">
              {canOpen(c.url) ? <a href={c.url} target="_blank" rel="noreferrer">{c.name}</a> : c.name}
              {c.projects.length > 0 && <div className="client-projects">{c.projects.slice(0, 4).map(p => `${p.name} ${hours(p.minutes, true)}`).join(' · ')}</div>}
            </td>
            <td className="num">{hours(c.minutes, true)}</td>
            <td className="num">{hours(c.billed_minutes, true)}</td>
            <td className="num">{c.unbilled_minutes ? hours(c.unbilled_minutes, true) : '—'}</td>
            <td className="num">{c.invoiced ? money(c.invoiced, cur, { whole: true }) : '—'}<div className="muted small">{c.invoices ? `${c.invoices} inv.` : ''}</div></td>
            <td className="num">{c.paid ? money(c.paid, cur, { whole: true }) : '—'}</td>
            <td className="num" title={c.rate_minutes ? `over ${hours(c.rate_minutes)} billed on its invoices` : 'no sessions billed on its invoices'}>{c.rate ? `${money(c.rate, cur, { whole: true })}/h` : '—'}</td>
          </tr>
        ))}</tbody>
      </table>
    </div></div>
  )
}

function Invoices({ list, cur, left }: { list: InvoiceLine[]; cur: string; left?: boolean }) {
  return (
    <div className="card"><div className="table-wrap">
      <table className="table econ compact">
        <thead><tr><th>Invoice</th><th>Client</th><th className="num">Before tax</th><th className="num">Paid</th><th className="num">Sessions</th><th className="num">Rate</th></tr></thead>
        <tbody>{list.map(i => (
          <tr key={i.key}>
            <td>{canOpen(i.url) ? <a href={i.url} target="_blank" rel="noreferrer">{i.number}</a> : i.number}<div className="muted small">{day(i.date)} · {i.status}{i.note ? ` · ${i.note}` : ''}</div></td>
            <td className="wrap">{i.client}</td>
            <td className="num">{left ? (i.original || money(i.net, cur)) : money(i.net, cur)}{!left && i.original && <div className="muted small">{i.original}</div>}</td>
            <td className="num">{i.paid ? money(i.paid, cur) : '—'}</td>
            <td className="num">{i.sessions ? `${i.sessions} · ${hours(i.minutes, true)}` : '—'}</td>
            <td className="num">{i.rate ? `${money(i.rate, cur)}/h` : '—'}</td>
          </tr>
        ))}</tbody>
      </table>
    </div></div>
  )
}

function SessionRow({ l }: { l: WorkLine }) {
  return (
    <li>
      <div className="list-row cost-row">
        <div className="cost-date muted small tnum">{day(l.date)}</div>
        <div className="grow">
          <div className="cost-title">{l.title}</div>
          <div className="muted small">{[l.client, l.project].filter(Boolean).join(' · ') || l.detail}{l.billed ? ` · billed on ${l.billed}` : ''}{l.note ? ` · ${l.note}` : ''}</div>
          <div className="cost-links"><WorkLink l={l} />{(l.with || []).map(w => <WorkLink key={w.key} l={w} />)}</div>
        </div>
        <div className="cost-amt tnum">{hours(l.minutes)}</div>
      </div>
    </li>
  )
}

/** Which Invoicing client each Pocket Time project is for: the person's choice, kept and applied on every rebuild. */
function TimeProjects({ v, clients, onDone }: { v: ProjectView; clients: { record_id: string; name: string; archived: boolean }[]; onDone: () => void }) {
  const { toast } = useToast()
  const [busy, setBusy] = useState('')
  if (!v.projects.length) return <Empty title="No Pocket Time projects" icon="clock">Link Pocket Time to count the sessions you track there.</Empty>
  const choose = async (projectId: number, value: string) => {
    const client = value === '' ? -1 : value === 'none' ? 0 : Number(value.replace('client:', ''))
    setBusy(String(projectId))
    try { await api.put(`${V1}/views/projects/clients`, { project_id: projectId, client_id: client }); toast('Saved'); onDone() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy('') }
  }
  const nameOf = (id: string) => clients.find(c => c.record_id === id)?.name || id
  return (
    <div className="card"><div className="card-body stack">
      <p className="muted small">Pocket Time keeps a client’s name, not the client itself. Say which Invoicing client a project is for, and its sessions that are only in Time count for that client. A suggestion is never used until you choose it.</p>
      <div className="proj-map">
        {v.projects.map(p => (
          <div key={p.record_id} style={{ display: 'contents' }}>
            <div>
              <div>{p.name}{p.archived ? <span className="muted small"> · archived</span> : null}</div>
              <div className="muted small">{p.time_client ? `Client in Time: ${p.time_client} · ` : ''}{p.sessions ? `${hours(p.minutes, true)} only in Time in this period` : 'no Time-only sessions in this period'}
                {!p.chosen && p.suggested && <> · <button type="button" className="linkish" disabled={!!busy} onClick={() => choose(p.project_id, p.suggested)}>use {nameOf(p.suggested)}</button> ({p.suggested_why})</>}
              </div>
            </div>
            <select value={p.chosen} disabled={busy === String(p.project_id)} onChange={e => choose(p.project_id, e.target.value)} aria-label={`Client for ${p.name}`}>
              <option value="">Not chosen</option>
              <option value="none">Not client work</option>
              {clients.filter(c => !c.archived || c.record_id === p.chosen).map(c => <option key={c.record_id} value={c.record_id}>{c.name}</option>)}
            </select>
          </div>
        ))}
      </div>
    </div></div>
  )
}

function Counting({ v, rules }: { v: ProjectView; rules: Rule[] }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="card"><div className="card-body">
      <button type="button" className="linkish" onClick={() => setOpen(!open)}><Icon name={open ? 'chevron-down' : 'chevron-right'} size={14} />How this is counted</button>
      {open && <div className="recap mt">
        <p>Here: {v.parts.in_both} sessions are in both apps and count once, {v.parts.invoicing_only} are only in Invoicing, {v.parts.time_only} only in Pocket Time{v.parts.same_by_review ? `, and ${v.parts.same_by_review} more counted once because you said so` : ''}. Amounts are in {v.currency}, Invoicing’s base currency.</p>
        {rules.map(r => (
          <div key={r.id} className="mt">
            <p><b>{r.name}.</b> {r.grain}</p>
            <p className="muted small"><b>Date:</b> {r.date} <b>Currency:</b> {r.currency} <b>Joins:</b> {r.joins} <b>Traced by:</b> {r.trace}</p>
            <p className="muted small"><b>Confirmed:</b> {r.confirmed} <b>To review:</b> {r.unresolved} <b>Left out:</b> {r.left_out}</p>
          </div>
        ))}
      </div>}
    </div></div>
  )
}
