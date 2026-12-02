// One notebook: SQL cells run on the server in your own read-only sandbox,
// Python cells run in the browser on a SQL cell's result (as df, keeping its
// privacy tier), chart cells draw either, text cells explain. Saved as you
// type; results are computed again on every run (none are kept).
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { appShort, monthName } from '../lib/insights'
import { fmtDate } from '../lib/format'
import { Markdown } from '../lib/markdown'
import { Icon } from '../components/icons'
import { HBars, LineChart, Scatter } from '../components/Chart'
import { TierBadge } from '../components/Readiness'
import { useCrumb } from '../components/Layout'
import { Confirm, Loading, Segmented, useToast } from '../pocket-ui/ui'
import type { Cell, ChartSpec, NotebookT } from './Notebooks'
import { runPython } from '../lib/python'

type Col = { name: string; type: string; numeric: boolean; date?: boolean }
type Result = { columns: Col[]; rows: unknown[][]; truncated: boolean; ms: number; reads: { tables: string[]; all: boolean }; tier: string; apps: string[] }
type Run = { res?: Result; err?: string; busy?: boolean; stdout?: string; text?: string }
type TableInfo = { name: string; rows: number; columns: Col[]; layer: string; doc: string; apps: string[]; tier: string }
type TablesData = { available: boolean; why?: string; tables: TableInfo[]; blocked?: { app: string; name: string; why: string }[]; limits?: { seconds: number; memory: string; rows: number }; python?: { url: string; seconds?: number } }

const newID = () => 'c' + Date.now().toString(36) + Math.random().toString(36).slice(2, 5)

function xLabel(x: string, full = true): string {
  if (/^\d{4}-\d{2}-\d{2}/.test(x)) return fmtDate(x, full)
  if (/^\d{4}-\d{2}$/.test(x)) return monthName(x, !full)
  return x.length > 14 && !full ? x.slice(0, 13) + '…' : x
}

function numOf(v: unknown): number | null {
  if (typeof v === 'number') return v
  if (typeof v === 'string' && v.trim() !== '' && !Number.isNaN(Number(v))) return Number(v)
  return null
}

