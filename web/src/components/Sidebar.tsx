// Left column: the few pages a person reads, and the one thing that needs
// them (what to check). The workings (linked apps, pulls, coverage, sharing,
// notebooks) live behind "Data and sharing" at the bottom.
import { Link, NavLink, useLocation } from 'react-router-dom'
import { useApp } from '../lib/app-context'
import { ago } from '../lib/format'
import { Icon } from './icons'
import type { ShellCounts } from './Layout'

interface NavItem { to: string; label: string; icon: string; end?: boolean; also?: string[] }

export const NAV: NavItem[] = [
  { to: '/', label: 'Home', icon: 'home', end: true },
  { to: '/money', label: 'Money', icon: 'wallet', also: ['/cash-flow', '/spending', '/analyses/runway'] },
  { to: '/projects', label: 'Work', icon: 'receipt' },
  { to: '/car-costs', label: 'Car', icon: 'wrench' },
  { to: '/analyses', label: 'Reports', icon: 'chart' },
  { to: '/views', label: 'Your apps', icon: 'grid', also: ['/apps/'] },
  { to: '/timeline', label: 'Timeline', icon: 'activity' },
]

/** Whether a menu entry is the current page (Money covers its sub-pages). */
export function navActive(n: NavItem, path: string): boolean {
  if (n.end) return path === n.to
  if (n.to === '/analyses' && path === '/analyses/runway') return false
  if (path === n.to || path.startsWith(n.to + '/')) return true
  return !!n.also?.some(p => (p.endsWith('/') ? path.startsWith(p) : path === p))
}

export function Sidebar({ onNavigate, counts, onPull }: { onNavigate: () => void; counts: ShellCounts | null; onPull: () => void }) {
  const { status, settings } = useApp()
  const loc = useLocation()
  const title = settings?.title || status?.title || 'Pocket Insights'
  const readable = (counts?.sources || []).filter(s => s.readable)
  const demo = readable.length > 0 && readable.every(s => s.demo)
  const latest = readable.map(s => s.last_complete_at).filter(Boolean).sort().pop() || ''
  const failed = readable.filter(s => s.state === 'missing')
  const pending = counts?.pending || 0
  return (
    <aside className="sidebar" aria-label="Insights">
      <div className="sb-brand">
        <img src="/favicon.svg" alt="" className="sb-logo" />
        <span className="sb-title">{title !== 'Pocket Insights' ? title : <>Pocket <b>Insights</b></>}</span>
        {status?.version && <span className="sb-version" title={`Version ${status.version}`}>{/^v?\d+\.\d+/.test(status.version) ? 'v' + status.version.replace(/^v/, '').replace(/[-+].*$/, '') : status.version}</span>}
      </div>

      <nav className="sb-nav" aria-label="Sections">
        {NAV.map(n => (
          <NavLink key={n.to} to={n.to} end={n.end} onClick={onNavigate} className={() => `sb-nav-item ${navActive(n, loc.pathname) ? 'active' : ''}`}>
            <Icon name={n.icon} size={16} />{n.label}
          </NavLink>
        ))}
      </nav>

      {pending > 0 && (
        <NavLink to="/review" onClick={onNavigate} className={({ isActive }) => `sb-check ${isActive ? 'active' : ''}`}>
          <Icon name="review" size={16} />
          <span className="grow">To check</span>
          <span className="sb-check-n">{pending}</span>
        </NavLink>
      )}

      <div className="sb-foot-wrap">
        {readable.length > 0 && (
          <div className="sb-fresh">
            <Link to="/sources" onClick={onNavigate} className="sb-fresh-text" title="Linked apps and when they were read">
              <span className={`dot ${failed.length ? 'warn' : 'ok'}`} />
              <span className="ellipsis">{demo ? 'Invented demo data' : failed.length ? `${failed.length === 1 ? failed[0].name.replace('Pocket ', '') : failed.length + ' apps'}: last read failed` : `${readable.length} apps, read ${latest ? ago(latest) : 'not yet'}`}</span>
            </Link>
            {!demo && <button type="button" className="btn ghost icon-only sm" onClick={onPull} title="Read my apps again now (U)" aria-label="Read my apps again now"><Icon name="refresh" size={14} /></button>}
          </div>
        )}
        <div className="sb-foot">
          <Link to="/data" className="sb-foot-link" onClick={onNavigate}><Icon name="layers" size={15} />Data and sharing</Link>
          <Link to="/settings" className="sb-foot-link" onClick={onNavigate}><Icon name="settings" size={15} />Settings</Link>
        </div>
      </div>
    </aside>
  )
}
