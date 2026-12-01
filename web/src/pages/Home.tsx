// Overview: the linked apps and how fresh they are, the car-cost total, notices.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { Month, Notice, Readiness, Source, Stamp, WorkMonth } from '../lib/types'
import { APP_ICON, STATE_TEXT, asOf, hours, money } from '../lib/insights'
import { ReadinessChip } from '../components/Readiness'
import { ago, fmtDateTime } from '../lib/format'
import { Icon } from '../components/icons'
import { MonthBars } from '../components/MonthBars'
import { useOnChange } from '../components/Layout'
import { Loading, useAsync } from '../pocket-ui/ui'

interface HomeData {
  sources: Source[]
  car?: { currency: string; confirmed: number; unresolved: number; left_out: number; pending: number; months: Month[]; sources: Stamp[] }
  projects?: { currency: string; minutes: number; unresolved_minutes: number; invoiced: number; paid: number; outstanding: number; rate: number; left_out: number; pending: number; months: WorkMonth[]; sources: Stamp[] }
  readiness?: Readiness[]
  notices: Notice[]
}

export default function Home() {
  const { data, error, reload } = useAsync(() => api.get<HomeData>(`${V1}/home`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const demo = data.sources.length > 0 && data.sources.every(s => s.demo)
  const noneLinked = data.sources.every(s => !s.readable)
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">Overview</h2>
          <p className="muted">Your Pocket apps, read together. Every number opens the records it is made of.</p>
        </div>
      </div>
      {demo && <div className="callout info"><Icon name="info" size={15} /><span>This is <b>invented demo data</b>, so you can try every view. Real data comes in once you link your own apps in Pocket Core.</span></div>}
      {noneLinked && !demo && <FirstSteps sources={data.sources} />}

      {data.car && (
        <Link to="/car-costs" className="card car-hero">
          <div className="card-body">
            <div className="row" style={{ alignItems: 'flex-start' }}>
              <span className="tile-ico lg"><Icon name="wrench" size={18} /></span>
              <div className="grow">
                <div className="muted small">Car costs · last 12 months · Garage + Money, counted once</div>
                <div className="parts-line">
                  <span className="big-num tnum">{money(data.car.confirmed, data.car.currency)}</span>
                  {data.car.unresolved > 0 && <span className="part unresolved">+ {money(data.car.unresolved, data.car.currency)} to review</span>}
                  {data.car.left_out > 0 && <span className="part leftout">{data.car.left_out} left out</span>}
                </div>
              </div>
              <Icon name="chevron-right" size={18} className="muted" />
            </div>
            {data.car.months.length > 0 && <MonthBars months={data.car.months} currency={data.car.currency} height={150} />}
            <div className="muted small">{data.car.sources.map(s => `${s.name.replace('Pocket ', '')} as of ${asOf(s.as_of)}${s.stale ? ' (last pull failed)' : ''}`).join(' · ')}</div>
          </div>
        </Link>
      )}
      {data.car && data.car.pending > 0 && (
        <Link to="/review" className="callout warn linkish-block"><Icon name="review" size={15} /><span><b>{data.car.pending} possible {data.car.pending === 1 ? 'duplicate' : 'duplicates'}</b> to look at: a Money payment on the same day with the same amount as a Garage record, but not linked to it.</span></Link>
      )}

      {data.projects && (
        <Link to="/projects" className="card car-hero">
          <div className="card-body">
            <div className="row" style={{ alignItems: 'flex-start' }}>
              <span className="tile-ico lg"><Icon name="receipt" size={18} /></span>
              <div className="grow">
                <div className="muted small">Project economics · last 12 months · Invoicing + Time, each session once</div>
                <div className="parts-line">
                  <span className="big-num tnum">{money(data.projects.invoiced, data.projects.currency, { whole: true })}</span>
                  <span className="part">invoiced for {hours(data.projects.minutes, true)}</span>
                  {data.projects.rate > 0 && <span className="part">{money(data.projects.rate, data.projects.currency, { whole: true })}/h billed</span>}
                  {data.projects.unresolved_minutes > 0 && <span className="part unresolved">+ {hours(data.projects.unresolved_minutes, true)} to review</span>}
                  {data.projects.outstanding > 0 && <span className="part leftout">{money(data.projects.outstanding, data.projects.currency, { whole: true })} open</span>}
                </div>
              </div>
              <Icon name="chevron-right" size={18} className="muted" />
            </div>
            {data.projects.months.length > 0 && <MonthBars months={data.projects.months.map(m => ({ month: m.month, confirmed: m.invoiced, unresolved: 0 }))} currency={data.projects.currency} height={130} label="Invoiced by month" words={['invoiced', '']} />}
            <div className="muted small">{data.projects.sources.map(s => `${s.name.replace('Pocket ', '')} as of ${asOf(s.as_of)}${s.stale ? ' (last pull failed)' : ''}`).join(' · ')}</div>
          </div>
        </Link>
      )}
      {data.projects && data.projects.pending > 0 && (
        <Link to="/review" className="callout warn linkish-block"><Icon name="review" size={15} /><span><b>{data.projects.pending} possible duplicate {data.projects.pending === 1 ? 'session' : 'sessions'}</b>: a Pocket Time entry and an Invoicing entry on the same day with the same length, not linked.</span></Link>
      )}

      {data.readiness && data.readiness.length > 0 && (
        <section>
          <h3 className="group-h">Can each view be trusted?</h3>
          <div className="tiles">
            {data.readiness.map(r => (
              <Link key={r.id} to={r.path} className="tile">
                <div className="tile-head"><span className="tile-name">{r.name}</span></div>
                <div className="tile-main"><ReadinessChip r={r} /></div>
                <div className="muted small">{r.state === 'not_ready' ? r.missing : r.items.filter(i => !i.ok && !i.need).map(i => i.text)[0] || (r.days ? `${r.days} days of records` : 'Every check passed')}</div>
              </Link>
            ))}
          </div>
        </section>
      )}

      <section>
        <h3 className="group-h">Linked apps</h3>
        <div className="tiles">
          {data.sources.filter(s => s.readable || s.demo || s.snapshot_id != null || s.state === 'complete' || s.hidden).map(s => (
            <Link key={s.app} to="/sources" className="tile">
              <div className="tile-head"><span className="tile-ico"><Icon name={APP_ICON[s.app] || 'layers'} size={14} /></span><span className="tile-name">{s.name}</span></div>
              <div className="tile-main"><span className={`dot ${s.readable ? (s.state === 'complete' ? 'ok' : 'warn') : 'off'}`} /><span>{s.demo ? 'Demo data' : s.readable ? STATE_TEXT[s.state] : 'Not shown'}</span></div>
              <div className="muted small">{s.readable ? (s.snapshot ? `${s.snapshot.records.toLocaleString()} records · ${ago(s.last_complete_at || s.snapshot.published_at)}` : '') : s.why}</div>
            </Link>
          ))}
        </div>
      </section>

      {data.notices.length > 0 && (
        <section>
          <h3 className="group-h">Notices</h3>
          <ul className="list">
            {data.notices.map(n => (
              <li key={n.id}><div className="list-row"><Icon name={n.kind === 'revoked' ? 'lock' : n.kind === 'check' ? 'alert' : 'info'} size={15} className="list-ico" /><div className="grow"><div>{n.text}</div><div className="muted small">{fmtDateTime(n.created_at)}</div></div></div></li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

function FirstSteps({ sources }: { sources: Source[] }) {
  return (
    <div className="card"><div className="card-body stack">
      <h3>Link your apps</h3>
      <p className="muted">Insights reads your apps only through Pocket Core, and only the ones you switch on. Car costs need Garage and Money; project economics needs Invoicing (and Time, when you track time there):</p>
      <ul className="steps-list">
        {sources.map(s => <li key={s.app}><b>{s.name}</b>: {s.reason.charAt(0).toLowerCase() + s.reason.slice(1)}. <span className="muted">{s.why}</span></li>)}
      </ul>
      <p className="muted small">In Pocket Core, open <b>Settings → Apps acting for me</b> and switch on <b>Pocket Insights → Pocket Garage</b>, <b>→ Pocket Money</b>, <b>→ Pocket Time</b> and <b>→ Pocket Invoicing</b> (“Copy your data out”), as you need them. Then press <b>Pull now</b>. Switching a link off later hides and deletes what Insights holds from that app.</p>
    </div></div>
  )
}