function show(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (typeof v === 'number') return v.toLocaleString(undefined, { maximumFractionDigits: 4 })
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

export default function Notebook() {
  const { id } = useParams()
  const nav = useNavigate()
  const { toast } = useToast()
  const [nb, setNb] = useState<NotebookT | null>(null)
  const [err, setErr] = useState('')
  const [runs, setRuns] = useState<Record<string, Run>>({})
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [tables, setTables] = useState<TablesData | null>(null)
  const [showTables, setShowTables] = useState(false)
  const [editing, setEditing] = useState<Record<string, boolean>>({})
  const [del, setDel] = useState(false)
  const nbRef = useRef<NotebookT | null>(null)
  nbRef.current = nb
  useCrumb(nb?.title)

  const runsRef = useRef<Record<string, Run>>({})
  runsRef.current = runs
  const tablesRef = useRef<TablesData | null>(null)
  tablesRef.current = tables
  const runSQL = useCallback(async (cell: Cell): Promise<Run> => {
    setRuns(r => ({ ...r, [cell.id]: { ...r[cell.id], busy: true } }))
    let out: Run
    try {
      out = { res: await api.post<Result>(`${V1}/notebooks/query`, { sql: cell.source }) }
    } catch (e) {
      out = { err: (e as Error).message }
    }
    setRuns(r => ({ ...r, [cell.id]: out }))
    return out
  }, [])
  const run = useCallback(async (cell: Cell) => {
    if (!cell.source.trim()) return
    if (cell.type === 'sql') { await runSQL(cell); return }
    if (cell.type !== 'python') return
    const py = tablesRef.current?.python
    if (!py?.url) { setRuns(r => ({ ...r, [cell.id]: { err: 'Python cells are switched off on this server (PYODIDE_URL=off).' } })); return }
    setRuns(r => ({ ...r, [cell.id]: { ...r[cell.id], busy: true } }))
    // its data: the SQL cell's result, run now when it has not been
    let input: Run | undefined
    const src = nbRef.current?.cells.find(c => c.id === cell.input && c.type === 'sql')
    if (src) {
      input = runsRef.current[src.id]
      if (!input?.res && !input?.err) input = await runSQL(src)
      if (input.err || !input.res) { setRuns(r => ({ ...r, [cell.id]: { err: `Its SQL cell ${src.id} failed; fix that first.` } })); return }
    }
    const inRes = input?.res
    try {
      const out = await runPython(py.url, py.seconds || 60, cell.source, inRes ? inRes.columns.map(c => c.name) : [], inRes ? inRes.rows : [], 1000)
      const res: Result | undefined = out.table ? { columns: out.table.columns, rows: out.table.rows, truncated: out.table.truncated, ms: out.ms, reads: { tables: inRes?.reads.tables || [], all: !!inRes?.reads.all }, tier: inRes?.tier || 'A', apps: inRes?.apps || [] } : undefined
      setRuns(r => ({ ...r, [cell.id]: { res, err: out.error, stdout: out.stdout, text: out.text } }))
    } catch (e) {
      setRuns(r => ({ ...r, [cell.id]: { err: (e as Error).message } }))
    }
  }, [runSQL])
  const runAll = useCallback(async (cells: Cell[], python = true) => {
    for (const c of cells) if (c.type === 'sql' || (python && c.type === 'python')) await run(c)
  }, [run])

  useEffect(() => {
    let live = true
    setNb(null); setRuns({}); setErr('')
    api.get<NotebookT>(`${V1}/notebooks/${id}`).then(n => {
      if (!live) return
      setNb(n)
      setEditing(Object.fromEntries(n.cells.filter(c => c.type === 'text' && !c.source.trim()).map(c => [c.id, true])))
      runAll(n.cells, false)
    }).catch(e => live && setErr((e as Error).message))
    api.get<TablesData>(`${V1}/notebooks/tables`).then(t => live && setTables(t)).catch(() => {})
    return () => { live = false }
  }, [id, runAll])

  // saved as you type
  useEffect(() => {
    if (!dirty || !nb) return
    const t = setTimeout(async () => {
      setSaving(true)
      try {
        await api.put(`${V1}/notebooks/${nb.id}`, { title: nb.title, cells: nb.cells, pinned: nb.pinned })
        setDirty(false)
      } catch (e) { toast((e as Error).message, 'err') } finally { setSaving(false) }
    }, 700)
    return () => clearTimeout(t)
  }, [nb, dirty, toast])

  if (err) return <div className="callout danger"><Icon name="alert" size={15} /><span>{err}</span> <Link to="/notebooks">All notebooks</Link></div>
  if (!nb) return <Loading />

  const change = (fn: (n: NotebookT) => NotebookT) => { setNb(n => (n ? fn(n) : n)); setDirty(true) }
  const setCell = (cid: string, patch: Partial<Cell>) => change(n => ({ ...n, cells: n.cells.map(c => (c.id === cid ? { ...c, ...patch } : c)) }))
  const move = (cid: string, d: number) => change(n => {
    const i = n.cells.findIndex(c => c.id === cid), j = i + d
    if (i < 0 || j < 0 || j >= n.cells.length) return n
    const cells = [...n.cells];[cells[i], cells[j]] = [cells[j], cells[i]]
    return { ...n, cells }
  })
  const remove = (cid: string) => change(n => ({ ...n, cells: n.cells.filter(c => c.id !== cid).map(c => (c.chart?.cell === cid ? { ...c, chart: { ...c.chart, cell: '' } } : c)) }))
  const add = (type: Cell['type'], source = '') => {
    const c: Cell = { id: newID(), type, source }
    if (type === 'chart') {
      const sqls = nb.cells.filter(x => x.type === 'sql' || x.type === 'python')
      c.chart = { cell: sqls.length ? sqls[sqls.length - 1].id : '', kind: 'bar', x: '', y: '' }
    }
    if (type === 'python') {
      const sqls = nb.cells.filter(x => x.type === 'sql')
      c.input = sqls.length ? sqls[sqls.length - 1].id : ''
      if (!source) c.source = '# df is the result of the SQL cell chosen above (a pandas DataFrame).\n# The last line (or a variable named result) is shown; print() works too.\ndf.describe()'
    }
    if (type === 'text') setEditing(e => ({ ...e, [c.id]: true }))
    change(n => ({ ...n, cells: [...n.cells, c] }))
    if (type === 'sql' && source) run(c)
    setTimeout(() => document.getElementById('cell-' + c.id)?.scrollIntoView({ behavior: 'smooth', block: 'center' }), 50)
  }
  const sqlCells = nb.cells.filter(c => c.type === 'sql')
  const drawable = nb.cells.filter(c => c.type === 'sql' || c.type === 'python')
  const pyOn = !!tables?.python?.url

  return (
    <div className="stack loose nb">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="code" size={18} /></span>
        <div className="grow">
          <input className="bare nb-title" value={nb.title} aria-label="Title" onChange={e => change(n => ({ ...n, title: e.target.value }))} />
          <p className="muted small">{saving ? 'Saving…' : dirty ? 'Unsaved changes' : 'Saved'} · SQL runs on the server, in a read-only copy of only your data{tables?.limits ? ` (each cell: ${tables.limits.seconds} s, ${tables.limits.memory}, the first ${tables.limits.rows.toLocaleString()} rows)` : ''}.</p>
        </div>
        <button type="button" className="btn" onClick={() => runAll(nb.cells)}><Icon name="refresh" size={15} />Run all</button>
        <button type="button" className={`btn ${nb.pinned ? 'primary' : ''}`} onClick={() => change(n => ({ ...n, pinned: !n.pinned }))} title="Pinned notebooks are listed with the views"><Icon name="pin" size={15} />{nb.pinned ? 'Pinned' : 'Pin'}</button>
        <button type="button" className="btn ghost icon-only" aria-label="Delete notebook" onClick={() => setDel(true)}><Icon name="trash" size={15} /></button>
      </div>

      <TablesPanel data={tables} open={showTables} onToggle={() => setShowTables(s => !s)} onQuery={t => add('sql', `SELECT *\nFROM ${t}\nLIMIT 100`)} />

      {nb.cells.map((c, i) => (
        <div key={c.id} id={'cell-' + c.id} className={`card nb-cell nb-${c.type}`}>
          <div className="nb-cell-head">
            <span className="nb-kind">{c.type === 'sql' ? 'SQL' : c.type === 'python' ? 'Python' : c.type === 'chart' ? 'Chart' : 'Text'}</span>
            {(c.type === 'sql' || c.type === 'python') && <code className="muted small">{c.id}</code>}
            {c.type === 'python' && <label className="small muted">df = <select value={c.input || ''} onChange={e => setCell(c.id, { input: e.target.value })}>
              <option value="">no table</option>
              {sqlCells.map((x, k) => <option key={x.id} value={x.id}>{x.id} (SQL {k + 1})</option>)}
            </select></label>}
            <span className="grow" />
            {(c.type === 'sql' || c.type === 'python') && <button type="button" className="btn sm primary" disabled={runs[c.id]?.busy} onClick={() => run(c)} title="Run (Ctrl+Enter)"><Icon name="refresh" size={13} />{runs[c.id]?.busy ? 'Running…' : 'Run'}</button>}
            {c.type === 'text' && <button type="button" className="btn sm ghost" onClick={() => setEditing(e => ({ ...e, [c.id]: !e[c.id] }))}>{editing[c.id] ? 'Done' : 'Edit'}</button>}
            <button type="button" className="btn sm ghost icon-only" aria-label="Move up" disabled={i === 0} onClick={() => move(c.id, -1)}><Icon name="chevron-up" size={14} /></button>
            <button type="button" className="btn sm ghost icon-only" aria-label="Move down" disabled={i === nb.cells.length - 1} onClick={() => move(c.id, 1)}><Icon name="chevron-down" size={14} /></button>
            <button type="button" className="btn sm ghost icon-only" aria-label="Delete cell" onClick={() => remove(c.id)}><Icon name="x" size={14} /></button>
          </div>
          {c.type === 'sql' && <>
            <textarea className="nb-sql mono" spellCheck={false} value={c.source} rows={Math.min(24, Math.max(3, c.source.split('\n').length + 1))}
              onChange={e => setCell(c.id, { source: e.target.value })}
              onKeyDown={e => { if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); run(c) } }} />
            <ResultView run={runs[c.id]} />
          </>}
          {c.type === 'python' && <>
            <textarea className="nb-sql mono" spellCheck={false} value={c.source} rows={Math.min(30, Math.max(4, c.source.split('\n').length + 1))}
              onChange={e => setCell(c.id, { source: e.target.value })}
              onKeyDown={e => { if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); run(c) } }} />
            {!pyOn && tables && <p className="muted small">Python cells are switched off on this server.</p>}
            {runs[c.id]?.busy && !runs[c.id]?.res && <p className="muted small">Running in your browser… (the first Python cell loads Python, pandas and NumPy, about 20 MB, once)</p>}
            <PyOut run={runs[c.id]} />
            <ResultView run={runs[c.id]?.res ? { res: runs[c.id]!.res, busy: runs[c.id]!.busy } : undefined} />
          </>}
          {c.type === 'text' && (editing[c.id]
            ? <textarea value={c.source} rows={Math.max(3, c.source.split('\n').length + 1)} placeholder="Notes in Markdown: # heading, **bold**, - lists, [links](https://…)" onChange={e => setCell(c.id, { source: e.target.value })} />
            : <div onDoubleClick={() => setEditing(e => ({ ...e, [c.id]: true }))}>{c.source.trim() ? <Markdown text={c.source} /> : <p className="muted">Empty text cell.</p>}</div>)}
          {c.type === 'chart' && <ChartCell spec={c.chart || { cell: '', kind: 'bar', x: '', y: '' }} sqls={drawable} run={c.chart?.cell ? runs[c.chart.cell] : undefined} onChange={chart => setCell(c.id, { chart })} />}
        </div>
      ))}

      <div className="row nb-add">
        <button type="button" className="btn" onClick={() => add('sql', '')}><Icon name="plus" size={14} />SQL</button>
        {pyOn && <button type="button" className="btn" onClick={() => add('python')} title="Python with pandas, NumPy and scikit-learn, run in your browser on a SQL cell's result"><Icon name="code" size={14} />Python</button>}
        <button type="button" className="btn" onClick={() => add('chart')} disabled={drawable.length === 0}><Icon name="chart" size={14} />Chart</button>
        <button type="button" className="btn" onClick={() => add('text')}><Icon name="text" size={14} />Text</button>
        <span className="grow" />
        <Link to="/notebooks" className="muted small">All notebooks</Link>
      </div>
      {del && <Confirm title="Delete this notebook?" message="Its cells go; your data and the views are not touched." confirmLabel="Delete" onCancel={() => setDel(false)} onConfirm={async () => {
        try { await api.del(`${V1}/notebooks/${nb.id}`); nav('/notebooks') } catch (e) { toast((e as Error).message, 'err') }
      }} />}
    </div>
  )
}

