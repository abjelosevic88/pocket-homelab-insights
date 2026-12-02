// Linked apps: the Core link for each, the last pulls, and what actually
// crossed the link (the inspection), so you can check that nothing beyond
// the declared fields was kept and no file contents came across.
import { useState } from 'react'
import { api, V1 } from '../lib/api'
import type { DemoState, ExportCostResponse, Inspection, Pull, Source } from '../lib/types'
import { APP_ICON, STATE_TEXT, asOf } from '../lib/insights'
import { fmtBytes, fmtDateTime, fmtDate } from '../lib/format'
import { Icon } from '../components/icons'
import { announceChange, pullAll, useOnChange } from '../components/Layout'
import { Loading, Modal, useAsync, useToast } from '../pocket-ui/ui'

export default function Sources() {
  const { data, error, reload } = useAsync(() => api.get<{ sources: Source[]; lake_bytes: number }>(`${V1}/sources`), [])
  const pulls = useAsync(() => api.get<Pull[]>(`${V1}/pulls?limit=30`), [])
  useOnChange(() => { reload(); pulls.reload() })
  const [insp, setInsp] = useState<Source | null>(null)
  const { toast } = useToast()
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const holds = (s: Source) => s.readable || s.demo || s.snapshot_id != null || s.state === 'complete' || s.hidden
  const held = data.sources.filter(holds)
  const rest = data.sources.filter(s => !holds(s))
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Linked apps</h2>
        <p className="muted">Insights reads each app you allow in Pocket Core, as you, every night. Apps send only the fields Insights lists: never file contents, message bodies or notes. Switching a link off in Core hides that app here at once and deletes what Insights holds from it.</p>
      </div>
      {held.some(s => s.readable && !s.demo) && <button type="button" className="btn" onClick={() => pullAll(held.filter(s => s.readable), toast)}><Icon name="refresh" size={15} />Read all again now</button>}
      </div>
      <div className="stack">{held.map(s => <SourceCard key={s.app} s={s} onInspect={() => setInsp(s)} />)}</div>
      {rest.length > 0 && <section className="stack">
        <h3 className="group-h">Not linked yet ({rest.length})</h3>
        <p className="muted small">Switch a link on in Pocket Core (Apps → Pocket Insights) and Insights reads it at its next nightly pull, usually within the hour. Nothing is read before that.</p>
        <div className="scroll-x"><table className="table compact">
          <thead><tr><th>App</th><th>What it would read</th><th>Now</th></tr></thead>
          <tbody>{rest.map(s => (
            <tr key={s.app}>
              <td><Icon name={APP_ICON[s.app] || 'layers'} size={13} /> {s.name}</td>
              <td className="muted small">{s.reason}</td>
              <td className="muted small">{s.why || STATE_TEXT[s.state]}</td>
            </tr>
          ))}</tbody>
        </table></div>
      </section>}
      <p className="muted small">Insights holds {fmtBytes(data.lake_bytes)} of snapshots for you. Vault and Wallet are never linked.</p>
      <ExportCost />
      <Demo />
      <section>
        <h3 className="group-h">Recent pulls</h3>
        {!pulls.data ? <Loading /> : pulls.data.length === 0 ? <p className="muted">No pulls yet.</p> : (
          <div className="scroll-x"><table className="table compact">
            <thead><tr><th>When</th><th>App</th><th>Outcome</th><th className="right">Records</th><th className="right">Size</th><th>Dates</th></tr></thead>
            <tbody>{pulls.data.map(p => (
              <tr key={p.id}>
                <td className="muted">{fmtDateTime(p.started_at)}</td>
                <td>{p.app}</td>
                <td><span className={`state ${p.state}`}>{p.state === 'complete' ? 'complete' : p.state}</span>{p.reason && <span className="muted small"> · {p.reason}</span>}</td>
                <td className="right tnum">{p.records || ''}</td>
                <td className="right tnum">{p.bytes ? fmtBytes(p.bytes) : ''}</td>
                <td className="muted small">{p.date_min ? `${fmtDate(p.date_min)} – ${fmtDate(p.date_max)}` : ''}</td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>
      {insp && <InspectionModal s={insp} onClose={() => setInsp(null)} />}
    </div>
  )
}

function SourceCard({ s, onInspect }: { s: Source; onInspect: () => void }) {
  const { toast } = useToast()
  const [busy, setBusy] = useState(false)
  const pull = async () => {
    setBusy(true)
    try { await api.post(`${V1}/sources/${s.app}/pull`); toast(`Pulling ${s.name}…`); for (const ms of [2500, 7000, 15000]) setTimeout(announceChange, ms) } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const status = s.demo ? 'Invented demo data' : s.hidden ? 'Hidden' : s.readable ? STATE_TEXT[s.state] : 'Not shown'
  return (
    <div className="card"><div className="card-body stack">
      <div className="row">
        <span className="tile-ico lg"><Icon name={APP_ICON[s.app] || 'layers'} size={18} /></span>
        <div className="grow"><h3>{s.name}</h3><div className="muted small">{s.reason}</div></div>
        <button type="button" className="btn sm" disabled={busy || s.demo} onClick={pull}><Icon name="refresh" size={14} />Pull now</button>
      </div>
      <div className={`conn-status ${s.readable && s.state === 'complete' ? 'ok' : 'bad'}`}><span className="dot" /><span><b>{status}</b>{s.why ? ` · ${s.why}` : ''}{!s.readable || s.state === 'complete' ? '' : ` · ${s.detail}`}</span></div>
      <dl className="set-dl">
        {s.snapshot && <div><dt>Shown now</dt><dd>{s.snapshot.records.toLocaleString()} records{s.snapshot.date_min ? `, ${fmtDate(s.snapshot.date_min)} – ${fmtDate(s.snapshot.date_max)}` : ''} · pulled {asOf(s.snapshot.published_at)} · contract <code>{s.snapshot.schema}</code></dd></div>}
        {s.last_pull && <div><dt>Last pull</dt><dd>{fmtDateTime(s.last_pull.started_at)} · {s.last_pull.state}{s.last_pull.mode === 'changes' ? ' · only what changed' : s.last_pull.mode === 'full' ? ' · everything (change feed)' : ''}{s.last_pull.reason ? ` · ${s.last_pull.reason}` : ''}</dd></div>}
        {!s.demo && s.next_pull_at && <div><dt>Next pull</dt><dd>{fmtDateTime(s.next_pull_at)}</dd></div>}
        {s.inspection && <div><dt>What crossed</dt><dd><span className={s.inspection.verdict === 'clean' ? 'ok' : 'bad'}>{s.inspection.verdict === 'clean' ? 'No file contents or message bodies' : 'Something that looks like file contents'}</span> · <button type="button" className="linkish" onClick={onInspect}>see every field</button></dd></div>}
      </dl>
    </div></div>
  )
}

function InspectionModal({ s, onClose }: { s: Source; onClose: () => void }) {
  const { data, error } = useAsync(() => api.get<Inspection>(`${V1}/sources/${s.app}/inspection`), [s.app])
  return (
    <Modal title={`What crossed the link: ${s.name}`} onClose={onClose} size="lg">
      {error ? <div className="callout danger"><span>{error}</span></div> : !data ? <Loading /> : (
        <div className="stack">
          <p className={data.verdict === 'clean' ? '' : 'bad'}>{data.report.note}</p>
          <p className="muted small">{fmtBytes(data.report.bytes)} received on {fmtDateTime(data.at)}. Kept fields are marked; every other field was read past and dropped before anything was written. Values are never stored here, only their length.</p>
          {data.report.flags.length > 0 && <ul className="steps-list">{data.report.flags.map((f, i) => <li key={i} className="bad"><code>{f.path}</code>: {f.reason} ({fmtBytes(f.len)})</li>)}</ul>}
          <div className="scroll-x"><table className="table compact">
            <thead><tr><th>Field</th><th>Kind</th><th className="right">Seen</th><th className="right">Longest</th><th>Kept</th></tr></thead>
            <tbody>{data.report.paths.map(p => (
              <tr key={p.path} className={p.kept ? '' : 'muted'}><td className="mono small">{p.path}</td><td className="small">{p.kind}</td><td className="right tnum">{p.count}</td><td className="right tnum">{p.max_len ?? ''}</td><td>{p.kept ? <Icon name="check" size={14} /> : ''}</td></tr>
            ))}</tbody>
          </table></div>
        </div>
      )}
    </Modal>
  )
}

const VERDICT: Record<string, string> = { fine: 'Cheap', watch: 'Watch', needs_feed: 'Needs “only what changed”', unmeasured: 'Not measured' }

/** What each linked app's full nightly export costs, from the pulls that read it. */
function ExportCost() {
  const { data } = useAsync(() => api.get<ExportCostResponse>(`${V1}/export-cost`), [])
  useOnChange(() => {})
  if (!data) return null
  const ms = (n: number) => n >= 1000 ? `${(n / 1000).toFixed(1)} s` : `${n} ms`
  return (
    <section>
      <h3 className="group-h">What each export costs</h3>
      <p className="muted small">An app with the change feed sends only what changed each night, deletions included, and everything once a week; any other app sends its whole export. The cost of everything is measured on every such pull of real data: the size over the link, how long the app took to start answering (it builds it first), how long Insights took to read it, and the snapshot it keeps. An app that grows past {fmtBytes(10 << 20)} or 5 seconds is worth watching; past {fmtBytes(50 << 20)} or 30 seconds it should send only what changed.</p>
      <div className="scroll-x"><table className="table compact">
        <thead><tr><th>App</th><th className="right">Pulls</th><th className="right">Records</th><th className="right">Over the link</th><th className="right">App answers in</th><th className="right">Read in</th><th className="right">Kept</th><th>Nightly</th><th>Verdict</th></tr></thead>
        <tbody>{data.apps.map(c => (
          <tr key={c.app} className={c.pulls ? '' : 'muted'}>
            <td>{c.name.replace('Pocket ', '')}</td>
            <td className="right tnum">{c.pulls || ''}</td>
            <td className="right tnum">{c.records ? c.records.toLocaleString() : ''}</td>
            <td className="right tnum">{c.pulls ? fmtBytes(c.bytes) : ''}{c.bytes_max > c.bytes ? <div className="muted small">up to {fmtBytes(c.bytes_max)}</div> : null}</td>
            <td className="right tnum">{c.wait_ms_max ? ms(c.wait_ms) : ''}</td>
            <td className="right tnum">{c.read_ms_max ? ms(c.read_ms) : ''}</td>
            <td className="right tnum">{c.stored_bytes ? fmtBytes(c.stored_bytes) : ''}</td>
            <td className="small">{c.change_pulls ? <>only what changed<div className="muted">{fmtBytes(c.change_bytes)}</div></> : c.pulls ? 'everything' : ''}</td>
            <td title={c.why}><span className={`cost-verdict ${c.verdict}`}>{VERDICT[c.verdict]}</span></td>
          </tr>
        ))}</tbody>
      </table></div>
    </section>
  )
}

/** Invented data to try every view: only for an account with no real data. */
function Demo() {
  const { toast } = useToast()
  const { data, reload } = useAsync(() => api.get<DemoState>(`${V1}/demo`), [])
  const [busy, setBusy] = useState(false)
  if (!data || (!data.on && !data.can)) return null
  const flip = async () => {
    setBusy(true)
    try { await api.post(`${V1}/demo`, { on: !data.on }); toast(data.on ? 'Demo data deleted' : 'Demo data is in'); reload(); announceChange() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="card"><div className="card-body row wrap">
      <Icon name="sparkles" size={17} />
      <div className="grow">
        <h3>Demo data</h3>
        <p className="muted small">{data.on ? 'You are looking at an invented person: two years of money, a car, client work, a calendar, places and weather. Nothing here is real. Switch it off to use your own apps.' : 'Try every view with an invented person before you link your own apps. It never mixes with real data, and switching it off deletes it.'}</p>
      </div>
      <button type="button" className={`btn ${data.on ? '' : 'primary'}`} disabled={busy} onClick={flip}>{data.on ? 'Switch the demo off' : 'Try it with demo data'}</button>
    </div></div>
  )
}
