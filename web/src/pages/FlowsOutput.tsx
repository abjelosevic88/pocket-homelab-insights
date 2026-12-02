// Day types for Pocket Flows: once a day Insights names the type of your day
// and tells Pocket Flows, which can start a flow on it. Off until you approve
// the time and the apps it may be worked out from; Tier A apps only.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { fmtDateTime } from '../lib/format'
import { Icon } from '../components/icons'
import { TierBadge } from '../components/Readiness'
import { Card, Confirm, Loading, Switch, useAsync, useToast } from '../pocket-ui/ui'
import { SendList, type Send } from './TablesOutput'

type Output = { id: number; schedule: string; apps: Record<string, string>; enabled: boolean; approved_at: string; next_at: string }
type ScopeApp = { app: string; name: string; tier: string; readable: boolean; approved?: string; included: boolean; why?: string }
type Preview = { date: string; type: string; label: string; reasons: string[]; apps: string[]; error?: string }
type Data = { output: Output | null; scope: ScopeApp[]; sends: Send[]; preview: Preview; topic: string; types: { type: string; label: string }[] }

export default function FlowsOutput() {
  const { toast } = useToast()
  const { data, error, reload } = useAsync(() => api.get<Data>(`${V1}/outputs/flows`), [])
  const [apps, setApps] = useState<string[] | null>(null)
  const [time, setTime] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [withdraw, setWithdraw] = useState(false)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const o = data.output
  const t0 = (o?.schedule || 'daily 07:30').split(' ')[1]
  const pick = apps ?? (o ? Object.keys(o.apps) : data.scope.filter(s => s.tier === 'A' && s.readable).map(s => s.app))
  const tm = time ?? t0
  const changed = !o || tm !== t0 || pick.slice().sort().join() !== Object.keys(o.apps).sort().join()
  const approve = async () => {
    setBusy(true)
    try {
      await api.put(`${V1}/outputs/flows`, { apps: pick, time: tm, enabled: true })
      toast('Approved: Pocket Flows hears the type of your day')
      setApps(null); setTime(null); reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const sendNow = async () => {
    setBusy(true)
    try { const r = await api.post<Send>(`${V1}/outputs/flows/send`); toast(r.state === 'sent' ? `Sent: ${r.title}` : r.detail, r.state === 'sent' ? 'ok' : 'err'); reload() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const toggle = async (on: boolean) => { try { await api.put(`${V1}/outputs/flows`, { enabled: on }); reload() } catch (e) { toast((e as Error).message, 'err') } }
  const p = data.preview
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="zap" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">Day types for Pocket Flows</h2>
          <p className="muted">Each morning Insights names the type of your day before ({data.types.map(t => t.label.toLowerCase()).join(', ')}) and tells Pocket Flows, where a flow can start on it (trigger <code>{data.topic}</code>). Off until you approve when and which apps it may be worked out from. Only Tier A apps can be used: Health, Mail and other Tier B or C data never reach Flows, not even as a label. Pocket Core hands the day type only to Pocket Flows, and only once you switch on the link <b>Pocket Flows → Pocket Insights</b> (Read activity events) in Pocket Core.</p>
        </div>
        {o && <Switch checked={o.enabled} onChange={toggle} label={o.enabled ? 'On' : 'Off'} />}
      </div>
      {o && <div className={`callout ${o.enabled ? 'info' : ''}`}><Icon name={o.enabled ? 'check-circle' : 'info'} size={15} /><span>
        {o.enabled ? <>Approved {fmtDateTime(o.approved_at)}: every day at <b>{t0}</b>, next {o.next_at ? fmtDateTime(o.next_at) : '—'}, from {Object.keys(o.apps).map(a => data.scope.find(s => s.app === a)?.name || a).join(', ')}.</> : <>Switched off. Your approval is kept; switching it on again does not widen it.</>}
      </span>{o.enabled && <button type="button" className="btn primary sm" disabled={busy} onClick={sendNow}>Send yesterday's now</button>}</div>}

      <Card title="Yesterday, as it would be sent" sub={p.error ? p.error : `${p.date}: worked out from ${p.apps.length ? p.apps.map(a => data.scope.find(s => s.app === a)?.name || a).join(', ') : 'nothing yet'}`} actions={<TierBadge tier="A" />}>
        {p.error ? null : <div className="stack tight"><div><b>{p.label}</b></div>{p.reasons.length > 0 && <ul className="muted small">{p.reasons.map((r, i) => <li key={i}>{r}</li>)}</ul>}<p className="muted small">The same day with every app, Tier C included, is on <Link to="/analyses/day-types">Day types</Link> (it stays here).</p></div>}
      </Card>

      <Card title={o ? 'Your approval' : 'Approve'} sub="When, and which apps the day type may be worked out from.">
        <div className="stack">
          <div className="row wrap"><span className="small">Every day at</span><input type="time" value={tm} onChange={e => setTime(e.target.value)} style={{ width: 120 }} aria-label="Time" /><span className="muted small">(the type of the day before: by morning all its records are in)</span></div>
          <div className="stack tight">{data.scope.map(s => {
            const off = s.tier !== 'A'
            return (
              <label key={s.app} className={`check-row ${off ? 'muted' : ''}`}>
                <input type="checkbox" disabled={off} checked={!off && pick.includes(s.app)} onChange={e => setApps(e.target.checked ? [...pick, s.app] : pick.filter(a => a !== s.app))} />
                {s.name} <TierBadge tier={s.tier} />
                {!s.readable && <span className="muted small">not readable now</span>}
                {o && s.readable && !s.included && s.tier === 'A' && <span className="small warn-text">{s.why}</span>}
              </label>
            )
          })}</div>
          <div className="row">
            <button type="button" className="btn primary" disabled={busy || pick.length === 0 || !changed} onClick={approve}>{o ? 'Approve the change' : 'Approve'}</button>
            {o && <button type="button" className="btn ghost" onClick={() => setWithdraw(true)}>Withdraw the approval</button>}
          </div>
        </div>
      </Card>
      <SendList sends={data.sends} empty="Nothing sent yet." />
      {withdraw && <Confirm title="Withdraw the approval?" message="Pocket Flows hears nothing more. Day types already sent cannot be taken back; the flows they started are in Pocket Flows' runs." confirmLabel="Withdraw" onCancel={() => setWithdraw(false)} onConfirm={async () => {
        setWithdraw(false)
        try { await api.del(`${V1}/outputs/flows`); setApps(null); reload() } catch (e) { toast((e as Error).message, 'err') }
      }} />}
    </div>
  )
}
