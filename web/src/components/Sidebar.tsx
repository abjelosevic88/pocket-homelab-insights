// Left column: the pull button, the sections with their counts, the linked apps — the Pocket Calendar sidebar.
import { Link, NavLink } from 'react-router-dom'
import { useApp } from '../lib/app-context'
import { APP_ICON, STATE_TEXT } from '../lib/insights'
import { ago } from '../lib/format'
import { Icon } from './icons'
import type { ShellCounts } from './Layout'

export function Sidebar({ onNavigate, counts, onPull }: { onNavigate: () => void; counts: ShellCounts | null; onPull: () => void }) {
  const { status, settings, user } = useApp()
  const title = settings?.title || status?.title || 'Pocket Insights'
  const nav: { to: string; label: string; icon: string; end?: boolean; count?: string }[] = [
    { to: '/', label: 'Overview', icon: 'home', end: true },
    { to: '/car-costs', label: 'Car costs', icon: 'wrench' },
    { to: '/projects', label: 'Projects', icon: 'receipt' },
    { to: '/cash-flow', label: 'Cash flow', icon: 'trending-up' },
    { to: '/spending', label: 'Unusual spending', icon: 'zap' },
    { to: '/views', label: 'All views', icon: 'grid' },
    { to: '/analyses', label: 'Analyses', icon: 'chart' },
    { to: '/timeline', label: 'Timeline', icon: 'activity' },
    { to: '/notebooks', label: 'Notebooks', icon: 'code' },
    { to: '/review', label: 'Review', icon: 'review', count: counts?.pending ? String(counts.pending) : undefined },
    { to: '/matches', label: 'Places, people, things', icon: 'users' },
    { to: '/weekly', label: 'Weekly review', icon: 'note' },
    { to: '/outputs/tables', label: 'Into Pocket Tables', icon: 'share' },
    { to: '/outputs/flows', label: 'Day types to Flows', icon: 'zap' },
    { to: '/coverage', label: 'Coverage', icon: 'calendar' },
    { to: '/sources', label: 'Linked apps', icon: 'layers' },
    { to: '/ai', label: 'Pocket AI', icon: 'sparkles' },
    ...(user?.role === 'admin' ? [{ to: '/homelab', label: 'Homelab', icon: 'server' }] : []),
  ]
  const demo = !!counts?.sources.length && counts.sources.every(s => s.demo)
  // apps that hold something (or are read now); the others are listed under Linked apps
  const shown = (counts?.sources || []).filter(s => s.readable || s.demo || s.snapshot_id != null || s.state === 'complete')
  const more = (counts?.sources.length || 0) - shown.length
  return (
    <aside className="sidebar" aria-label="Insights">
      <div className="sb-brand">
        <img src="/favicon.svg" alt="" className="sb-logo" />
        <span className="sb-title">{title !== 'Pocket Insights' ? title : <>Pocket <b>Insights</b></>}</span>
        {status?.version && <span className="sb-version" title={`Version ${status.version}`}>{/^v?\d+\.\d+/.test(status.version) ? 'v' + status.version.replace(/^v/, '').replace(/[-+].*$/, '') : status.version}</span>}
      </div>
      <button type="button" className="btn primary create-btn" onClick={onPull} disabled={demo} title={demo ? 'Demo data: nothing to pull' : 'Pull every linked app now (U)'}>
        <Icon name="refresh" size={15} strokeWidth={2.2} />Pull now
      </button>

      <nav className="sb-nav" aria-label="Sections">
        {nav.map(n => (
          <NavLink key={n.to} to={n.to} end={n.end} onClick={onNavigate} className={({ isActive }) => `sb-nav-item ${isActive ? 'active' : ''}`}>
            <Icon name={n.icon} size={16} />{n.label}
            {!!n.count && <span className="sb-count">{n.count}</span>}
          </NavLink>
        ))}
      </nav>

      {counts && shown.length > 0 && (
        <section className="sb-sec">
          <h4 className="sb-h"><span className="sb-h-btn">Apps</span></h4>
          <div className="sb-apps">
            {shown.map(s => (
              <Link key={s.app} to={s.readable ? `/apps/${s.app}` : '/sources'} onClick={onNavigate} className="sb-app" title={s.why || STATE_TEXT[s.state]}>
                <Icon name={APP_ICON[s.app] || 'layers'} size={14} />
                <span className="grow ellipsis">{s.name.replace('Pocket ', '')}</span>
                <span className={`dot ${s.readable ? (s.state === 'complete' ? 'ok' : 'warn') : 'off'}`} />
                <span className="muted small">{s.demo ? 'demo' : s.readable ? (s.last_complete_at ? ago(s.last_complete_at) : '') : 'off'}</span>
              </Link>
            ))}
            {more > 0 && <Link to="/sources" onClick={onNavigate} className="sb-app muted small"><Icon name="plus" size={14} /><span className="grow ellipsis">{more} more apps can be linked</span></Link>}
          </div>
        </section>
      )}

      <div className="sb-foot">
        <Link to="/settings" className="sb-foot-link" onClick={onNavigate}><Icon name="settings" size={15} />Settings</Link>
        <button type="button" className="sb-foot-link" onClick={() => { onNavigate(); window.dispatchEvent(new CustomEvent('pis:shortcuts')) }}><Icon name="keyboard" size={15} />Shortcuts</button>
      </div>
    </aside>
  )
}
