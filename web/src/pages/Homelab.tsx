// The admins' homelab view (plan 4b and 9.8): the box's own numbers from
// Pocket Core, Monitoring, Errors, Alerts and Backups, each through its own
// admin-only link. A release scorecard and upkeep against use per app.
// Kept in a store of its own; never joined with anyone's data.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { fmtBytes, fmtDate, fmtDateTime } from '../lib/format'
import { money } from '../lib/insights'
import { Icon } from '../components/icons'
import { Card, Loading, Segmented, useAsync, useToast } from '../pocket-ui/ui'

type Pull = { pulled_at: string; since: string; until: string; state: string; detail?: string; days: number; events: number }
type Source = { Slug: string; Name: string; What: string; on: boolean; why?: string; pull?: Pull }
type Status = { sources: Source[]; shares: number; cost_months: number }
type Win = { from: string; to: string; days: number; errors: number; new_issues: number; alerts: number; urgent: number; down_min: number; uptime: number | null; sources: string[] }
type Release = { app: string; name: string; version: string; from: string; at: string; day: string; deploys: number; before: Win; after: Win; verdict: string; why: string[]; url?: string }
type Unmatched = { source: string; name: string; rows: number; total: number }
type ScoreResp = { available: boolean; missing?: string; readiness?: string; hidden: Record<string, string>; scorecard?: { releases: Release[]; counts: Record<string, number>; measured: string[]; rule: string; unmatched: Unmatched[] } }
type AppUp = { app: string; name: string; version?: string; url?: string; sessions: number; people_max: number; person_days: number; link_calls: number; events_published: number; errors: number; new_issues: number; alerts: number; urgent: number; down_min: number; backup_runs: number; backup_failed: number; backup_bytes: number; backup_seconds: number; releases: number; incidents: number; outages: number; cost_share?: number; flag: string; flag_why?: string }
type CostSide = { total: number; currency: string; labels: string[]; split: number; per_session: number | null; mixed_currency: boolean; note: string; months: { month: string; amount: number; label: string }[] }
type UpResp = { available: boolean; missing?: string; cost_missing?: string; hidden: Record<string, string>; upkeep?: { from: string; to: string; apps: AppUp[]; box: AppUp; have_use: boolean; cost: CostSide | null; measured: string[]; unmatched: Unmatched[] } }

const VERDICT: Record<string, { label: string; cls: string }> = {
  worse: { label: 'Worse', cls: 'danger' }, better: { label: 'Better', cls: 'ok' }, same: { label: 'Same', cls: '' },
  too_early: { label: 'Too early', cls: '' }, no_signals: { label: 'No signals', cls: '' }, new_app: { label: 'New app', cls: '' },
}
const n = (v: number) => (Math.round(v * 10) / 10).toLocaleString()

