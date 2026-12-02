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
  // money, work, car and the timeline have their own menu entries
  const extraCombined = data.combined.filter(c => !['car-costs', 'projects', 'cash-flow', 'spending', 'timeline'].includes(c.id))
  const withData = data.apps.filter(a => a.readable && a.records > 0)
  const empty = data.apps.filter(a => a.readable && !a.records)
  const notLinked = data.apps.filter(a => !a.readable)
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Your apps</h2>
        <p className="muted">One page per linked app, with what it holds by month. Money, work and the car have their own pages in the menu.</p>
      </div></div>
      {extraCombined.length > 0 && <>
      <h3 className="group-h">Across apps</h3>
      <div className="view-grid">{extraCombined.map(c => {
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
      </>}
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
      <h3 className="group-h">Apps with records</h3>
      {withData.length === 0 && <p className="muted">No linked app holds anything yet. <Link to="/sources">Linked apps</Link></p>}
      <div className="view-grid">{withData.map(a => (
        <Link key={a.app} to={a.readable ? a.path : '/sources'} className={`view-card ${a.readable ? '' : 'off'}`}>
          <span className="tile-ico"><Icon name={APP_ICON[a.app] || 'layers'} size={16} /></span>
          <div className="grow">
            <div><b>{appShort(a.app)}</b>{a.demo ? <span className="muted small"> · demo</span> : null}</div>
            <div className="muted small">{a.readable ? `${a.records.toLocaleString()} records` : a.why || 'not linked'}</div>
          </div>
          <Icon name="chevron-right" size={16} className="muted" />
        </Link>
      ))}</div>
      {empty.length > 0 && <p className="muted small hidden-apps">Linked but empty: {empty.map(a => appShort(a.app)).join(', ')}.</p>}
      {notLinked.length > 0 && <p className="muted small">Not linked: {notLinked.map(a => appShort(a.app)).join(', ')}. <Link to="/sources">Linked apps</Link></p>}
    </div>
  )
}
