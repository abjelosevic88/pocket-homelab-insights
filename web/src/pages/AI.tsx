// Pocket AI: off until switched on; each AI connection allowed by name, for
// a provider and a scope (tiers and apps); what each measure would be
// answered with now; every question asked.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { appShort } from '../lib/insights'
import { ago, fmtDateTime } from '../lib/format'
import { Icon } from '../components/icons'
import { TierBadge } from '../components/Readiness'
import { Card, Field, Loading, Modal, Segmented, Switch, useAsync, useToast } from '../pocket-ui/ui'

type Consent = { client_id: string; client_name: string; provider: string; location: 'server' | 'outside'; tiers: 'A' | 'AB'; apps: Record<string, string>; min_group: number; created_at: string; stale: string[] }
type Pending = { client_id: string; client_name: string; why: string; asks: number; first_at: string; last_at: string }
type LogRow = { id: number; at: string; client_name: string; tool: string; asked: string; outcome: string; mode?: string; detail?: string }
type AppRow = { app: string; name: string; tier: string; readable: boolean }
type MeasureRow = { id: string; name: string; doc: string; mode: string; tier?: string; apps?: string[]; groups?: string[]; why?: string; view: string }
type AIData = { enabled: boolean; consents: Consent[]; pending: Pending[]; log: LogRow[]; apps: AppRow[]; measures: MeasureRow[]; meaning: Record<string, string>; min_group_default: number; core_tools: string[] }

const MODE: Record<string, [string, string]> = { details: ['Details and record links', 'ok'], totals: ['Approved totals only', 'warn'], unavailable: ['Not given to AI', 'off'] }

// a first guess of who runs the model behind a connection's name; the person confirms it
function guessProvider(name: string): string {
  const n = name.toLowerCase()
  if (n.includes('claude')) return 'Anthropic'
  if (n.includes('codex') || n.includes('openai') || n.includes('chatgpt')) return 'OpenAI'
  if (n.includes('gemini')) return 'Google'
  return ''
}

