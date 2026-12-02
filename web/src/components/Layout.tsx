// The app shell: sidebar, top bar, search palette, shortcuts (the Pocket Calendar layout).
import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { useApp } from '../lib/app-context'
import type { Source } from '../lib/types'
import { Icon } from './icons'
import { Sidebar } from './Sidebar'
import { CommandPalette, type PaletteCommand } from './CommandPalette'
import { ShortcutsSheet } from './ShortcutsSheet'
import { Avatar, type Anchor, type MenuItem, Menu, MenuButton, modalOpen, rectOf, useIsMobile, useMediaQuery, useToast } from '../pocket-ui/ui'

const SIDEBAR_KEY = 'pis-sidebar'

/** Something changed (a pull, a review): the counts and the pages reload. */
export const announceChange = () => window.dispatchEvent(new CustomEvent('pis:changed'))
export function useOnChange(cb: () => void) {
  const ref = useRef(cb)
  ref.current = cb
  useEffect(() => {
    const h = () => ref.current()
    window.addEventListener('pis:changed', h)
    return () => window.removeEventListener('pis:changed', h)
  }, [])
}

/** The page's own name for the top bar breadcrumb. */
const CrumbCtx = createContext<(t: string) => void>(() => {})
export function useCrumb(title: string | undefined) {
  const set = useContext(CrumbCtx)
  useEffect(() => { set(title || ''); return () => set('') }, [title, set])
}

export interface ShellCounts { pending: number; sources: Source[] }

/** The shell's counts (what waits to be checked, the linked apps) for the pages. */
const ShellCtx = createContext<ShellCounts | null>(null)
export function useShell() { return useContext(ShellCtx) }

/** Pull every linked app now (in the background); the pages refresh as pulls land. */
export async function pullAll(sources: Source[], toast: (m: string, k?: 'err') => void) {
  const todo = sources.filter(s => !s.demo)
  if (todo.length === 0) { toast('Nothing to pull: this is demo data'); return }
  let started = 0
  for (const s of todo) {
    try { await api.post(`${V1}/sources/${s.app}/pull`); started++ } catch (e) { toast(`${s.name}: ${(e as Error).message}`, 'err') }
  }
  if (started) {
    toast(started === 1 ? 'Pulling one app…' : `Pulling ${started} apps…`)
    for (const ms of [3000, 8000, 20000]) setTimeout(announceChange, ms)
  }
}

export function actionItems(go: (to: string) => void, pull: () => void): MenuItem[] {
  return [
    { label: 'Read my apps again now', icon: 'refresh', hint: 'U', onSelect: pull },
    { label: 'To check', icon: 'review', hint: 'R', onSelect: () => go('/review') },
    'sep',
    { label: 'Data and sharing', icon: 'layers', onSelect: () => go('/data') },
  ]
}

