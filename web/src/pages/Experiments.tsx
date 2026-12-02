// Self-experiments (plan 9.4): change one thing for a while and compare a
// daily outcome on the days you did with the days you did not, overall and
// by type of day. Framed by the generic analysis page (its result is the
// daily features and how many days have them).
import { useState } from 'react'
import { api, V1 } from '../lib/api'
import { appShort } from '../lib/insights'
import { fmtDate } from '../lib/format'
import type { WideResponse, WideRow } from '../lib/wide'
import { Icon } from '../components/icons'
import { TierBadge } from '../components/Readiness'
import { useOnChange } from '../components/Layout'
import { Card, Confirm, Field, Loading, Segmented, errMsg, useAsync, useToast } from '../pocket-ui/ui'
import { AnalysisBody } from './Analysis'

interface Feature { key: string; label: string; app: string; tier: string; linked: boolean }
interface Compare {
  type: string; label: string; n_exp: number; n_base: number; mean_exp: number | null; mean_base: number | null
  diff: number | null; effect: number | null; p: number | null; enough: boolean; say: string
}
interface Result { outcome: Feature; exp_from: string; exp_to: string; base_from: string; base_to: string; overall: Compare; by_type: Compare[] | null }
interface Experiment {
  id: number; name: string; change: string; outcome: string; mode: 'range' | 'alternate'; start: string; end: string
  baseline_start: string; baseline_end: string; tier?: string; linked?: boolean; result?: Result
}
interface ListResponse { experiments: Experiment[]; features: Feature[]; available: boolean; min_days: number; min_type_days: number }

const blank: Experiment = { id: 0, name: '', change: '', outcome: '', mode: 'range', start: '', end: '', baseline_start: '', baseline_end: '' }

