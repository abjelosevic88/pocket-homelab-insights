// The readiness check: whether an analysis has enough data, over enough
// time, to be trusted, and what is missing when it has not.
import { Link } from 'react-router-dom'
import type { Readiness } from '../lib/types'
import { Icon } from './icons'

const STATE: Record<Readiness['state'], [string, string]> = {
  ready: ['Ready', 'ok'],
  thin: ['Ready, with notes', 'warn'],
  not_ready: ['Not ready', 'off'],
}

export function ReadinessChip({ r }: { r: Readiness }) {
  const [label, tone] = STATE[r.state]
  return <span className={`ready-chip ${tone}`}><span className={`dot ${tone}`} />{label}</span>
}

/** The full check: every need and note, ticked or not. */
export function ReadinessCard({ r, title = 'Can this be trusted?', link }: { r: Readiness; title?: string; link?: boolean }) {
  return (
    <div className="card readiness"><div className="card-body stack">
      <div className="row">
        <Icon name={r.state === 'ready' ? 'check-circle' : r.state === 'thin' ? 'info' : 'lock'} size={17} />
        <h3 className="grow">{link ? <Link to={r.path}>{r.name}</Link> : title}</h3>
        <ReadinessChip r={r} />
      </div>
      <ul className="ready-list">
        {r.items.map((it, i) => (
          <li key={i} className={it.ok ? 'ok' : it.need ? 'need' : 'note'}>
            <Icon name={it.ok ? 'check' : it.need ? 'x' : 'alert'} size={13} />
            <span>{it.text}</span>
          </li>
        ))}
      </ul>
    </div></div>
  )
}

/** One line for a view that is shown: only the notes, if any. */
export function ReadinessNotes({ r }: { r: Readiness }) {
  const notes = r.items.filter(i => !i.ok && !i.need)
  if (notes.length === 0) return null
  return (
    <div className="callout warn"><Icon name="info" size={15} /><span>{notes.map(n => n.text).join(' ')}</span></div>
  )
}

export function TierBadge({ tier }: { tier: string }) {
  // the usual case (Tier A) says nothing; only stricter privacy is worth a badge
  if (!tier || tier === 'A') return null
  const text = tier === 'C' ? 'Private: never shown to AI' : 'AI sees totals only'
  return <Link to="/settings/privacy" className={`tier-badge t${tier}`} title="The strictest privacy tier of the apps this reads (Settings → Privacy)"><Icon name="lock" size={11} />{text}</Link>
}