export default function Layout() {
  const navigate = useNavigate()
  const loc = useLocation()
  const { toast } = useToast()
  const mobile = useIsMobile()
  const narrow = useMediaQuery('(max-width: 1099px)')
  const drawer = mobile || narrow
  const [sidebarOpen, setSidebarOpen] = useState(() => !drawer && localStorage.getItem(SIDEBAR_KEY) !== '0')
  useEffect(() => { setSidebarOpen(!drawer && localStorage.getItem(SIDEBAR_KEY) !== '0') }, [drawer])
  const drawerOpenedAt = useRef(0)
  const toggleSidebar = () => setSidebarOpen(o => { drawerOpenedAt.current = performance.now(); const n = !o; if (!drawer) localStorage.setItem(SIDEBAR_KEY, n ? '1' : '0'); return n })
  const closeDrawer = () => { if (drawer) setSidebarOpen(false) }
  useEffect(() => { document.querySelector('.content')?.scrollTo({ top: 0 }) }, [loc.pathname])

  const [crumb, setCrumbRaw] = useState('')
  const setCrumb = useCallback((t: string) => setCrumbRaw(t), [])

  const [counts, setCounts] = useState<ShellCounts | null>(null)
  const load = useCallback(() => {
    Promise.all([
      api.get<{ sources: Source[] }>(`${V1}/sources`).catch(() => ({ sources: [] as Source[] })),
      api.get<{ pending: unknown[]; work?: { pending: unknown[] }; money?: { pending: { also?: string }[] } }>(`${V1}/queue`).catch(() => ({ pending: [], work: { pending: [] }, money: { pending: [] } })),
    ]).then(([s, q]) => setCounts({ sources: s.sources, pending: q.pending.length + (q.work?.pending.length || 0) + (q.money?.pending.filter(p => !p.also).length || 0) }))
  }, [])
  useEffect(() => { load() }, [loc.pathname, load])
  useOnChange(load)

  const [palette, setPalette] = useState(false)
  const [shortcuts, setShortcuts] = useState(false)
  const [fabMenu, setFabMenu] = useState<Anchor | null>(null)
  const pull = () => { closeDrawer(); pullAll(counts?.sources || [], toast) }
  const go = (to: string) => { closeDrawer(); navigate(to) }

  useEffect(() => {
    const open = () => setShortcuts(true)
    window.addEventListener('pis:shortcuts', open)
    return () => window.removeEventListener('pis:shortcuts', open)
  }, [])
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setPalette(p => !p); return }
      if (e.metaKey || e.ctrlKey || e.altKey) return
      if (t.closest('input, textarea, select, [contenteditable="true"]') || modalOpen() || document.querySelector('.menu, .popover, .sel-pop')) return
      const to = (p: string) => { e.preventDefault(); navigate(p) }
      switch (e.key) {
        case '/': e.preventDefault(); setPalette(true); break
        case '?': e.preventDefault(); setShortcuts(true); break
        case 'h': to('/'); break
        case 'm': to('/money'); break
        case 'w': to('/projects'); break
        case 'c': to('/car-costs'); break
        case 't': to('/timeline'); break
        case 'r': to('/review'); break
        case 'd': to('/data'); break
        case 'g': to('/coverage'); break
        case 'l': to('/sources'); break
        case 'u': e.preventDefault(); pull(); break
        case ',': to('/settings'); break
        case '[': e.preventDefault(); toggleSidebar(); break
      }
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }) // eslint-disable-line react-hooks/exhaustive-deps

  const commands: PaletteCommand[] = [
    { id: 'home', label: 'Home', icon: 'home', hint: 'H', run: () => navigate('/') },
    { id: 'money', label: 'Money', icon: 'wallet', hint: 'M', keywords: 'spending income cash flow forecast categories', run: () => navigate('/money') },
    { id: 'unusual', label: 'Unusual spending', icon: 'zap', keywords: 'money big payments flagged', run: () => navigate('/spending') },
    { id: 'runway', label: 'How long the money lasts', icon: 'hourglass', keywords: 'runway simulator savings', run: () => navigate('/analyses/runway') },
    { id: 'work', label: 'Work', icon: 'receipt', hint: 'W', keywords: 'time invoicing hours invoices clients rate projects', run: () => navigate('/projects') },
    { id: 'car', label: 'Car', icon: 'wrench', hint: 'C', keywords: 'garage money fuel service repair vehicle', run: () => navigate('/car-costs') },
    { id: 'reports', label: 'Reports', icon: 'chart', keywords: 'analyses year places habits', run: () => navigate('/analyses') },
    { id: 'apps', label: 'Your apps', icon: 'grid', keywords: 'views records', run: () => navigate('/views') },
    { id: 'timeline', label: 'Timeline', icon: 'activity', hint: 'T', keywords: 'everything day history', run: () => navigate('/timeline') },
    { id: 'review', label: 'To check', icon: 'review', hint: 'R', keywords: 'possible duplicates confirm same separate review', run: () => navigate('/review') },
    { id: 'data', label: 'Data and sharing', icon: 'layers', hint: 'D', keywords: 'linked apps coverage sharing notebooks', run: () => navigate('/data') },
    { id: 'sources', label: 'Linked apps', icon: 'layers', hint: 'L', keywords: 'core link export pulls', run: () => navigate('/sources') },
    { id: 'coverage', label: 'Coverage calendar', icon: 'calendar', hint: 'G', keywords: 'gaps days logging', run: () => navigate('/coverage') },
    { id: 'notebooks', label: 'Notebooks', icon: 'code', keywords: 'sql query chart', run: () => navigate('/notebooks') },
    { id: 'weekly', label: 'Weekly note in Pocket Notes', icon: 'note', keywords: 'notes summary sunday review', run: () => navigate('/weekly') },
    { id: 'ai', label: 'Pocket AI access', icon: 'sparkles', keywords: 'ask assistant privacy', run: () => navigate('/ai') },
    { id: 'pull', label: 'Read my apps again now', icon: 'refresh', hint: 'U', keywords: 'pull sync refresh import', run: pull },
    { id: 'settings', label: 'Settings', icon: 'settings', hint: ',', run: () => navigate('/settings') },
    { id: 'privacy', label: 'Settings: privacy', icon: 'lock', keywords: 'tier ai private', run: () => navigate('/settings/privacy') },
    { id: 'cats', label: 'Settings: car categories', icon: 'tag', keywords: 'money category car fuel', run: () => navigate('/settings/car') },
    { id: 'shortcuts', label: 'Keyboard shortcuts', icon: 'keyboard', hint: '?', run: () => setShortcuts(true) },
  ]

  return (
    <ShellCtx.Provider value={counts}>
    <CrumbCtx.Provider value={setCrumb}>
      <div className={`app ${sidebarOpen ? 'with-sidebar' : 'no-sidebar'} ${mobile ? 'is-mobile' : ''} ${drawer ? 'drawer-mode' : ''}`}>
        {drawer && sidebarOpen && <div className="drawer-backdrop" onClick={e => { if (e.timeStamp - drawerOpenedAt.current > 400) setSidebarOpen(false) }} />}
        <div className={`sidebar-wrap ${sidebarOpen ? 'open' : ''}`}>
          <Sidebar onNavigate={closeDrawer} counts={counts} onPull={pull} />
        </div>
        <div className="main">
          <TopBar onMenu={toggleSidebar} onPalette={() => setPalette(true)} mobile={mobile} compact={narrow} sidebarOpen={sidebarOpen} crumb={crumb} />
          <main className="content"><div className="content-inner"><Outlet /></div></main>
        </div>
        {mobile && <button type="button" className="fab" aria-label="Actions" title="Actions" aria-haspopup="menu" aria-expanded={!!fabMenu} onClick={e => setFabMenu(fabMenu ? null : rectOf(e.currentTarget))}><Icon name="refresh" size={22} strokeWidth={2.2} /></button>}
        {fabMenu && <Menu anchor={fabMenu} align="right" items={actionItems(go, pull)} onClose={() => setFabMenu(null)} width={250} />}
        {palette && <CommandPalette onClose={() => setPalette(false)} commands={commands} />}
        {shortcuts && <ShortcutsSheet onClose={() => setShortcuts(false)} />}
      </div>
    </CrumbCtx.Provider>
    </ShellCtx.Provider>
  )
}