export default function AI() {
  const { toast } = useToast()
  const { data, error, reload } = useAsync(() => api.get<AIData>(`${V1}/ai`), [])
  const [edit, setEdit] = useState<{ id: string; name: string; c?: Consent } | null>(null)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const toggle = async (on: boolean) => {
    try { await api.put(`${V1}/ai`, { enabled: on }); toast(on ? 'AI is on for the connections you allow' : 'AI is off'); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const withdraw = async (c: Consent) => {
    try { await api.del(`${V1}/ai/consents/${encodeURIComponent(c.client_id)}`); toast(`${c.client_name} may no longer ask`); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const dismiss = async (p: Pending) => {
    try { await api.del(`${V1}/ai/pending/${encodeURIComponent(p.client_id)}`); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="sparkles" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">Pocket AI</h2>
          <p className="muted">An assistant connected to Pocket Core can ask Insights fixed measures (spending, hours, car costs…), never run its own queries. It sees only what you allow here, per connection: Tier A apps in detail with links to the records, Tier B apps as approved totals of whole months, Tier C apps never.</p>
        </div>
        <Switch checked={data.enabled} onChange={toggle} label={data.enabled ? 'AI on' : 'AI off'} />
      </div>
      {!data.enabled && <div className="callout info"><Icon name="lock" size={15} /><span className="grow">AI is off: no assistant gets anything from Insights{data.consents.length ? ', not even the connections you allowed below' : ''}. Every view works without it.</span><button type="button" className="btn primary sm" onClick={() => toggle(true)}>Switch AI on</button></div>}

      {data.pending.length > 0 && <Card title="Asking, not allowed" sub="AI connections that asked Insights something. Nothing was answered.">
        {data.pending.map(p => (
          <div key={p.client_id} className="ai-row">
            <div className="grow">
              <b>{p.client_name}</b> <span className="muted small">asked {p.asks === 1 ? 'once' : `${p.asks} times`}, last {ago(p.last_at)}</span>
              <div className="muted small">{p.why}</div>
            </div>
            <button type="button" className="btn primary sm" onClick={() => setEdit({ id: p.client_id, name: p.client_name })}>Allow…</button>
            <button type="button" className="btn ghost sm" onClick={() => dismiss(p)}>Ignore</button>
          </div>
        ))}
      </Card>}

      <Card title="Allowed connections" sub="Each for one provider and a scope you chose.">
        {data.consents.length === 0 ? <p className="muted">None yet. Connect an assistant to Pocket Core (Core → AI connections), ask it something about Insights, and it shows up above to be allowed.</p> :
          data.consents.map(c => (
            <div key={c.client_id} className="ai-row">
              <div className="grow">
                <b>{c.client_name}</b> <span className="muted small">· {c.provider}, {c.location === 'server' ? 'on this server' : 'an outside provider'} · since {fmtDateTime(c.created_at)}</span>
                <div className="small">{c.tiers === 'AB' ? 'Tier A details and Tier B approved totals' : 'Tier A details only'} · groups of at least {c.min_group} · {Object.entries(c.apps).sort().map(([a, t]) => `${appShort(a)} (${t})`).join(', ')}</div>
                {c.stale.length > 0 && <div className="small warn-text"><Icon name="alert" size={13} /> {c.stale.map(appShort).join(', ')} {c.stale.length === 1 ? 'has' : 'have'} a looser tier now than when you allowed this: it is not answered until you allow it again.</div>}
              </div>
              <button type="button" className="btn sm" onClick={() => setEdit({ id: c.client_id, name: c.client_name, c })}>Change…</button>
              <button type="button" className="btn ghost sm" onClick={() => withdraw(c)}>Withdraw</button>
            </div>
          ))}
      </Card>

      <Card title="Measures an assistant may ask for" sub="How each would be answered now, from the tiers of what it reads (Settings → Privacy). A connection gets less when you allowed it less." flush>
        <table className="table compact"><tbody>{data.measures.map(m => {
          const [label, tone] = MODE[m.mode] || MODE.unavailable
          return (
            <tr key={m.id}>
              <td><b>{m.name}</b><div className="muted small">{m.doc}</div></td>
              <td className="nowrap">{m.tier && <TierBadge tier={m.tier} />}</td>
              <td><span className={`ready-chip ${tone}`}><span className={`dot ${tone}`} />{label}</span>{m.why && <div className="muted small">{m.why}</div>}{m.groups && m.groups.length > 0 && <div className="muted small">split by {m.groups.join(', ')}</div>}</td>
            </tr>
          )
        })}</tbody></table>
      </Card>

      <Card title="What was asked" sub="Every question, answered or not; never the numbers given." flush>
        {data.log.length === 0 ? <p className="muted pad">Nothing yet.</p> : <table className="table compact"><thead><tr><th>When</th><th>Connection</th><th>Asked</th><th>Outcome</th></tr></thead><tbody>
          {data.log.map(l => <tr key={l.id}>
            <td className="nowrap muted">{ago(l.at)}</td>
            <td>{l.client_name}</td>
            <td><code className="small">{l.tool}{l.asked ? ' ' + decodeURIComponent(l.asked.replace(/\+/g, ' ')) : ''}</code></td>
            <td>{l.outcome === 'answered' ? <span className="small">{l.mode === 'totals' ? 'totals' : 'answered'}</span> : <span className="small muted" title={l.detail}>{l.outcome}{l.detail ? `: ${l.detail}` : ''}</span>}</td>
          </tr>)}
        </tbody></table>}
      </Card>

      <p className="muted small">The assistant's tools in Pocket Core: {data.core_tools.map(t => <code key={t}>{t} </code>)}. Insights logs each question and the outcome, never the numbers it gave.</p>
      {edit && <ConsentModal data={data} id={edit.id} name={edit.name} current={edit.c} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); reload() }} />}
    </div>
  )
}

function ConsentModal({ data, id, name, current, onClose, onSaved }: { data: AIData; id: string; name: string; current?: Consent; onClose: () => void; onSaved: () => void }) {
  const { toast } = useToast()
  const [provider, setProvider] = useState(current?.provider || guessProvider(name))
  const [location, setLocation] = useState<'outside' | 'server'>(current?.location || 'outside')
  const [tiers, setTiers] = useState<'A' | 'AB'>(current?.tiers || 'A')
  const usable = data.apps.filter(a => a.readable && a.tier !== 'C')
  const [apps, setApps] = useState<string[]>(current ? Object.keys(current.apps).filter(a => usable.some(u => u.app === a)) : usable.filter(a => a.tier === 'A').map(a => a.app))
  const [minGroup, setMinGroup] = useState(current?.min_group || data.min_group_default)
  const [busy, setBusy] = useState(false)
  const pick = (app: string, on: boolean) => setApps(on ? [...apps, app] : apps.filter(a => a !== app))
  const chosen = apps.filter(a => usable.some(u => u.app === a && (u.tier === 'A' || tiers === 'AB')))
  const save = async () => {
    setBusy(true)
    try {
      await api.post(`${V1}/ai/consents`, { client_id: id, provider, location, tiers, apps: chosen, min_group: minGroup })
      toast(`${name} may ask`)
      onSaved()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={`Allow ${name}`} onClose={onClose} footer={<>
      <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
      <button type="button" className="btn primary" disabled={busy || !provider.trim() || chosen.length === 0} onClick={save}>Allow</button>
    </>}>
      <div className="stack">
        <p className="muted small">Your consent covers this connection, the provider you name and the scope you choose. If the connection's name changes, an app's tier loosens, or you want more, you are asked again.</p>
        <Field label="Who runs the model" help="The company whose model reads the answers (for Claude Code: Anthropic; for Codex: OpenAI), or a model on this server.">
          <input value={provider} onChange={e => setProvider(e.target.value)} placeholder="Anthropic" />
        </Field>
        <Field label="Where it runs">
          <Segmented value={location} onChange={setLocation} options={[{ value: 'outside', label: 'An outside provider' }, { value: 'server', label: 'On this server' }]} />
        </Field>
        <Field label="What it may see" help="Tier C apps never go to any AI model, whatever you choose here.">
          <Segmented value={tiers} onChange={setTiers} options={[{ value: 'A', label: 'Tier A details' }, { value: 'AB', label: 'and Tier B totals' }]} />
        </Field>
        <Field label="Apps" group>
          {usable.length === 0 && <p className="muted small">No linked app can go to AI.</p>}
          {usable.map(a => {
            const off = a.tier === 'B' && tiers !== 'AB'
            return (
              <label key={a.app} className={`check-row ${off ? 'muted' : ''}`}>
                <input type="checkbox" disabled={off} checked={!off && apps.includes(a.app)} onChange={e => pick(a.app, e.target.checked)} />
                {a.name} <TierBadge tier={a.tier} /> <span className="muted small">{data.meaning[a.tier]}</span>
              </label>
            )
          })}
          {data.apps.some(a => a.tier === 'C') && <p className="muted small">Not offered (Tier C): {data.apps.filter(a => a.tier === 'C').map(a => a.name).join(', ')}.</p>}
        </Field>
        {tiers === 'AB' && <Field label="Smallest Tier B group" help="A Tier B total is given only for groups of at least this many records and, where records have people (payees, clients, places), this many people.">
          <input type="number" min={3} max={100} value={minGroup} onChange={e => setMinGroup(Number(e.target.value) || 5)} style={{ width: 90 }} />
        </Field>}
        <p className="muted small">Measures read across apps (spending reads Places for the visit a payment was made at). A measure whose apps are not all allowed is not answered. <Link to="/settings/privacy" onClick={onClose}>Tiers</Link></p>
      </div>
    </Modal>
  )
}
