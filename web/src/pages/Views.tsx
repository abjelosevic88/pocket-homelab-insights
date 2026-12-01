// Ready-made views: one per linked app, and the views that combine apps
// when all the apps they need are linked.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { ViewsResponse } from '../lib/types'
import { APP_ICON, appShort } from '../lib/insights'
import { Icon } from '../components/icons'
import { useOnChange } from '../components/Layout'
import { Loading, useAsync } from '../pocket-ui/ui'
import type { NotebookT } from './Notebooks'

const COMBO_ICON: Record<string, string> = { 'car-costs': 'wrench', projects: 'receipt', 'cash-flow': 'trending-up', spending: 'zap', timeline: 'activity' }
const STATE: Record<string, [string, string]> = { ready: ['Ready', 'ok'], thin: ['Ready, with notes', 'warn'], not_ready: ['Not ready', 'off'] }

export default function Views() {
  const { data, error, reload } = useAsync(() => api.get<ViewsResponse>(`${V1}/views`), [])
  const nbs = useAsync(() => api.get<NotebookT[]>(`${V1}/notebooks`), [])
  const pinned = (nbs.data || []).filter(n => n.pinned)
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Views</h2>
        <p className="muted">Ready-made views: the ones that read several apps together, and one for each linked app. Every total splits into counted, to review and left out, and each part opens its records.</p>
      </div></div>
      <h3 className="group-h">Across apps</h3>
      <div className="view-grid">{data.combined.map(c => {
        const [label, tone] = STATE[c.state]
        return (
          <Link key={c.id} to={c.path} className={`view-card ${c.state === 'not_ready' ? 'off' : ''}`}>
            <span className="tile-ico"><Icon name={COMBO_ICON[c.id] || 'chart'} size={16} /></span>
            <div className="grow">
              <div><b>{c.name}</b></div>
              <div className="muted small">{c.apps.map(appShort).join(' + ')}</div>
              <div className="small"><span className={`ready-chip ${tone}`}><span className={`dot ${tone}`} />{label}</span></div>
              {c.missing && <div className="muted small">{c.missing}</div>}
            </div>
          </Link>
        )
      })}</div>
      {pinned.length > 0 && <>
        <h3 className="group-h">Your notebooks</h3>
        <div className="view-grid">{pinned.map(n => (
          <Link key={n.id} to={`/notebooks/${n.id}`} className="view-card">
            <span className="tile-ico"><Icon name="code" size={16} /></span>
            <div className="grow"><div><b>{n.title}</b></div><div className="muted small">Pinned notebook · {n.cells.filter(c => c.type === 'chart').length} charts</div></div>
            <Icon name="chevron-right" size={16} className="muted" />
          </Link>
        ))}</div>
      </>}
      <h3 className="group-h">One app at a time</h3>
      <div className="view-grid">{data.apps.map(a => (
        <Link key={a.app} to={a.readable ? a.path : '/sources'} className={`view-card ${a.readable ? '' : 'off'}`}>
          <span className="tile-ico"><Icon name={APP_ICON[a.app] || 'layers'} size={16} /></span>
          <div className="grow">
            <div><b>{appShort(a.app)}</b>{a.demo ? <span className="muted small"> · demo</span> : null}</div>
            <div className="muted small">{a.readable ? `${a.records.toLocaleString()} records` : a.why || 'not linked'}</div>
          </div>
          <Icon name="chevron-right" size={16} className="muted" />
        </Link>
      ))}</div>
    </div>
  )
}