/** What a Python cell printed, its value as text, or its error. */
function PyOut({ run }: { run?: Run }) {
  if (!run) return null
  return <>
    {run.stdout && <pre className="nb-stdout mono small">{run.stdout}</pre>}
    {run.text && <pre className="nb-stdout mono small">{run.text}</pre>}
    {run.err && <div className="callout danger nb-err"><Icon name="alert" size={15} /><pre className="mono small nb-pyerr">{run.err}</pre></div>}
    {!run.busy && !run.err && !run.res && !run.text && !run.stdout && run.stdout !== undefined && <p className="muted small">Done; the last line gave nothing to show.</p>}
  </>
}

function ResultView({ run }: { run?: Run }) {
  const [all, setAll] = useState(false)
  if (!run) return null
  if (run.err) return <div className="callout danger nb-err"><Icon name="alert" size={15} /><span className="mono small">{run.err}</span></div>
  const res = run.res
  if (!res) return run.busy ? <p className="muted small">Running…</p> : null
  const rows = all ? res.rows : res.rows.slice(0, 50)
  return (
    <div className={`nb-result ${run.busy ? 'busy' : ''}`}>
      <div className="row small muted nb-meta">
        <span>{res.rows.length.toLocaleString()}{res.truncated ? '+' : ''} {res.rows.length === 1 ? 'row' : 'rows'} · {res.ms} ms</span>
        {res.tier && <TierBadge tier={res.tier} />}
        {res.reads.tables.length > 0 && <span>reads {res.reads.all ? 'any table (a table function)' : res.reads.tables.join(', ')}{res.apps.length ? ` · from ${res.apps.map(appShort).join(', ')}` : ''}</span>}
      </div>
      {res.truncated && <p className="muted small">Only the first {res.rows.length.toLocaleString()} rows came back; aggregate or add a LIMIT to see the rest.</p>}
      {res.columns.length > 0 && <div className="table-wrap nb-table"><table className="table compact">
        <thead><tr>{res.columns.map((c, i) => <th key={i} className={c.numeric ? 'num' : ''} title={c.type}>{c.name}</th>)}</tr></thead>
        <tbody>{rows.map((r, i) => <tr key={i}>{r.map((v, j) => <td key={j} className={res.columns[j]?.numeric ? 'num tnum' : ''}>{v === null ? <span className="faint">null</span> : show(v)}</td>)}</tr>)}</tbody>
      </table></div>}
      {!all && res.rows.length > 50 && <button type="button" className="btn sm ghost" onClick={() => setAll(true)}>Show all {res.rows.length.toLocaleString()} rows</button>}
    </div>
  )
}