const SECTION: Record<string, [string, string]> = {
  '': ['Home', '/'], money: ['Money', '/money'], 'cash-flow': ['Money', '/money'], spending: ['Money', '/money'], projects: ['Work', '/projects'], 'car-costs': ['Car', '/car-costs'],
  analyses: ['Reports', '/analyses'], views: ['Your apps', '/views'], apps: ['Your apps', '/views'], timeline: ['Timeline', '/timeline'], review: ['To check', '/review'],
  data: ['Data and sharing', '/data'], sources: ['Data and sharing', '/data'], coverage: ['Data and sharing', '/data'], matches: ['Data and sharing', '/data'], notebooks: ['Data and sharing', '/data'],
  weekly: ['Data and sharing', '/data'], outputs: ['Data and sharing', '/data'], ai: ['Data and sharing', '/data'], homelab: ['Homelab', '/homelab'],
}

function TopBar({ onMenu, onPalette, mobile, compact, sidebarOpen, crumb }: { onMenu: () => void; onPalette: () => void; mobile: boolean; compact: boolean; sidebarOpen: boolean; crumb: string }) {
  const { user, themeMode, setThemeMode, status, setUser } = useApp()
  const navigate = useNavigate()
  const loc = useLocation()
  const [section, sectionTo] = SECTION[loc.pathname.split('/')[1] || ''] || ['', '/']
  const signOut = async () => { await api.post(`${V1}/auth/logout`).catch(() => {}); setUser(null); navigate('/login') }
  const avatarMenu = (): MenuItem[] => [
    { heading: user?.name || user?.email || '' },
    { label: 'Profile', icon: 'user', onSelect: () => navigate('/settings/profile') },
    { label: 'Settings', icon: 'settings', onSelect: () => navigate('/settings'), hint: ',' },
    { label: 'Keyboard shortcuts', icon: 'keyboard', onSelect: () => window.dispatchEvent(new CustomEvent('pis:shortcuts')), hint: '?' },
    'sep',
    { heading: 'Appearance' },
    { label: 'System', checked: themeMode === 'system', onSelect: () => setThemeMode('system') },
    { label: 'Light', checked: themeMode === 'light', onSelect: () => setThemeMode('light') },
    { label: 'Dark', checked: themeMode === 'dark', onSelect: () => setThemeMode('dark') },
    ...(status?.auth_mode === 'local' ? ['sep' as const, { label: 'Sign out', icon: 'log-out', onSelect: signOut }] : []),
  ]
  return (
    <header className="topbar">
      <button type="button" className="btn ghost icon-only" onClick={onMenu} aria-label={sidebarOpen ? 'Hide the sidebar' : 'Show the sidebar'} title="Menu ([)"><Icon name={mobile || compact ? 'menu' : 'sidebar'} size={18} /></button>
      <h1 className="range-title">
        {crumb ? <><button type="button" className="crumb" onClick={() => navigate(sectionTo)}>{section}</button><Icon name="chevron-right" size={16} className="crumb-sep" /><span className="ellipsis">{crumb}</span></> : section}
      </h1>
      <span className="spacer" />
      <button type="button" className="btn ghost icon-only" onClick={onPalette} aria-label="Search" title="Search (⌘K or /)"><Icon name="search" size={18} /></button>
      <MenuButton label="Account" className="avatar-btn" align="right" width={220} items={avatarMenu}>
        <Avatar name={user?.name} email={user?.email} size={30} />
      </MenuButton>
    </header>
  )
}
