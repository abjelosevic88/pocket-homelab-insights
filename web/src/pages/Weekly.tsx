// The weekly review: a note written into Pocket Notes once a week, off until
// you approve where it goes, when, and which apps it may read. Tier A only.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { appShort } from '../lib/insights'
import { ago, fmtDateTime } from '../lib/format'
import { Markdown } from '../lib/markdown'
import { Icon } from '../components/icons'
import { TierBadge } from '../components/Readiness'
import { Card, Confirm, Loading, Switch, useAsync, useToast } from '../pocket-ui/ui'

type Output = { id: number; kind: string; dest_app: string; schedule: string; apps: Record<string, string>; enabled: boolean; approved_at: string; next_at: string }
type ScopeApp = { app: string; name: string; tier: string; readable: boolean; approved?: string; included: boolean; why?: string }
type Send = { id: number; period: string; trigger: string; at: string; state: 'sent' | 'failed' | 'skipped'; title: string; url: string; apps: string[]; tier: string; detail: string }
type WeeklyData = { output: Output | null; destination: { app: string; name: string; on: boolean; why: string; tier: string }; scope: ScopeApp[]; sends: Send[]; days: string[] }
type Preview = { title: string; markdown: string; from: string; to: string; apps: string[]; tier: string; sections: string[] }

const DAY: Record<string, string> = { sun: 'Sunday', mon: 'Monday', tue: 'Tuesday', wed: 'Wednesday', thu: 'Thursday', fri: 'Friday', sat: 'Saturday' }