function ChartCell({ spec, sqls, run, onChange }: { spec: ChartSpec; sqls: Cell[]; run?: Run; onChange: (c: ChartSpec) => void }) {
  const res = run?.res
  const cols = res?.columns || []
  const nums = cols.filter(c => c.numeric)
  const x = spec.x && cols.some(c => c.name === spec.x) ? spec.x : cols.find(c => !c.numeric)?.name || cols[0]?.name || ''
  const y = spec.y && nums.some(c => c.name === spec.y) ? spec.y : nums.find(c => c.name !== x)?.name || nums[0]?.name || ''
  const xi = cols.findIndex(c => c.name === x), yi = cols.findIndex(c => c.name === y)
  const rows = (res?.rows || []).slice(0, 500)
  let chart: React.ReactNode = null
  if (!spec.cell) chart = <p className="muted small">Choose the cell to draw.</p>
  else if (run?.err) chart = <p className="muted small">That cell failed; fix it and run it.</p>
  else if (!res) chart = <p className="muted small">Run that cell to draw it (a Python cell must give a table).</p>
  else if (xi < 0 || yi < 0) chart = <p className="muted small">The result needs a numeric column to draw.</p>
  else if (spec.kind === 'hbar') chart = <HBars items={rows.slice(0, 40).map(r => ({ label: show(r[xi]) || '(empty)', value: numOf(r[yi]) || 0 }))} />
  else if (spec.kind === 'scatter') chart = <Scatter points={rows.map(r => ({ x: numOf(r[xi]) ?? NaN, y: numOf(r[yi]) ?? NaN })).filter(p => !Number.isNaN(p.x) && !Number.isNaN(p.y))} xLabel={x} yLabel={y} height={220} />
  else chart = <LineChart points={rows.map(r => ({ x: show(r[xi]), y: numOf(r[yi]) }))} kind={spec.kind === 'bar' ? 'bar' : 'line'} height={220} zero={spec.kind === 'bar'} xFormat={xLabel} />
  return (
    <div className="stack">
      <div className="row nb-chart-ctl">
        <label className="small">Draw <select value={spec.cell} onChange={e => onChange({ ...spec, cell: e.target.value })}>
          <option value="">choose…</option>
          {sqls.map((c, i) => <option key={c.id} value={c.id}>{c.id} ({c.type === 'python' ? 'Python' : 'SQL'} {i + 1})</option>)}
        </select></label>
        <Segmented size="sm" value={spec.kind} onChange={kind => onChange({ ...spec, kind })} options={[{ value: 'bar', label: 'Bars' }, { value: 'line', label: 'Line' }, { value: 'hbar', label: 'Ranking' }, { value: 'scatter', label: 'Scatter' }]} />
        {cols.length > 0 && <>
          <label className="small">{spec.kind === 'hbar' ? 'Label' : 'X'} <select value={x} onChange={e => onChange({ ...spec, x: e.target.value })}>{cols.filter(c => spec.kind !== 'scatter' || c.numeric).map(c => <option key={c.name}>{c.name}</option>)}</select></label>
          <label className="small">{spec.kind === 'hbar' ? 'Value' : 'Y'} <select value={y} onChange={e => onChange({ ...spec, y: e.target.value })}>{nums.map(c => <option key={c.name}>{c.name}</option>)}</select></label>
        </>}
        {res?.tier && <TierBadge tier={res.tier} />}
      </div>
      {chart}
    </div>
  )
}

