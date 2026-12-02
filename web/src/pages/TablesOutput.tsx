// Analyses kept in Pocket Tables: off until you approve which analyses and
// when; Insights keeps them in a base of its own there, Tier A only.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { appShort } from '../lib/insights'
import { ago, fmtDateTime } from '../lib/format'
import { Icon } from '../components/icons'
import { TierBadge } from '../components/Readiness'
import { Card, Confirm, Loading, Switch, useAsync, useToast } from '../pocket-ui/ui'

type Output = { id: number; schedule: string; apps: Record<string, string>; enabled: boolean; approved_at: string; next_at: string }
type Part = { id: string; name: string; area: string; tier: string; apps: string[]; chosen: boolean; included: boolean; why?: string; table_id?: number }
export type Send = { id: number; period: string; trigger: string; at: string; state: 'sent' | 'failed' | 'skipped'; title: string; url: string; apps: string[]; tier: string; detail: string }
type Data = { output: Output | null; config: { analyses?: string[]; base_id?: number }; rows: number; parts: Part[]; sends: Send[]; destination: { on: boolean; why: string } }

export default function TablesOutput() {
  const { toast } = useToast()
  const { data, error, reload } = useAsync(() => api.get<Data>(`${V1}/outputs/tables`), [])
  const [pick, setPick] = useState<string[] | null>(null)
  const [time, setTime] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [withdraw, setWithdraw] = useState(false)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const o = data.output
  const t0 = (o?.schedule || 'daily 06:30').split(' ')[1]
  const chosen = pick ?? (data.config.analyses || [])
  const tm = time ?? t0
  const changed = !o || tm !== t0 || chosen.slice().sort().join() !== (data.config.analyses || []).slice().sort().join()
  const approve = async () => {
    setBusy(true)
    try {
      await api.put(`${V1}/outputs/tables`, { analyses: chosen, time: tm, enabled: true })
      toast('Approved: these analyses are kept in Pocket Tables')
      setPick(null); setTime(null); reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const sendNow = async () => {
    setBusy(true)
    try {
      const r = await api.post<Send>(`${V1}/outputs/tables/send`)
      toast(r.state === 'sent' ? <>Pocket Tables is up to date{r.url ? <> · <a href={r.url} target="_blank" rel="noopener noreferrer">open</a></> : null}</> : r.detail, r.state === 'sent' ? 'ok' : 'err')
      reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const toggle = async (on: boolean) => { try { await api.put(`${V1}/outputs/tables`, { enabled: on }); reload() } catch (e) { toast((e as Error).message, 'err') } }
  const last = data.sends.find(s => s.state === 'sent')
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="grid" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">Analyses in Pocket Tables</h2>
          <p className="muted">Keep the analyses you choose in Pocket Tables, to look at them on your phone. Insights makes a base of its own there and only ever changes the rows it put in it. Off until you approve which analyses and when. Pocket AI may read Pocket Tables in detail, so only analyses whose result is Tier A go there.</p>
        </div>
        {o && <Switch checked={o.enabled} onChange={toggle} label={o.enabled ? 'On' : 'Off'} />}
      </div>
      {!data.destination.on && <div className="callout warn"><Icon name="lock" size={15} /><span>The link <b>Pocket Insights → Pocket Tables</b> (keep a base of its own) is not on: {data.destination.why}. Switch it on in Pocket Core (Settings → Apps acting for me); until then nothing is sent.</span></div>}
      {o && <div className={`callout ${o.enabled ? 'info' : ''}`}><Icon name={o.enabled ? 'check-circle' : 'info'} size={15} /><span>
        {o.enabled ? <>Approved {fmtDateTime(o.approved_at)}: every day at <b>{t0}</b>, next {o.next_at ? fmtDateTime(o.next_at) : '—'}. {data.rows.toLocaleString()} rows in Pocket Tables{last?.url ? <> · <a href={last.url} target="_blank" rel="noopener noreferrer">open the base</a></> : null}.</> : <>Switched off. Your approval is kept; switching it on again does not widen it.</>}
      </span>{o.enabled && <button type="button" className="btn primary sm" disabled={busy || !data.destination.on} onClick={sendNow}>Bring up to date now</button>}</div>}

      <Card title={o ? 'Your approval' : 'Choose and approve'} sub="Which analyses, and when each day. An analysis that starts reading another app, or an app whose tier was loosened, is not sent until you approve again.">
        <div className="stack">
          <div className="row wrap"><span className="small">Every day at</span><input type="time" value={tm} onChange={e => setTime(e.target.value)} style={{ width: 120 }} aria-label="Time" /></div>
          <div className="stack tight">{data.parts.map(p => {
            const off = p.tier !== 'A'
            return (
              <label key={p.id} className={`check-row ${off ? 'muted' : ''}`}>
                <input type="checkbox" disabled={off && !chosen.includes(p.id)} checked={chosen.includes(p.id)} onChange={e => setPick(e.target.checked ? [...chosen, p.id] : chosen.filter(x => x !== p.id))} />
                <Link to={`/analyses/${p.id}`}>{p.name}</Link> <TierBadge tier={p.tier} />
                {p.apps.length > 0 && <span className="muted small">{p.apps.map(appShort).join(', ')}</span>}
                {(p.chosen || off) && p.why && p.why !== 'not chosen' && <span className="small warn-text">{p.why}</span>}
              </label>
            )
          })}</div>
          <div className="row">
            <button type="button" className="btn primary" disabled={busy || chosen.length === 0 || !changed} onClick={approve}>{o ? 'Approve the change' : 'Approve'}</button>
            {o && <button type="button" className="btn ghost" onClick={() => setWithdraw(true)}>Withdraw the approval</button>}
          </div>
        </div>
      </Card>

      <SendList sends={data.sends} empty="Nothing sent yet." />
      {withdraw && <Confirm title="Withdraw the approval?" message="Nothing more is sent, and Insights removes the rows it put in Pocket Tables (the base itself stays; delete it there if you like)." confirmLabel="Withdraw and remove" onCancel={() => setWithdraw(false)} onConfirm={async () => {
        setWithdraw(false)
        try { await api.del(`${V1}/outputs/tables?remove=1`); setPick(null); reload() } catch (e) { toast((e as Error).message, 'err') }
      }} />}
    </div>
  )
}

export function SendList({ sends, empty }: { sends: Send[]; empty: string }) {
  return (
    <Card title="Sent so far" sub="Every time Insights sent something, what it carried and how it went." flush>
      {sends.length === 0 ? <p className="muted pad">{empty}</p> : <table className="table compact"><tbody>{sends.map(s => (
        <tr key={s.id}>
          <td className="nowrap muted">{ago(s.at)}</td>
          <td>{s.url ? <a href={s.url} target="_blank" rel="noopener noreferrer">{s.title}</a> : s.title}<div className="muted small">{s.trigger === 'schedule' ? 'on schedule' : 'by hand'}{s.apps.length ? ' · ' + s.apps.map(appShort).join(', ') : ''}{s.detail ? ' · ' + s.detail : ''}</div></td>
          <td className="nowrap"><span className={`ready-chip ${s.state === 'sent' ? 'ok' : s.state === 'failed' ? 'off' : 'warn'}`}><span className={`dot ${s.state === 'sent' ? 'ok' : s.state === 'failed' ? 'off' : 'warn'}`} />{s.state}</span></td>
        </tr>
      ))}</tbody></table>}
    </Card>
  )
}