export default function Weekly() {
  const { toast } = useToast()
  const { data, error, reload } = useAsync(() => api.get<WeeklyData>(`${V1}/weekly`), [])
  const pv = useAsync(() => api.get<Preview>(`${V1}/weekly/preview`), [])
  const [form, setForm] = useState<{ day: string; time: string; apps: string[] } | null>(null)
  const [busy, setBusy] = useState(false)
  const [withdraw, setWithdraw] = useState(false)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const o = data.output
  const [d0, t0] = (o?.schedule || 'sun 18:00').split(' ')
  const f = form || { day: d0, time: t0, apps: o ? Object.keys(o.apps) : data.scope.filter(s => s.tier === 'A' && s.readable).map(s => s.app) }
  const set = (p: Partial<typeof f>) => setForm({ ...f, ...p })
  const approve = async () => {
    setBusy(true)
    try {
      await api.put(`${V1}/weekly`, { day: f.day, time: f.time, apps: f.apps, enabled: true })
      toast('Approved: the weekly review goes to Pocket Notes')
      setForm(null); reload(); pv.reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const toggle = async (on: boolean) => {
    try { await api.put(`${V1}/weekly`, { enabled: on }); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const sendNow = async () => {
    setBusy(true)
    try {
      const r = await api.post<{ send: Send }>(`${V1}/weekly/send`)
      toast(<>Written into Pocket Notes{r.send.url ? <> · <a href={r.send.url} target="_blank" rel="noopener noreferrer">open</a></> : null}</>)
      reload()
    } catch (e) { toast((e as Error).message, 'err'); reload() } finally { setBusy(false) }
  }
  const changed = !!o && (f.day !== d0 || f.time !== t0 || f.apps.slice().sort().join() !== Object.keys(o.apps).sort().join())
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="note" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">Weekly review</h2>
          <p className="muted">A short note in Pocket Notes once a week: spending, car costs, work and your days, counted as the views count them, with what waits for review, what you reviewed and one field worth logging. Off until you approve where it goes, when, and which apps it may read. Pocket Notes is readable by AI in detail, so only Tier A data is written there.</p>
        </div>
        {o && <Switch checked={o.enabled} onChange={toggle} label={o.enabled ? 'On' : 'Off'} />}
      </div>

      {!data.destination.on && <div className="callout warn"><Icon name="lock" size={15} /><span>The link <b>Pocket Insights → Pocket Notes</b> (add a new note) is not on: {data.destination.why}. Switch it on in Pocket Core (Settings → Apps acting for me); until then nothing is written.</span></div>}
      {o && <div className={`callout ${o.enabled ? 'info' : ''}`}><Icon name={o.enabled ? 'check-circle' : 'info'} size={15} /><span>
        {o.enabled ? <>Approved {fmtDateTime(o.approved_at)}: every <b>{DAY[d0]}</b> at <b>{t0}</b>, next {o.next_at ? fmtDateTime(o.next_at) : '—'}, reading {Object.keys(o.apps).map(appShort).join(', ')}.</> : <>Switched off. Your approval is kept; switching it on again does not widen it.</>}
      </span>{o.enabled && <button type="button" className="btn primary sm" disabled={busy || !data.destination.on} onClick={sendNow}>Write this week's now</button>}</div>}

      <Card title={o ? 'Your approval' : 'Approve the weekly review'} sub="Where it goes, when, and which apps it may read. Anything wider (a new app, a tier loosened since) is not written until you approve again.">
        <div className="stack">
          <div className="row wrap">
            <span className="small">Into <b>Pocket Notes</b> (a new note in the folder your new notes go to) every</span>
            <select value={f.day} onChange={e => set({ day: e.target.value })} aria-label="Day">{data.days.map(d => <option key={d} value={d}>{DAY[d]}</option>)}</select>
            <span className="small">at</span>
            <input type="time" value={f.time} onChange={e => set({ time: e.target.value })} style={{ width: 120 }} aria-label="Time" />
          </div>
          <div className="stack tight">
            {data.scope.map(s => {
              const off = s.tier !== 'A'
              return (
                <label key={s.app} className={`check-row ${off ? 'muted' : ''}`}>
                  <input type="checkbox" disabled={off} checked={!off && f.apps.includes(s.app)} onChange={e => set({ apps: e.target.checked ? [...f.apps, s.app] : f.apps.filter(a => a !== s.app) })} />
                  {s.name} <TierBadge tier={s.tier} />
                  {!s.readable && <span className="muted small">not readable now</span>}
                  {o && s.readable && !s.included && s.tier === 'A' && <span className="small warn-text">{s.why}</span>}
                </label>
              )
            })}
          </div>
          <p className="muted small">A part of the review is written only when every app it reads is here (spending also reads Places, for the visit a payment was made at). Tier B and C apps are never written into Notes. <Link to="/settings/privacy">Tiers</Link></p>
          <div className="row">
            <button type="button" className="btn primary" disabled={busy || f.apps.length === 0 || (!!o && !changed)} onClick={approve}>{o ? 'Approve the change' : 'Approve'}</button>
            {o && <button type="button" className="btn ghost" onClick={() => setWithdraw(true)}>Withdraw the approval</button>}
          </div>
        </div>
      </Card>

      <Card title="Preview" sub={pv.data ? `${pv.data.title}${pv.data.apps.length ? ' · carries ' + pv.data.apps.map(appShort).join(', ') : ''}` : 'This week, as it would be written now.'} actions={pv.data?.tier ? <TierBadge tier={pv.data.tier} /> : undefined}>
        {pv.error ? <p className="muted">{pv.error}</p> : !pv.data ? <Loading /> : <div className="weekly-preview"><Markdown text={pv.data.markdown} /></div>}
      </Card>

      <Card title="Written so far" sub="Every note Insights wrote into another app, and where it landed. If you switch an app's link off, these are listed so you can delete them in Notes." flush>
        {data.sends.length === 0 ? <p className="muted pad">Nothing yet.</p> : <table className="table compact"><tbody>{data.sends.map(s => (
          <tr key={s.id}>
            <td className="nowrap muted">{ago(s.at)}</td>
            <td>{s.url ? <a href={s.url} target="_blank" rel="noopener noreferrer">{s.title || 'Weekly review'}</a> : (s.title || 'Weekly review')}<div className="muted small">{s.trigger === 'schedule' ? 'on schedule' : 'by hand'}{s.apps.length ? ' · ' + s.apps.map(appShort).join(', ') : ''}{s.detail ? ' · ' + s.detail : ''}</div></td>
            <td className="nowrap"><span className={`ready-chip ${s.state === 'sent' ? 'ok' : s.state === 'failed' ? 'off' : 'warn'}`}><span className={`dot ${s.state === 'sent' ? 'ok' : s.state === 'failed' ? 'off' : 'warn'}`} />{s.state}</span></td>
          </tr>
        ))}</tbody></table>}
      </Card>
      {withdraw && <Confirm title="Withdraw the approval?" message="Nothing more is written into Pocket Notes. The notes already written stay there (listed above)." confirmLabel="Withdraw" onCancel={() => setWithdraw(false)} onConfirm={async () => {
        setWithdraw(false)
        try { await api.del(`${V1}/weekly`); setForm(null); reload(); pv.reload() } catch (e) { toast((e as Error).message, 'err') }
      }} />}
    </div>
  )
}
