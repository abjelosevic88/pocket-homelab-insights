// One wider analysis, drawn from its declaration: tiles, charts and its
// rows by section, each row opening the records it is made of.
import { useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { asOf, canOpen, appShort } from '../lib/insights'
import { fmtCell, tileValue, type WideAnalysis, type WideChart, type WideResponse, type WideRow, type WideSetting } from '../lib/wide'
import { Icon } from '../components/icons'
import { Bars, HBars, LineChart, Scatter } from '../components/Chart'
import { ReadinessCard, ReadinessNotes, TierBadge } from '../components/Readiness'
import { useOnChange } from '../components/Layout'
import { Empty, Loading, Tabs, errMsg, useAsync, useToast } from '../pocket-ui/ui'

export default function Analysis() {
  const { id = '' } = useParams()
  const { data, error, reload } = useAsync(() => api.get<WideResponse>(`${V1}/analyses/${id}`), [id])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return <AnalysisBody data={data} reload={reload} />
}

/** The page of one analysis (also used by analyses with a page of their own, around their controls). */
export function AnalysisBody({ data, reload, children }: { data: WideResponse; reload: () => void; children?: React.ReactNode }) {
  const a = data.analysis
  const [sp, setSp] = useSearchParams()
  const sections = a.sections.length ? a.sections : [{ key: '', title: '' }]
  const present = sections.filter(s => !s.key || data.rows.some(r => r.section === s.key))
  const sec = sp.get('s') || present[0]?.key || ''
  const setSec = (s: string) => { const n = new URLSearchParams(sp); n.set('s', s); setSp(n, { replace: true }) }
  const rows = sec ? data.rows.filter(r => r.section === sec) : data.rows
  const curSec = sections.find(s => s.key === sec)
  return (
    <div className="stack loose">
      <div className="home-head">
        <div className="grow">
          <h2 className="home-title">{a.name} <TierBadge tier={data.tier} /></h2>
          <p className="muted">{data.sources.map(s => `${appShort(s.app)} as of ${asOf(s.as_of)}${s.stale ? ' (the last pull failed)' : ''}`).join(' · ') || 'Nothing read yet'} · <Link to="/analyses">All analyses</Link></p>
        </div>
      </div>
      <p>{a.doc}</p>
      {!data.available ? <>
        {data.failed && <div className="callout danger"><Icon name="alert" size={15} /><span>Not shown: a check failed ({data.failed}).</span></div>}
        <ReadinessCard r={data.readiness} />
      </> : <>
        <ReadinessNotes r={data.readiness} />
        {a.caveat && <div className="callout"><Icon name="info" size={15} /><span>{a.caveat}</span></div>}
        {children}
        {a.tiles.length > 0 && <div className="kpis">{a.tiles.map(t => {
          const v = tileValue(t, data.rows)
          return <div key={t.label} className="kpi" title={t.note}><span className="kpi-l">{t.label}</span><span className="kpi-v tnum">{v === null ? '—' : fmtCell(t.kind, v, data.currency) || '0'}</span></div>
        })}</div>}
        {a.charts.length > 0 && <div className={a.charts.length > 1 ? 'two-col' : ''}>{a.charts.map((c, i) => <ChartCard key={i} c={c} rows={data.rows} currency={data.currency} />)}</div>}
        {present.length > 1 && <Tabs<string> value={sec} onChange={setSec} tabs={present.map(s => ({ id: s.key, label: `${s.title} (${data.rows.filter(r => r.section === s.key).length})` }))} />}
        {curSec?.doc && <p className="muted small">{curSec.doc}</p>}
        {rows.length ? <RowList a={a} rows={rows} currency={data.currency} sec={sec} onSaved={reload} /> : <Empty title="Nothing here yet" icon="inbox">{data.readiness.missing}</Empty>}
        {data.total > data.rows.length && <p className="muted small">The first {data.rows.length} of {data.total.toLocaleString()} rows are shown; the notebooks have them all (table <code>an_{a.id.replace(/-/g, '_')}</code>).</p>}
        <TopSettings a={a} onSaved={reload} />
      </>}
      <details className="card"><summary className="card-head"><h3>How it is worked out</h3></summary><div className="card-body stack">
        <p>{a.method}</p>
        <p className="muted small">Reads {[...a.apps, ...a.optional].map(appShort).join(', ') || 'nothing yet'}{data.apps_used.length ? `; this time ${data.apps_used.map(appShort).join(', ')}` : ''}. Its privacy tier is the strictest of those apps' tiers. In the notebooks as <code>an_{a.id.replace(/-/g, '_')}</code>.</p>
      </div></details>
    </div>
  )
}

function ChartCard({ c, rows, currency }: { c: WideChart; rows: WideRow[]; currency: string }) {
  const rs = c.section ? rows.filter(r => r.section === c.section) : rows
  const val = (r: WideRow, k: string) => Number(r[k] ?? 0) || 0
  const fmt = (v: number) => fmtCell(c.y_kind, v, currency)
  let body: React.ReactNode = null
  if (c.kind === 'hbar') {
    const items = [...rs].sort((p, q) => val(q, c.y) - val(p, c.y)).slice(0, c.top || 12).map(r => ({ label: String(r[c.x] ?? ''), value: val(r, c.y) }))
    body = <HBars items={items} format={fmt} />
  } else if (c.kind === 'bars') {
    body = <Bars items={rs.slice(-(c.top || 24)).map(r => ({ label: String(r[c.x] ?? ''), value: val(r, c.y) }))} format={fmt} height={150} />
  } else if (c.kind === 'line') {
    body = <LineChart points={rs.map(r => ({ x: String(r[c.x] ?? ''), y: r[c.y] === null || r[c.y] === undefined ? null : val(r, c.y) }))} format={fmt} height={180} xFormat={x => x} />
  } else if (c.kind === 'scatter') {
    body = <Scatter points={rs.map(r => ({ x: val(r, c.x), y: val(r, c.y), label: String(r.title ?? '') }))} xLabel={c.x} yLabel={c.y} />
  } else if (c.kind === 'heat') {
    body = <Heat rows={rs} c={c} fmt={fmt} />
  }
  return <div className="card"><div className="card-head"><h3>{c.title}</h3></div><div className="card-body">{body}</div></div>
}

/** A grid: one row per value of y, one column per value of x, shaded by v. */
function Heat({ rows, c, fmt }: { rows: WideRow[]; c: WideChart; fmt: (v: number) => string }) {
  const xs = [...new Set(rows.map(r => String(r[c.x])))]
  const ys = [...new Set(rows.map(r => String(r[c.y])))]
  const at = new Map(rows.map(r => [`${r[c.x]}|${r[c.y]}`, Number(r[c.v || 'value'] ?? 0) || 0]))
  const top = Math.max(1, ...at.values())
  return (
    <div className="heat-wrap"><table className="heat"><thead><tr><th />{xs.map(x => <th key={x}>{x}</th>)}</tr></thead><tbody>
      {ys.map(y => <tr key={y}><th>{y}</th>{xs.map(x => {
        const v = at.get(`${x}|${y}`) || 0
        return <td key={x} title={`${y} ${x}: ${fmt(v)}`} style={{ background: v ? `color-mix(in srgb, var(--accent) ${Math.round(12 + 80 * v / top)}%, transparent)` : undefined }} />
      })}</tr>)}
    </tbody></table></div>
  )
}

function RowList({ a, rows, currency, sec, onSaved }: { a: WideAnalysis; rows: WideRow[]; currency: string; sec: string; onSaved: () => void }) {
  const cols = a.columns.filter(c => c.key !== 'title')
  const titleCol = a.columns.find(c => c.key === 'title')
  const rowSettings = (a.settings || []).filter(s => s.per_row && (!s.section || s.section === sec))
  return (
    <div className="card flush"><table className="wide-table">
      <thead><tr>
        <th>{titleCol?.label || 'What'}</th>
        {cols.filter(c => !c.wide).map(c => <th key={c.key} className={c.kind === 'text' || c.kind === 'tags' ? '' : 'num'}>{c.label}</th>)}
        {rowSettings.map(s => <th key={s.key}>{s.label}</th>)}
      </tr></thead>
      <tbody>{rows.map((r, i) => {
        const cur = (r.currency as string) || currency
        const title = String(r.title ?? '') || '—'
        return (
          <tr key={i}>
            <td className="wt-title">
              <div>{r.url && canOpen(r.url) ? <a href={r.url} target="_blank" rel="noreferrer">{title}</a> : title}</div>
              {cols.filter(c => c.wide).map(c => { const v = fmtCell(c.kind, r[c.key], cur); return v ? <div key={c.key} className="muted small">{v}</div> : null })}
              {cols.filter(c => !c.wide).map(c => { const v = fmtCell(c.kind, r[c.key], cur); return v ? <div key={c.key} className="muted small wt-phone">{c.label}: {v}</div> : null })}
              {r.refs && r.refs.length > 0 && <div className="wt-refs">{r.refs.slice(0, 8).map((f, j) => f.url && canOpen(f.url)
                ? <a key={j} href={f.url} target="_blank" rel="noreferrer" className="chip small">{appShort(f.app)}: {f.label}</a>
                : <span key={j} className="chip small">{appShort(f.app)}: {f.label}</span>)}{r.refs.length > 8 && <span className="muted small"> +{r.refs.length - 8}</span>}</div>}
            </td>
            {cols.filter(c => !c.wide).map(c => <td key={c.key} className={`wt-cell ${c.kind === 'text' || c.kind === 'tags' ? '' : 'num tnum'}`}>{fmtCell(c.kind, r[c.key], cur)}</td>)}
            {rowSettings.map(s => <td key={s.key} className="wt-cell"><RowSetting a={a} s={s} row={String(r[s.per_row!] ?? '')} onSaved={onSaved} /></td>)}
          </tr>
        )
      })}</tbody>
    </table></div>
  )
}

function useSettings(a: WideAnalysis) {
  return useAsync(() => (a.settings?.length ? api.get<{ values: Record<string, string> }>(`${V1}/analyses/${a.id}/settings`) : Promise.resolve({ values: {} as Record<string, string> })), [a.id])
}

function SettingInput({ a, s, row, value, onSaved }: { a: WideAnalysis; s: WideSetting; row: string; value: string; onSaved: () => void }) {
  const { toast } = useToast()
  const [v, setV] = useState(value)
  const save = async () => {
    if (v === value) return
    try { await api.put(`${V1}/analyses/${a.id}/settings`, { key: s.key, row, value: v }); toast('Saved; the analysis is worked out again'); onSaved() } catch (e) { toast(errMsg(e), 'err') }
  }
  if (s.kind === 'bool') return <input type="checkbox" checked={v === 'true'} onChange={e => { setV(e.target.checked ? 'true' : ''); }} onBlur={save} aria-label={s.label} />
  return <input className="input sm" style={{ maxWidth: 110 }} type={s.kind === 'date' ? 'date' : s.kind === 'text' ? 'text' : 'number'} value={v} onChange={e => setV(e.target.value)} onBlur={save} onKeyDown={e => { if (e.key === 'Enter') (e.target as HTMLInputElement).blur() }} aria-label={s.label} title={s.doc} />
}

function RowSetting({ a, s, row, onSaved }: { a: WideAnalysis; s: WideSetting; row: string; onSaved: () => void }) {
  const st = useSettings(a)
  if (!st.data || !row) return null
  return <SettingInput a={a} s={s} row={row} value={st.data.values[`${s.key}.${row}`] || ''} onSaved={onSaved} />
}

function TopSettings({ a, onSaved }: { a: WideAnalysis; onSaved: () => void }) {
  const st = useSettings(a)
  const list = (a.settings || []).filter(s => !s.per_row)
  if (!list.length || !st.data) return null
  return (
    <div className="card"><div className="card-head"><h3>What the records do not say</h3></div><div className="card-body stack">
      {list.map(s => (
        <label key={s.key} className="row"><span className="grow">{s.label}{s.doc && <span className="muted small"> · {s.doc}</span>}</span>
          <SettingInput a={a} s={s} row="" value={st.data!.values[s.key] || ''} onSaved={onSaved} /></label>
      ))}
    </div></div>
  )
}