export default function Experiments() {
  const frame = useAsync(() => api.get<WideResponse>(`${V1}/analyses/experiments`), [])
  const list = useAsync(() => api.get<ListResponse>(`${V1}/experiments`), [])
  const patterns = useAsync(() => api.get<WideResponse>(`${V1}/analyses/patterns`).catch(() => null), [])
  const reload = () => { frame.reload(); list.reload() }
  useOnChange(reload)
  if (frame.error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{frame.error}</span></div>
  if (!frame.data) return <Loading />
  return (
    <AnalysisBody data={frame.data} reload={reload}>
      {list.error && <div className="callout danger"><Icon name="alert" size={15} /><span>{list.error}</span></div>}
      {list.data ? <Runner data={list.data} patterns={patterns.data?.available ? patterns.data.rows.filter(r => r.section === 'patterns') : []} reload={list.reload} /> : !list.error && <Loading />}
    </AnalysisBody>
  )
}

function Runner({ data, patterns, reload }: { data: ListResponse; patterns: WideRow[]; reload: () => void }) {
  const [edit, setEdit] = useState<Experiment | null>(null)
  const features = data.features.filter(f => f.linked)
  const start = (e: Experiment) => setEdit(e)
  return (
    <div className="stack">
      {edit ? <ExperimentForm e={edit} features={features} onDone={() => { setEdit(null); reload() }} onCancel={() => setEdit(null)} />
        : <div className="row"><button type="button" className="btn primary" onClick={() => start({ ...blank, outcome: features[0]?.key || '' })}><Icon name="plus" size={15} />New experiment</button></div>}
      {!edit && patterns.length > 0 && (
        <Card title="Patterns worth testing" sub="From Patterns worth testing: pick one to turn into an experiment.">
          <div className="stack">{patterns.slice(0, 3).map((p, i) => (
            <div key={i} className="row">
              <span className="grow">{String(p.title)}</span>
              <button type="button" className="btn sm" onClick={() => start({ ...blank, name: String(p.title), change: `More ${String(p.a).split(',')[0].toLowerCase()}`, outcome: String(p.b_key) })}>Test this</button>
            </div>
          ))}</div>
        </Card>
      )}
      {data.experiments.length === 0 && !edit && <p className="muted">No experiments yet. Change one thing for at least {data.min_days} days and see whether an outcome moves.</p>}
      {data.experiments.map(e => <ExperimentCard key={e.id} e={e} onEdit={() => setEdit(e)} onDeleted={reload} />)}
    </div>
  )
}

function ExperimentForm({ e, features, onDone, onCancel }: { e: Experiment; features: Feature[]; onDone: () => void; onCancel: () => void }) {
  const { toast } = useToast()
  const [f, setF] = useState<Experiment>(e)
  const [busy, setBusy] = useState(false)
  const set = (p: Partial<Experiment>) => setF(x => ({ ...x, ...p }))
  const save = async () => {
    setBusy(true)
    const body = { name: f.name, change: f.change, outcome: f.outcome, mode: f.mode, start: f.start, end: f.end, baseline_start: f.baseline_start, baseline_end: f.baseline_end }
    try {
      if (f.id) await api.put(`${V1}/experiments/${f.id}`, body)
      else await api.post(`${V1}/experiments`, body)
      toast('Saved')
      onDone()
    } catch (err) { toast(errMsg(err), 'err') } finally { setBusy(false) }
  }
  return (
    <Card title={f.id ? 'Change the experiment' : 'New experiment'}>
      <div className="stack">
        <Field label="Name"><input className="input" value={f.name} onChange={x => set({ name: x.target.value })} placeholder="Walk at lunch" /></Field>
        <Field label="What you change"><textarea className="input" rows={2} value={f.change} onChange={x => set({ change: x.target.value })} placeholder="A 20-minute walk after lunch" /></Field>
        <Field label="Outcome" help="A daily feature from a linked app. The result keeps that app's privacy tier.">
          <select value={f.outcome} onChange={x => set({ outcome: x.target.value })} aria-label="Outcome">
            {features.map(o => <option key={o.key} value={o.key}>{o.label} ({appShort(o.app)}, tier {o.tier})</option>)}
          </select>
        </Field>
        <Field label="Days" group>
          <Segmented<'range' | 'alternate'> value={f.mode} onChange={m => set({ mode: m })} options={[{ value: 'range', label: 'Every day' }, { value: 'alternate', label: 'Every other day' }]} label="Days" />
        </Field>
        <div className="row">
          <Field label="From"><input className="input" type="date" value={f.start} onChange={x => set({ start: x.target.value })} /></Field>
          <Field label="To"><input className="input" type="date" value={f.end} onChange={x => set({ end: x.target.value })} /></Field>
        </div>
        <details>
          <summary className="small">Baseline (optional)</summary>
          <p className="muted small">{f.mode === 'range' ? 'Without one, the same number of days right before the start (at least 14) is the baseline.' : 'Without one, the days in between are the baseline.'}</p>
          <div className="row">
            <Field label="From"><input className="input" type="date" value={f.baseline_start} onChange={x => set({ baseline_start: x.target.value })} /></Field>
            <Field label="To"><input className="input" type="date" value={f.baseline_end} onChange={x => set({ baseline_end: x.target.value })} /></Field>
          </div>
        </details>
        <div className="row">
          <button type="button" className="btn primary" disabled={busy} onClick={save}>Save</button>
          <button type="button" className="btn" onClick={onCancel}>Cancel</button>
        </div>
      </div>
    </Card>
  )
}

const n1 = (v: number | null) => (v === null ? '—' : Math.abs(v) >= 100 ? Math.round(v).toLocaleString() : v.toFixed(1))
const pSay = (p: number | null) => (p === null ? '—' : p < 0.001 ? '< 0.1 %' : `${(p * 100).toFixed(p < 0.01 ? 1 : 0)} %`)

function ExperimentCard({ e, onEdit, onDeleted }: { e: Experiment; onEdit: () => void; onDeleted: () => void }) {
  const { toast } = useToast()
  const [ask, setAsk] = useState(false)
  const r = e.result
  const del = async () => {
    setAsk(false)
    try { await api.del(`${V1}/experiments/${e.id}`); onDeleted() } catch (err) { toast(errMsg(err), 'err') }
  }
  return (
    <Card title={<>{e.name} {e.tier && <TierBadge tier={e.tier} />}</>}
      sub={`${e.mode === 'alternate' ? 'Every other day' : 'Every day'}, ${fmtDate(e.start)} to ${fmtDate(e.end)}${r ? ` · baseline ${fmtDate(r.base_from)} to ${fmtDate(r.base_to)}` : ''}`}
      actions={<>
        <button type="button" className="btn ghost icon-only" onClick={onEdit} aria-label="Change"><Icon name="edit" size={15} /></button>
        <button type="button" className="btn ghost icon-only" onClick={() => setAsk(true)} aria-label="Delete"><Icon name="trash" size={15} /></button>
      </>}>
      <div className="stack">
        {e.change && <p>{e.change}</p>}
        {!e.linked ? <p className="muted">The outcome's app is not linked or readable now, so there is nothing to compare.</p>
          : !r ? <p className="muted">The daily features were not built; see Models.</p>
            : <>
              <p className={r.overall.enough ? '' : 'muted'}>{r.overall.say}</p>
              {r.by_type && r.by_type.length > 0 && (
                <div className="card flush"><table className="wide-table">
                  <thead><tr><th>Type of day</th><th className="num">Days with / without</th><th className="num">With</th><th className="num">Without</th><th className="num">Effect</th><th className="num">Chance</th></tr></thead>
                  <tbody>{r.by_type.map(c => (
                    <tr key={c.type} title={c.say}>
                      <td className="wt-title">{c.label}{!c.enough && <div className="muted small">too few days</div>}</td>
                      <td className="wt-cell num tnum">{c.n_exp} / {c.n_base}</td>
                      <td className="wt-cell num tnum">{n1(c.mean_exp)}</td>
                      <td className="wt-cell num tnum">{n1(c.mean_base)}</td>
                      <td className="wt-cell num tnum">{c.effect === null ? '—' : (c.effect >= 0 ? '+' : '−') + Math.abs(c.effect).toFixed(1)}</td>
                      <td className="wt-cell num tnum">{pSay(c.p)}</td>
                    </tr>
                  ))}</tbody>
                </table></div>
              )}
              <p className="muted small">{r.outcome.label} from {appShort(r.outcome.app)}. Effect: the difference in standard deviations. Chance: how often shuffling the days gives a gap this large. One experiment shows what happened on these days, not why.</p>
            </>}
      </div>
      {ask && <Confirm title="Delete this experiment?" message="Only its definition is kept; your records stay as they are." onConfirm={del} onCancel={() => setAsk(false)} confirmLabel="Delete" />}
    </Card>
  )
}