function TablesPanel({ data, open, onToggle, onQuery }: { data: TablesData | null; open: boolean; onToggle: () => void; onQuery: (t: string) => void }) {
  const [cols, setCols] = useState<string>('')
  if (!data) return null
  if (!data.available) return <div className="callout info"><Icon name="info" size={15} /><span>{data.why} <Link to="/sources">Linked apps</Link></span></div>
  const groups: [string, string][] = [['output', 'Outputs'], ['joined', 'Joined'], ['source', 'Clean records, one table per app']]
  return (
    <div className="card nb-tables">
      <button type="button" className="nb-tables-head" onClick={onToggle} aria-expanded={open}>
        <Icon name="database" size={15} /><b>Your tables</b><span className="muted small">{data.tables.length} · from {Array.from(new Set(data.tables.flatMap(t => t.apps))).map(appShort).join(', ') || 'no app'}</span>
        <span className="grow" /><Icon name={open ? 'chevron-up' : 'chevron-down'} size={15} />
      </button>
      {open && <div className="card-body stack">
        {(data.blocked || []).length > 0 && <p className="muted small">Not in your tables now: {(data.blocked || []).map(b => `${b.name.replace('Pocket ', '')} (${b.why})`).join('; ')}.</p>}
        {groups.map(([layer, title]) => {
          const list = data.tables.filter(t => t.layer === layer)
          if (!list.length) return null
          return (
            <div key={layer} className="stack tight">
              <h4 className="group-h">{title}</h4>
              {list.map(t => (
                <div key={t.name} className="nb-table-row">
                  <div className="row">
                    <button type="button" className="linkish" onClick={() => setCols(cols === t.name ? '' : t.name)}><code>{t.name}</code></button>
                    <span className="muted small">{t.rows.toLocaleString()} rows · {t.apps.map(appShort).join(', ')}</span>
                    <TierBadge tier={t.tier} />
                    <span className="grow" />
                    <button type="button" className="btn sm ghost" onClick={() => onQuery(t.name)}>Query</button>
                  </div>
                  {cols === t.name && <div className="small muted">{t.doc}<div className="nb-cols">{t.columns.map(c => <code key={c.name} title={c.type}>{c.name} <span className="faint">{c.type.toLowerCase()}</span></code>)}</div></div>}
                </div>
              ))}
            </div>
          )
        })}
      </div>}
    </div>
  )
}
