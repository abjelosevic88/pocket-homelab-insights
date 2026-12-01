// One possible duplicate (a Garage record and an unlinked Money payment) with
// its two answers, and the link that opens a record in its own app.
import { useState } from 'react'
import { api, V1 } from '../lib/api'
import type { Line, Pair, SpendPair, WorkLine, WorkPair } from '../lib/types'
import { canOpen, day, hours, money } from '../lib/insights'
import { Icon } from '../components/icons'
import { useToast } from '../pocket-ui/ui'

export function OpenLink({ l }: { l: Line }) {
  const app = l.app === 'garage' ? 'Garage' : 'Money'
  if (!canOpen(l.url)) return <span className="open-link off" title="Demo data has no original to open">{app}</span>
  return <a className="open-link" href={l.url} target="_blank" rel="noreferrer" title={`Open in Pocket ${app}`}>{app}<Icon name="external" size={12} /></a>
}

export function PairCardExport({ p, cur, onDone }: { p: Pair; cur: string; onDone: () => void }) {
  const { toast } = useToast()
  const [busy, setBusy] = useState(false)
  const decide = async (outcome: '' | 'same' | 'separate') => {
    setBusy(true)
    try { await api.put(`${V1}/views/car-costs/review`, { pair: p.key, outcome }); toast(outcome === 'same' ? 'Counted once' : outcome === 'separate' ? 'Counted as two costs' : 'Back to review'); onDone() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="card pair"><div className="card-body">
      <div className="pair-head"><span className="tnum"><b>{money(p.amount, cur)}</b> on {day(p.money.date)}</span>{p.outcome && <span className={`badge ${p.outcome === 'same' ? '' : 'accent'}`}>{p.outcome === 'same' ? 'same cost' : 'two costs'}</span>}</div>
      <div className="pair-sides">
        <div className="pair-side"><div className="muted small">In Garage</div><div>{p.garage.title}</div><div className="muted small">{p.garage.vehicle}</div><OpenLink l={p.garage} /></div>
        <div className="pair-side"><div className="muted small">In Money, not linked to it</div><div>{p.money.title}</div><div className="muted small">{p.money.detail.replace(/^Money · /, '')}</div><OpenLink l={p.money} /></div>
      </div>
      <div className="row wrap pair-actions">
        {p.outcome === '' ? <>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('same')}><Icon name="link" size={14} />Same payment, count once</button>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('separate')}><Icon name="plus" size={14} />Two separate costs</button>
        </> : <button type="button" className="btn ghost sm" disabled={busy} onClick={() => decide('')}><Icon name="undo" size={14} />Undo</button>}
      </div>
    </div></div>
  )
}


/** Opens a Time or Invoicing record in its app. */
export function WorkLink({ l }: { l: WorkLine }) {
  const app = l.app === 'time' ? 'Time' : 'Invoicing'
  if (!canOpen(l.url)) return <span className="open-link off" title="Demo data has no original to open">{app}</span>
  return <a className="open-link" href={l.url} target="_blank" rel="noreferrer" title={`Open in Pocket ${app}`}>{app}<Icon name="external" size={12} /></a>
}

