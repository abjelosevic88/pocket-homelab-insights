// Runs Python cells in a worker (see pyworker.ts). One worker for the page;
// it is made on the first Python cell, ended when a cell runs too long, and
// made again with more packages when a cell imports one it has not got.

export type PyTable = { columns: { name: string; type: string; numeric: boolean }[]; rows: unknown[][]; truncated: boolean }
export type PyResult = { stdout: string; table?: PyTable; text?: string; error?: string; ms: number }

let worker: Worker | null = null
let ready: Promise<void> | null = null
let packages: string[] = []
let seq = 0
const waiting = new Map<number, (v: { stdout?: string; result?: { kind: string; text?: string } & Partial<PyTable>; error?: string; needs?: string[]; ms?: number }) => void>()

function start(url: string): Promise<void> {
  worker?.terminate()
  const w = new Worker(new URL('./pyworker.ts', import.meta.url), { type: 'module', name: 'pyworker' })
  worker = w
  ready = new Promise<void>((resolve, reject) => {
    w.onmessage = ev => {
      const m = ev.data
      if (m.type === 'ready') resolve()
      else if (m.type === 'failed') reject(new Error('Python could not be loaded: ' + m.error))
      else if (m.type === 'done') { waiting.get(m.id)?.(m); waiting.delete(m.id) }
    }
    w.onerror = e => reject(new Error('Python could not be loaded: ' + (e.message || 'the worker failed')))
  })
  w.postMessage({ type: 'init', url, packages })
  return ready
}

function stop() {
  worker?.terminate()
  worker = null
  ready = null
  for (const [, done] of waiting) done({ error: 'Stopped' })
  waiting.clear()
}

/** Runs code with df = the given table. */
export async function runPython(url: string, seconds: number, code: string, columns: string[], rows: unknown[][], maxRows: number): Promise<PyResult> {
  for (let attempt = 0; attempt < 3; attempt++) {
    if (!worker || !ready) start(url)
    try {
      await ready
    } catch (e) {
      stop()
      throw e
    }
    const id = ++seq
    const t0 = performance.now()
    const res = await new Promise<{ stdout?: string; result?: { kind: string; text?: string } & Partial<PyTable>; error?: string; needs?: string[]; ms?: number }>(resolve => {
      waiting.set(id, resolve)
      const timer = setTimeout(() => {
        if (waiting.has(id)) { stop(); resolve({ error: `Stopped after ${seconds} s (the time limit for a Python cell)` }) }
      }, seconds * 1000)
      waiting.set(id, v => { clearTimeout(timer); resolve(v) })
      worker!.postMessage({ type: 'run', id, code, columns, rows, maxRows })
    })
    if (res.needs?.length) {
      packages = Array.from(new Set([...packages, ...res.needs]))
      stop()
      continue
    }
    const out: PyResult = { stdout: res.stdout || '', error: res.error || undefined, ms: res.ms ?? Math.round(performance.now() - t0) }
    if (res.result?.kind === 'table') out.table = { columns: res.result.columns || [], rows: res.result.rows || [], truncated: !!res.result.truncated }
    else if (res.result?.kind === 'text') out.text = res.result.text
    return out
  }
  throw new Error('Python could not load the packages this cell imports')
}
