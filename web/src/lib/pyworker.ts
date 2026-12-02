// The Python worker: Pyodide (Python with pandas, NumPy and scikit-learn,
// compiled to WebAssembly) running in the browser, off the page's thread.
// A cell's code gets one table, the result of a SQL cell run on the server,
// as the pandas DataFrame `df`, and nothing else. Its result never leaves
// the browser: Insights does not send it anywhere, the server serves this
// script with a policy that lets it reach only Pyodide's own address, and
// while a cell runs the worker has no fetch, XMLHttpRequest, WebSocket,
// EventSource or Worker at all (they are taken away for good after the
// packages are loaded; a cell that needs another package gets a new worker).
/// <reference lib="webworker" />

type Init = { type: 'init'; url: string; packages: string[] }
type RunMsg = { type: 'run'; id: number; code: string; columns: string[]; rows: unknown[][]; maxRows: number }

interface Py {
  loadPackage(names: string[]): Promise<unknown>
  runPythonAsync(code: string, opts?: { globals?: unknown }): Promise<unknown>
  globals: { get(name: string): unknown }
  toPy(v: unknown): unknown
}

let py: Py | null = null
const loaded = new Set<string>()
const scope = self as unknown as Record<string, unknown>

// the network, kept here only (Python's js module sees globalThis, not this)
function lockNetwork() {
  const stub = () => { throw new Error('No network in a Python cell: its data stays in your browser') }
  for (const name of ['fetch', 'XMLHttpRequest', 'WebSocket', 'EventSource', 'Worker', 'SharedWorker', 'importScripts']) {
    let o: object | null = self
    while (o) {
      const d = Object.getOwnPropertyDescriptor(o, name)
      if (d) {
        try { Object.defineProperty(o, name, { value: stub, writable: false, configurable: false }) } catch { /* already locked */ }
      }
      o = Object.getPrototypeOf(o)
    }
    try { Object.defineProperty(scope, name, { value: stub, writable: false, configurable: false }) } catch { /* already locked */ }
  }
}

const PRELUDE = `
import sys, io, json
import pandas as pd
import numpy as np
`

// turns the cell's value (or a variable named result) into a table or text
const EPILOGUE = `
def __out(v):
    import pandas as pd
    if v is None and 'result' in globals():
        v = globals()['result']
    if isinstance(v, pd.Series):
        v = v.to_frame()
    if isinstance(v, pd.DataFrame):
        t = v.reset_index() if not isinstance(v.index, pd.RangeIndex) else v
        t.columns = [str(c) for c in t.columns]
        n = len(t)
        head = t.head(__max)
        nums = [bool(pd.api.types.is_numeric_dtype(x) and not pd.api.types.is_bool_dtype(x)) for x in head.dtypes]
        data = json.loads(head.to_json(orient='split', date_format='iso', default_handler=str, index=False))
        return json.dumps({'kind': 'table', 'columns': [{'name': c, 'type': str(d), 'numeric': k} for c, d, k in zip(head.columns, head.dtypes, nums)], 'rows': data['data'], 'truncated': n > __max})
    if v is None:
        return json.dumps({'kind': 'none'})
    return json.dumps({'kind': 'text', 'text': repr(v)[:20000]})
`

async function init(m: Init) {
  const mod = await import(/* @vite-ignore */ m.url + 'pyodide.mjs') as { loadPyodide: (o: { indexURL: string }) => Promise<Py> }
  py = await mod.loadPyodide({ indexURL: m.url })
  const want = Array.from(new Set(['numpy', 'pandas', ...m.packages]))
  await py.loadPackage(want)
  want.forEach(p => loaded.add(p))
  lockNetwork()
}

async function run(m: RunMsg) {
  if (!py) throw new Error('Python is not loaded')
  // a package not loaded yet: ask for a new worker with it
  const imports = await py.runPythonAsync(`import pyodide.code as _c; list(_c.find_imports(${JSON.stringify(m.code)}))`) as { toJs(): string[]; destroy(): void }
  const names = imports.toJs(); imports.destroy()
  const map: Record<string, string> = { sklearn: 'scikit-learn', scipy: 'scipy', matplotlib: 'matplotlib', statsmodels: 'statsmodels' }
  const need = names.map(n => map[n]).filter((p): p is string => !!p && !loaded.has(p))
  if (need.length) return { needs: need }
  const g = (py.globals.get('dict') as () => { set(k: string, v: unknown): void; get(k: string): unknown; destroy(): void })()
  const out = { text: '' }
  g.set('__max', m.maxRows)
  g.set('__data', JSON.stringify({ columns: m.columns, rows: m.rows }))
  await py.runPythonAsync(PRELUDE + `
__buf = io.StringIO()
sys.stdout = __buf
sys.stderr = __buf
__d = json.loads(__data)
df = pd.DataFrame(__d['rows'], columns=__d['columns'])
del __d, __data
` + EPILOGUE, { globals: g })
  let value: unknown
  let error = ''
  try {
    value = await py.runPythonAsync(m.code, { globals: g })
  } catch (e) {
    error = String((e as Error).message || e)
  }
  let shown = ''
  if (!error) {
    try {
      const fn = g.get('__out') as (v: unknown) => string
      shown = fn(value)
    } catch (e) { error = String((e as Error).message || e) }
  }
  try { out.text = String(await py.runPythonAsync('sys.stdout.getvalue()', { globals: g })) } catch { /* nothing printed */ }
  try { await py.runPythonAsync('sys.stdout = sys.__stdout__; sys.stderr = sys.__stderr__', { globals: g }) } catch { /* ignore */ }
  ;(value as { destroy?: () => void })?.destroy?.()
  g.destroy()
  return { stdout: out.text.slice(0, 50000), result: shown ? JSON.parse(shown) : null, error: tidy(error) }
}

// a traceback from the cell's own lines on (Pyodide's machinery left out)
function tidy(e: string): string {
  if (!e) return ''
  const i = e.indexOf('File "<exec>"')
  const t = i >= 0 ? 'Traceback (most recent call last):\n  ' + e.slice(i) : e
  return t.replace(/\n*PythonError\s*$/, '').replace(/^PythonError:\s*/, '').slice(-6000)
}

self.onmessage = async (ev: MessageEvent<Init | RunMsg>) => {
  const m = ev.data
  try {
    if (m.type === 'init') {
      await init(m)
      self.postMessage({ type: 'ready' })
    } else {
      const t0 = performance.now()
      const r = await run(m)
      self.postMessage({ type: 'done', id: m.id, ms: Math.round(performance.now() - t0), ...r })
    }
  } catch (e) {
    self.postMessage({ type: m.type === 'init' ? 'failed' : 'done', id: (m as RunMsg).id, error: String((e as Error).message || e) })
  }
}