/** A Time entry and an Invoicing entry that look like the same session. */
export function WorkPairCard({ p, onDone }: { p: WorkPair; onDone: () => void }) {
  const { toast } = useToast()
  const [busy, setBusy] = useState(false)
  const decide = async (outcome: '' | 'same' | 'separate') => {
    setBusy(true)
    try { await api.put(`${V1}/views/projects/review`, { pair: p.key, outcome }); toast(outcome === 'same' ? 'Counted once' : outcome === 'separate' ? 'Counted as two sessions' : 'Back to review'); onDone() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="card pair"><div className="card-body">
      <div className="pair-head"><span className="tnum"><b>{hours(p.minutes)}</b> on {day(p.time.date)}</span>{p.outcome && <span className={`badge ${p.outcome === 'same' ? '' : 'accent'}`}>{p.outcome === 'same' ? 'same session' : 'two sessions'}</span>}</div>
      <div className="pair-sides">
        <div className="pair-side"><div className="muted small">In Invoicing</div><div>{p.invoicing.title}</div><div className="muted small">{[p.invoicing.client, p.invoicing.project].filter(Boolean).join(' · ')}{p.invoicing.billed ? ` · billed on ${p.invoicing.billed}` : ''}</div><WorkLink l={p.invoicing} /></div>
        <div className="pair-side"><div className="muted small">In Pocket Time, not linked to it</div><div>{p.time.title}</div><div className="muted small">{p.time.project || 'No project'}</div><WorkLink l={p.time} /></div>
      </div>
      <div className="row wrap pair-actions">
        {p.outcome === '' ? <>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('same')}><Icon name="link" size={14} />Same session, count once</button>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('separate')}><Icon name="plus" size={14} />Two separate sessions</button>
        </> : <button type="button" className="btn ghost sm" disabled={busy} onClick={() => decide('')}><Icon name="undo" size={14} />Undo</button>}
      </div>
    </div></div>
  )
}

/** Opens a Money transaction (or the Places visit it was paid at). */
export function SpendLink({ url, app = 'Money' }: { url?: string; app?: string }) {
  if (!url || !canOpen(url)) return <span className="open-link off" title="Demo data has no original to open">{app}</span>
  return <a className="open-link" href={url} target="_blank" rel="noreferrer" title={`Open in Pocket ${app}`}>{app}<Icon name="external" size={12} /></a>
}

/** Two Money transactions that look like the same one (same kind, day, amount and payee; no shared id). */
export function MoneyPairCard({ p, cur, onDone }: { p: SpendPair; cur: string; onDone: () => void }) {
  const { toast } = useToast()
  const [busy, setBusy] = useState(false)
  const decide = async (outcome: '' | 'same' | 'separate') => {
    setBusy(true)
    try { await api.put(`${V1}/views/spending/review`, { pair: p.key, outcome }); toast(outcome === 'same' ? 'Counted once' : outcome === 'separate' ? 'Counted as two' : 'Back to review'); onDone() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const noun = p.kind === 'income' ? 'income' : 'payment'
  return (
    <div className="card pair"><div className="card-body">
      <div className="pair-head"><span className="tnum"><b>{money(p.amount, cur)}</b> {p.kind === 'income' ? 'in' : 'out'} on {day(p.date)}</span>{p.outcome && <span className={`badge ${p.outcome === 'same' ? '' : 'accent'}`}>{p.outcome === 'same' ? `same ${noun}` : `two ${noun}s`}</span>}</div>
      <div className="pair-sides">
        <div className="pair-side"><div className="muted small">In Money</div><div>{p.first.title}</div><div className="muted small">{p.first.category || 'No category'} · {p.first.key.replace('money:', '')}</div><SpendLink url={p.first.url} /></div>
        <div className="pair-side"><div className="muted small">Also in Money, no shared id</div><div>{p.second.title}</div><div className="muted small">{p.second.category || 'No category'} · {p.second.key.replace('money:', '')}</div><SpendLink url={p.second.url} /></div>
      </div>
      {p.also && <p className="muted small">The first was booked by Pocket Garage, so this is the same question as a car-cost review: one answer settles both.</p>}
      <div className="row wrap pair-actions">
        {p.outcome === '' ? <>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('same')}><Icon name="link" size={14} />Same {noun}, count once</button>
          <button type="button" className="btn" disabled={busy} onClick={() => decide('separate')}><Icon name="plus" size={14} />Two separate {noun}s</button>
        </> : <button type="button" className="btn ghost sm" disabled={busy} onClick={() => decide('')}><Icon name="undo" size={14} />Undo</button>}
      </div>
    </div></div>
  )
}
