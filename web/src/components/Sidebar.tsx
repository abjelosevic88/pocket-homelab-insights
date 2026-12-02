// Left column: the pages a person reads (Home, Money, Work, Car…), then
// their data (linked apps, what to check, coverage, matches), what is
// shared out (Pocket AI, the weekly note, Tables, Flows) and the tools for
// digging deeper, each under a small heading.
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
  if (n.to === '/analyses' && (path === '/analyses/runway' || path === '/analyses/experiments')) return false
  if (path === n.to || path.startsWith(n.to + '/')) return true
  return !!n.also?.some(p => (p.endsWith('/') ? path.startsWith(p) : path === p))
}

export function Sidebar({ onNavigate, counts, onPull }: { onNavigate: () => void; counts: ShellCounts | null; onPull: () => void }) {
  const { status, settings, user } = useApp()
  const loc = useLocation()
  const title = settings?.title || status?.title || 'Pocket Insights'
  const readable = (counts?.sources || []).filter(s => s.readable)
  const demo = readable.length > 0 && readable.every(s => s.demo)
  const latest = readable.map(s => s.last_complete_at).filter(Boolean).sort().pop() || ''
  const failed = readable.filter(s => s.state === 'missing')
  const pending = counts?.pending || 0
  const groups: { title: string; items: (NavItem & { count?: number })[] }[] = [
    { title: 'Your data', items: [
      { to: '/sources', label: 'Linked apps', icon: 'layers' },
      { to: '/review', label: 'To check', icon: 'review', count: pending },
      { to: '/coverage', label: 'Coverage', icon: 'calendar' },
      { to: '/matches', label: 'Places, people, things', icon: 'users' },
    ] },
    { title: 'Sharing', items: [
      { to: '/ai', label: 'Pocket AI', icon: 'sparkles' },
      { to: '/weekly', label: 'Weekly note', icon: 'note' },
      { to: '/outputs/tables', label: 'Into Pocket Tables', icon: 'share' },
      { to: '/outputs/flows', label: 'Day types to Flows', icon: 'zap' },
    ] },
    { title: 'Digging deeper', items: [
      { to: '/notebooks', label: 'Notebooks', icon: 'code' },
      { to: '/analyses/experiments', label: 'Self-experiments', icon: 'target' },
      ...(user?.role === 'admin' ? [{ to: '/homelab', label: 'Homelab', icon: 'server' }] : []),
    ] },
  ]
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

      {groups.map(g => (
        <section key={g.title} className="sb-sec">
          <h4 className="sb-h"><span className="sb-h-btn">{g.title}</span></h4>
          <nav className="sb-nav tight" aria-label={g.title}>
            {g.items.map(n => (
              <NavLink key={n.to} to={n.to} onClick={onNavigate} className={() => `sb-nav-item ${navActive(n, loc.pathname) ? 'active' : ''}`}>
                <Icon name={n.icon} size={16} />{n.label}
                {!!n.count && <span className="sb-check-n">{n.count}</span>}
              </NavLink>
            ))}
          </nav>
        </section>
      ))}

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
          <Link to="/settings" className="sb-foot-link" onClick={onNavigate}><Icon name="settings" size={15} />Settings</Link>
        </div>
      </div>
    </aside>
  )
}