export default function Homelab() {
  const { toast } = useToast()
  const st = useAsync(() => api.get<Status>(`${V1}/admin/homelab`), [])
  const [days, setDays] = useState(90)
  const [updays, setUpdays] = useState(30)
  const sc = useAsync(() => api.get<ScoreResp>(`${V1}/admin/homelab/scorecard?days=${days}`), [days])
  const up = useAsync(() => api.get<UpResp>(`${V1}/admin/homelab/upkeep?days=${updays}`), [updays])
  const [busy, setBusy] = useState(false)
  const pull = async () => {
    setBusy(true)
    try {
      const r = await api.post<{ results: Record<string, string> }>(`${V1}/admin/homelab/pull`)
      const bad = Object.entries(r.results).filter(([, v]) => v.startsWith('failed'))
      toast(bad.length ? `Pulled, ${bad.length} failed: ${bad.map(([k, v]) => `${k} ${v}`).join('; ')}` : 'Pulled every source your links allow', bad.length ? 'err' : 'ok')
      st.reload(); sc.reload(); up.reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  if (st.error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{st.error}</span></div>
  if (!st.data) return <Loading />
  const anyOn = st.data.sources.some(s => s.on)
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="server" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">Homelab</h2>
          <p className="muted">The box's own numbers, for admins only: deployments and use from Pocket Core, outages from Monitoring, errors, alerts and backups. Each comes through its own link that Pocket Core gives only to admins (<code>homelab:admin-read</code>), checked again on every read. They are kept in a store of their own and never joined with anyone's data. Hosting costs appear only when the person who keeps them in Pocket Money shares that category.</p>
        </div>
        <button type="button" className="btn primary" disabled={busy || !anyOn} onClick={pull}><Icon name="refresh" size={15} />Pull now</button>
      </div>

      <Card title="Sources" sub="Switch the links on in Pocket Core → Links (Pocket Insights). Each admin can switch them off for themselves.">
        <div className="stack">
          {st.data.sources.map(s => (
            <div key={s.Slug} className="row gap">
              <span className={`dot ${s.on ? (s.pull?.state === 'missing' ? 'warn' : 'ok') : 'off'}`} />
              <div className="grow">
                <b>{s.Name}</b> <span className="muted small">{s.What}</span>
                <div className="muted small">
                  {!s.on ? s.why : s.pull ? <>{s.pull.state === 'missing' ? <span className="warn-text">Last pull failed: {s.pull.detail}. </span> : null}Pulled {fmtDateTime(s.pull.pulled_at)} · {s.pull.days.toLocaleString()} day rows, {s.pull.events.toLocaleString()} events{s.pull.since ? ` · ${fmtDate(s.pull.since)} to ${fmtDate(s.pull.until)}` : ''}</> : 'On; not pulled yet'}
                </div>
              </div>
            </div>
          ))}
        </div>
      </Card>

      <Card title="Release scorecard" sub="Each new version of an app against the days before it: errors, new issues, alerts and downtime." actions={<Segmented size="sm" value={days} onChange={setDays} options={[{ value: 30, label: '30 d' }, { value: 90, label: '90 d' }, { value: 365, label: '1 y' }]} />}>
        {sc.error ? <div className="callout danger"><span>{sc.error}</span></div> : !sc.data ? <Loading /> : !sc.data.available ? <div className="callout"><Icon name="info" size={15} /><span>{sc.data.missing}</span></div> : <Scorecard r={sc.data} />}
      </Card>

      <Card title="Upkeep against use" sub="Per app: how much it was used, and what it took to keep it running." actions={<Segmented size="sm" value={updays} onChange={setUpdays} options={[{ value: 7, label: '7 d' }, { value: 30, label: '30 d' }, { value: 90, label: '90 d' }]} />}>
        {up.error ? <div className="callout danger"><span>{up.error}</span></div> : !up.data ? <Loading /> : !up.data.available ? <div className="callout"><Icon name="info" size={15} /><span>{up.data.missing}</span></div> : <Upkeep r={up.data} />}
      </Card>
    </div>
  )
}

function Scorecard({ r }: { r: ScoreResp }) {
  const s = r.scorecard!
  return (
    <div className="stack">
      {r.readiness && <div className="callout"><Icon name="info" size={15} /><span>{r.readiness}</span></div>}
      <Hidden h={r.hidden} />
      <div className="muted small">{Object.entries(s.counts).map(([k, v]) => `${v} ${(VERDICT[k]?.label || k).toLowerCase()}`).join(' · ') || 'No releases'} · measured by {s.measured.length ? s.measured.join(', ') : 'nothing yet'}</div>
      {s.releases.length > 0 && (
        <div className="table-wrap">
          <table className="table compact">
            <thead><tr><th>Release</th><th>Verdict</th><th className="num">Errors / day</th><th className="num">New issues</th><th className="num" title="Shown, not judged: counted for the app that sent them">Alerts sent / day</th><th className="num">Down min / day</th><th>Why</th></tr></thead>
            <tbody>
              {s.releases.map(x => (
                <tr key={x.app + x.day}>
                  <td><b>{x.url ? <a href={x.url} target="_blank" rel="noreferrer">{x.name}</a> : x.name}</b> {x.version}<div className="muted small">{fmtDateTime(x.at)}{x.from ? ` · from ${x.from}` : ''}{x.deploys > 1 ? ` · ${x.deploys} starts that day` : ''}</div></td>
                  <td><span className={`badge ${VERDICT[x.verdict]?.cls || ''}`}>{VERDICT[x.verdict]?.label || x.verdict}</span></td>
                  <td className="num">{rate(x.before.errors, x.before.days)} → {rate(x.after.errors, x.after.days)}</td>
                  <td className="num">{n(x.before.new_issues)} → {n(x.after.new_issues)}</td>
                  <td className="num">{rate(x.before.alerts, x.before.days)} → {rate(x.after.alerts, x.after.days)}</td>
                  <td className="num">{rate(x.before.down_min, x.before.days)} → {rate(x.after.down_min, x.after.days)}</td>
                  <td className="small">{x.why.join('; ')}<div className="muted">{x.before.days} d before, {x.after.days} d after</div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <details><summary className="muted small">How the verdict is reached</summary><p className="small">{s.rule}</p></details>
      <UnmatchedList u={s.unmatched} />
    </div>
  )
}

const rate = (v: number, d: number) => (d > 0 ? n(v / d) : '—')

function Upkeep({ r }: { r: UpResp }) {
  const u = r.upkeep!
  const c = u.cost
  const rows = u.apps.filter(a => a.sessions || a.link_calls || a.events_published || a.incidents || a.errors || a.backup_runs || a.releases || a.flag)
  const quiet = u.apps.length - rows.length
  return (
    <div className="stack">
      <Hidden h={r.hidden} />
      <div className="muted small">{fmtDate(u.from)} to {fmtDate(u.to)} · measured by {u.measured.length ? u.measured.join(', ') : 'nothing yet'}</div>
      {c ? (
        <div className="callout info"><Icon name="wallet" size={15} /><span>
          Hosting: <b>{money(c.total, c.currency)}</b> from {c.labels.join(', ')}{c.split ? <>, about {money(Math.round(c.total / c.split), c.currency)} per app over {c.split} apps</> : null}{c.per_session != null ? <>, {money(Math.round(c.per_session), c.currency)} per sign-in</> : null}. {c.note}{c.mixed_currency ? ' Months in another currency are left out.' : ''}
        </span></div>
      ) : <div className="callout"><Icon name="info" size={15} /><span>{r.cost_missing}</span></div>}
      <div className="table-wrap">
        <table className="table compact">
          <thead><tr><th>App</th><th className="num">Sign-ins</th><th className="num">People</th><th className="num">Calls in</th><th className="num">Errors</th><th className="num">Issues</th><th className="num" title="Alerts this app sent (often notices to you or about other apps; not counted as its upkeep)">Alerts sent</th><th className="num">Down min</th><th className="num">Backups</th><th className="num">Releases</th><th></th></tr></thead>
          <tbody>
            {rows.map(a => <UpRow key={a.app} a={a} />)}
            {(u.box.errors > 0 || u.box.backup_runs > 0 || u.box.alerts > 0) && <UpRow a={u.box} />}
          </tbody>
        </table>
      </div>
      {quiet > 0 && <div className="muted small">{quiet} more apps had nothing in the period.</div>}
      <UnmatchedList u={u.unmatched} />
    </div>
  )
}

function UpRow({ a }: { a: AppUp }) {
  return (
    <tr>
      <td><b>{a.url ? <a href={a.url} target="_blank" rel="noreferrer">{a.name}</a> : a.name}</b>{a.version ? <span className="muted small"> {a.version}</span> : null}</td>
      <td className="num">{n(a.sessions)}</td>
      <td className="num" title={`${n(a.person_days)} person-days`}>{n(a.people_max)}</td>
      <td className="num">{n(a.link_calls)}</td>
      <td className="num">{n(a.errors)}</td>
      <td className="num">{n(a.new_issues)}</td>
      <td className="num">{n(a.alerts)}{a.urgent ? <span className="muted small"> ({n(a.urgent)} urgent)</span> : null}</td>
      <td className="num">{n(a.down_min)}</td>
      <td className="num" title={`${fmtBytes(a.backup_bytes)} added, ${Math.round(a.backup_seconds / 60)} min`}>{a.backup_runs ? `${n(a.backup_runs)}${a.backup_failed ? ` (${n(a.backup_failed)} failed)` : ''}` : '—'}</td>
      <td className="num">{a.releases || '—'}</td>
      <td>{a.flag && <span className={`badge ${a.flag === 'noisy' ? 'danger' : 'warn'}`} title={a.flag_why}>{a.flag === 'noisy' ? 'Noisy' : 'Unused'}</span>}</td>
    </tr>
  )
}

function Hidden({ h }: { h: Record<string, string> }) {
  const e = Object.entries(h || {})
  if (!e.length) return null
  return <div className="muted small">Not shown: {e.map(([k, v]) => `${k} (${v})`).join('; ')}</div>
}

function UnmatchedList({ u }: { u: Unmatched[] }) {
  if (!u?.length) return null
  return (
    <details><summary className="muted small">{u.length} labels not matched to a Pocket app (left out above)</summary>
      <ul className="small">{u.slice(0, 50).map(x => <li key={x.source + x.name}>{x.source}: {x.name || '(no name)'} — {x.rows} day rows</li>)}</ul>
    </details>
  )
}

export function ShareWithAdmins() {
  const { toast } = useToast()
  const { data, error, reload } = useAsync(() => api.get<{ money: boolean; why: string; currency: string; categories: { name: string; records: number; shared: boolean }[] }>(`${V1}/admin-share`), [])
  const [busy, setBusy] = useState(false)
  if (error) return <div className="callout danger"><span>{error}</span></div>
  if (!data) return <Loading />
  const shared = data.categories.filter(c => c.shared).map(c => c.name)
  const set = async (name: string, on: boolean) => {
    setBusy(true)
    try {
      await api.put(`${V1}/admin-share`, { categories: on ? [...shared, name] : shared.filter(s => s !== name) })
      toast(on ? `Shared: ${name}` : `No longer shared: ${name}`); reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="stack">
      <p className="muted">The admins of this box can see what it costs to run next to how much each app is used (<Link to="/homelab">Homelab</Link>, admins only). The cost side stays empty unless you share the Pocket Money category you keep hosting costs in. Only that category's <b>monthly totals</b> are shared, with your name; never single transactions. Stop sharing and they are deleted from the admins' view at once; switching your Money link off does the same.</p>
      {!data.money && <div className="callout"><Icon name="info" size={15} /><span>Pocket Money is not readable now: {data.why}</span></div>}
      {data.categories.length > 0 && (
        <div className="stack">
          {data.categories.map(c => (
            <label key={c.name} className="row gap">
              <input type="checkbox" checked={c.shared} disabled={busy || (!data.money && !c.shared)} onChange={e => set(c.name, e.target.checked)} />
              <span className="grow">{c.name}</span><span className="muted small">{c.records} spendings</span>
            </label>
          ))}
        </div>
      )}
    </div>
  )
}
