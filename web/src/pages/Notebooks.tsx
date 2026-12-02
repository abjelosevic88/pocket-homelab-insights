// Notebooks: SQL, Python, charts and text over your own tables. The SQL runs
// on the server, in your own read-only sandbox; Python runs in the browser on
// a SQL cell's result; the browser draws.
import { Link, useNavigate } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { ago } from '../lib/format'
import { Icon } from '../components/icons'
import { Empty, Loading, useAsync, useToast } from '../pocket-ui/ui'

export type ChartSpec = { cell: string; kind: 'bar' | 'line' | 'hbar' | 'scatter'; x: string; y: string; y2?: string }
export type Cell = { id: string; type: 'sql' | 'chart' | 'text' | 'python'; source: string; chart?: ChartSpec; input?: string }
export type NotebookT = { id: number; title: string; cells: Cell[]; pinned: boolean; created_at: string; updated_at: string }

export default function Notebooks() {
  const { toast } = useToast()
  const nav = useNavigate()
  const { data, error } = useAsync(() => api.get<NotebookT[]>(`${V1}/notebooks`), [])
  const create = async (example: boolean) => {
    try {
      const n = await api.post<NotebookT>(`${V1}/notebooks`, example ? { example: true } : { title: 'Untitled notebook', cells: [{ id: 'c1', type: 'sql', source: 'SELECT *\nFROM timeline\nORDER BY date DESC\nLIMIT 50' }] })
      nav(`/notebooks/${n.id}`)
    } catch (e) { toast((e as Error).message, 'err') }
  }
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head">
        <span className="tile-ico lg"><Icon name="code" size={18} /></span>
        <div className="grow">
          <h2 className="home-title">Notebooks</h2>
          <p className="muted">Your own questions, in SQL, over the same tables the views read: the clean records of every linked app and the joined tables (money_flow, work_sessions, timeline…). Each cell runs on the server, in a read-only copy of only your data, and its result carries the privacy tier of what it read. Charts and text sit beside it.</p>
        </div>
        <button type="button" className="btn" onClick={() => create(true)}><Icon name="sparkles" size={15} />Example</button>
        <button type="button" className="btn primary" onClick={() => create(false)}><Icon name="plus" size={15} />New notebook</button>
      </div>
      {data.length === 0 ? (
        <Empty title="No notebooks yet" icon="code">Start from an example made of the tables you have, or an empty one. An analysis that holds up can be pinned with the views.</Empty>
      ) : (
        <div className="view-grid">{data.map(n => (
          <Link key={n.id} to={`/notebooks/${n.id}`} className="view-card">
            <span className="tile-ico"><Icon name={n.pinned ? 'pin' : 'code'} size={16} /></span>
            <div className="grow">
              <div><b>{n.title}</b></div>
              <div className="muted small">{n.cells.filter(c => c.type === 'sql').length} SQL · {n.cells.filter(c => c.type === 'chart').length} charts · changed {ago(n.updated_at)}</div>
              {n.pinned && <div className="small muted">Pinned with the views</div>}
            </div>
            <Icon name="chevron-right" size={16} className="muted" />
          </Link>
        ))}</div>
      )}
    </div>
  )
}
