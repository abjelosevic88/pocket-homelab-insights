import React, { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { useApp } from '../lib/app-context'
import type { APIToken, CarResponse, ModelsResponse, PrivacyResponse, Settings as SettingsT, StepResult, StorageResponse, User } from '../lib/types'
import { APP_NAME } from '../lib/insights'
import { DATE_FORMATS, TIME_FORMATS, fmtBytes, fmtDateTime, type DateFormat, type TimeFormat } from '../lib/format'
import { Avatar, Confirm, CoreHint, Field, Loading, Modal, Segmented, SettingRow, Switch, Tabs, useAsync, useIsMobile, useToast } from '../pocket-ui/ui'
import { Icon } from '../components/icons'
import { Select } from '../pocket-ui/Select'
import { ShortcutsSheet } from '../components/ShortcutsSheet'
import { ShareWithAdmins } from './Homelab'

type TabId = 'general' | 'pulls' | 'car' | 'share' | 'privacy' | 'models' | 'storage' | 'notifications' | 'profile' | 'people' | 'tokens' | 'data' | 'about'

const TABS: { id: TabId; label: string; icon: string; sub: string }[] = [
  { id: 'general', label: 'General', icon: 'sliders', sub: 'The name of this box, and how dates and times look.' },
  { id: 'pulls', label: 'Pulls', icon: 'refresh', sub: 'When Insights reads your linked apps, and how much it may take in one go.' },
  { id: 'car', label: 'Car costs', icon: 'wrench', sub: 'Which Pocket Money categories count as car costs.' },
  { id: 'share', label: 'Share with admins', icon: 'share', sub: 'Share your hosting costs from Pocket Money with the admins’ homelab view, as monthly totals.' },
  { id: 'privacy', label: 'Privacy', icon: 'lock', sub: 'The privacy tier of each linked app, and of every view made from them.' },
  { id: 'models', label: 'Models & checks', icon: 'database', sub: 'The built-in steps that clean and join your data, and the checks after each one.' },
  { id: 'storage', label: 'Storage & history', icon: 'archive', sub: 'How much Insights holds for you, how long history is kept, and what each pull changed.' },
  { id: 'notifications', label: 'Notifications', icon: 'bell', sub: 'Where notices go when a pull fails a check or a link is switched off.' },
  { id: 'profile', label: 'Profile', icon: 'user', sub: 'Your name, email and password.' },
  { id: 'people', label: 'People', icon: 'users', sub: 'Everyone who has an account on this box.' },
  { id: 'tokens', label: 'API & shortcuts', icon: 'key', sub: 'Personal tokens for scripts and dashboards.' },
  { id: 'data', label: 'Backup & data', icon: 'database', sub: 'Download the database, export your reviews.' },
  { id: 'about', label: 'About', icon: 'info', sub: 'Version, numbers and the server.' },
]

export default function Settings() {
  const { tab: raw } = useParams()
  const navigate = useNavigate()
  const mobile = useIsMobile()
  const tab: TabId = TABS.find(t => t.id === raw)?.id || 'general'
  const current = TABS.find(t => t.id === tab)!
  const go = (id: TabId) => navigate(`/settings/${id}`, { replace: true })
  useEffect(() => { document.querySelector('.set-content')?.scrollTo({ top: 0 }) }, [tab])
  useEffect(() => {
    const h = (e: KeyboardEvent) => { if (e.key === 'Escape' && !document.querySelector('.modal-backdrop, .menu, .sel-pop')) navigate('/') }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [navigate])
  return (
    <div className="set-page">
      <header className="set-header">
        <button type="button" className="btn ghost icon-only" aria-label="Back" title="Back (esc)" onClick={() => navigate('/')}><Icon name="chevron-left" size={18} /></button>
        <img src="/favicon.svg" alt="" width={24} height={24} className="set-logo" />
        <h1>Settings</h1>
      </header>
      {mobile && <div className="set-tabs-mobile"><Tabs tabs={TABS.map(t => ({ id: t.id, label: t.label, icon: t.icon }))} value={tab} onChange={go} /></div>}
      <div className="set-body">
        {!mobile && (
          <nav className="set-nav" aria-label="Settings sections">
            {TABS.map(t => (
              <button key={t.id} type="button" className={`set-nav-item ${t.id === tab ? 'active' : ''}`} aria-current={t.id === tab ? 'page' : undefined} onClick={() => go(t.id)}>
                <Icon name={t.icon} size={16} />{t.label}
              </button>
            ))}
          </nav>
        )}
        <main className="set-content">
          <div className="set-inner" key={tab}>
            <div className="set-title"><h2>{current.label}</h2><p>{current.sub}</p></div>
            {tab === 'general' && <General />}
            {tab === 'pulls' && <Pulls />}
            {tab === 'car' && <CarCategories />}
            {tab === 'share' && <ShareWithAdmins />}
            {tab === 'privacy' && <Privacy />}
            {tab === 'models' && <Models />}
            {tab === 'storage' && <Storage />}
            {tab === 'notifications' && <Notifications />}
            {tab === 'profile' && <Profile />}
            {tab === 'people' && <Users />}
            {tab === 'tokens' && <Tokens />}
            {tab === 'data' && <Data />}
            {tab === 'about' && <About />}
          </div>
        </main>
      </div>
    </div>
  )
}

function Section({ title, sub, icon, actions, children }: { title: React.ReactNode; sub?: React.ReactNode; icon?: string; actions?: React.ReactNode; children?: React.ReactNode }) {
  return (
    <section className="set-section">
      <div className="set-section-head">
        {icon && <span className="set-app-ico"><Icon name={icon} size={17} /></span>}
        <div className="grow"><h3>{title}</h3>{sub && <p>{sub}</p>}</div>
        {actions && <div className="row">{actions}</div>}
      </div>
      {children && <div className="set-section-body">{children}</div>}
    </section>
  )
}

function useSettingsForm() {
  const { settings, setSettings, user } = useApp()
  const { toast } = useToast()
  const [f, setF] = useState<SettingsT | null>(settings)
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (!f && settings) setF(settings) }, [settings]) // eslint-disable-line react-hooks/exhaustive-deps
  const save = async (patch?: Partial<SettingsT>) => {
    if (!f) return
    setBusy(true)
    try { const s = await api.put<SettingsT>(`${V1}/settings`, { ...f, ...patch }); setSettings(s); setF(s); toast('Saved') } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return { f, setF, save, busy, isAdmin: user?.role === 'admin' }
}

function General() {
  const { f, setF, save, busy, isAdmin } = useSettingsForm()
  if (!f) return <Loading />
  return (
    <div className="stack loose">
      {isAdmin && <Section title="This box" icon="home">
        <SettingRow title="Name" help="Shown in the sidebar and the browser tab, for everyone."><input value={f.title} onChange={e => setF({ ...f, title: e.target.value })} maxLength={60} /></SettingRow>
      </Section>}
      <Section title="Dates and times" icon="calendar">
        <SettingRow title="Dates"><Select value={f.date_format} onChange={v => setF({ ...f, date_format: v as DateFormat })} options={DATE_FORMATS.map(d => ({ value: d.id, label: d.label }))} /></SettingRow>
        <SettingRow title="Times"><Select value={f.time_format} onChange={v => setF({ ...f, time_format: v as TimeFormat })} options={TIME_FORMATS.map(d => ({ value: d.id, label: d.label }))} /></SettingRow>
        <SettingRow title="Weeks start on"><Segmented value={f.week_start} onChange={v => setF({ ...f, week_start: v })} options={[{ value: 1, label: 'Monday' }, { value: 7, label: 'Sunday' }, { value: 6, label: 'Saturday' }]} /></SettingRow>
      </Section>
      <div className="row"><button type="button" className="btn primary" disabled={busy} onClick={() => save()}>Save</button></div>
    </div>
  )
}

function Pulls() {
  const { f, save, busy } = useSettingsForm()
  if (!f) return <Loading />
  const end = (f.pull_window_start + f.pull_window_hours) % 24
  const hh = (h: number) => `${String(h).padStart(2, '0')}:00`
  return (
    <div className="stack loose">
      {!f.core_configured && <div className="callout"><Icon name="info" size={15} /><span>Insights reads other apps only through Pocket Core links. <CoreHint /></span></div>}
      <Section title="Every night" icon="moon">
        <SettingRow title="Pull my linked apps each night" help={`Between ${hh(f.pull_window_start)} and ${hh(end)}, at a time of its own for each of your apps, so the server never pulls everything at once.`}>
          <Switch checked={f.nightly_pull} disabled={busy} onChange={v => save({ nightly_pull: v })} />
        </SettingRow>
      </Section>
      <Section title="Limits" icon="shield" sub="Set by the admin of the box (PULL_MAX_BYTES, PULL_WINDOW_START, PULL_WINDOW_HOURS).">
        <dl className="set-dl">
          <div><dt>Largest export</dt><dd>{fmtBytes(f.pull_max_bytes)} per app per pull. A bigger export is cut short and not kept; the previous result stays.</dd></div>
          <div><dt>History</dt><dd>One snapshot a day for 30 days, then one a month. A record deleted in its app is hidden at once from all of them and removed from the files within the hour.</dd></div>
        </dl>
      </Section>
    </div>
  )
}

function CarCategories() {
  const { f, save, busy } = useSettingsForm()
  const { data } = useAsync(() => api.get<CarResponse>(`${V1}/views/car-costs?from=&to=`), [])
  if (!f) return <Loading />
  const cats = (data?.categories || []).filter(c => c.kind !== 'income')
  const byId = new Map(cats.map(c => [c.id, c]))
  const name = (id: number) => { const c = byId.get(id); if (!c) return `#${id}`; const p = byId.get(c.parent_id); return p ? `${p.name} › ${c.name}` : c.name }
  const chosen = f.car_categories || []
  const found = data?.view?.car_categories || []
  const toggle = (id: number) => save({ car_categories: chosen.includes(id) ? chosen.filter(x => x !== id) : [...chosen, id] })
  return (
    <div className="stack loose">
      <Section title="Money categories that are car costs" icon="tag" sub="A Money expense in one of these (or under one of them) counts as a car cost. With none chosen, Insights takes every category whose name says car, auto, vehicle or fuel, the way Garage picks one when it books a cost.">
        {!data ? <Loading /> : !data.available ? <p className="muted">Pocket Money is not linked yet, so its categories are not known here.</p> : (
          <div className="stack">
            <p className="small">{chosen.length ? <>You chose: <b>{chosen.map(name).join(', ')}</b>.</> : <>Found by name: <b>{found.map(c => c.name).join(', ') || 'none'}</b>.</>}</p>
            <div className="chips">
              {cats.map(c => (
                <button key={c.id} type="button" disabled={busy} className={`chip ${chosen.includes(c.id) ? 'active' : ''}`} onClick={() => toggle(c.id)}>{chosen.includes(c.id) && <Icon name="check" size={12} />}{name(c.id)}</button>
              ))}
            </div>
            {chosen.length > 0 && <div><button type="button" className="btn ghost sm" disabled={busy} onClick={() => save({ car_categories: [] })}>Go back to finding them by name</button></div>}
          </div>
        )}
      </Section>
    </div>
  )
}

function Notifications() {
  const { f, setF, save, busy } = useSettingsForm()
  const { toast } = useToast()
  if (!f) return <Loading />
  const test = async () => { const r = await api.post<{ ok: boolean; error?: string }>(`${V1}/notify/test`); toast(r.ok ? 'Sent' : r.error || 'Failed', r.ok ? undefined : 'err') }
  return (
    <div className="stack loose">
      <Section title="Where notices go" icon="bell" sub="Notices always show on the Overview. Add an Apprise, ntfy or JSON webhook address to get them on your phone too.">
        <SettingRow title="Address"><input value={f.notify_url} onChange={e => setF({ ...f, notify_url: e.target.value })} placeholder="https://ntfy.example.org/insights" /></SettingRow>
        <SettingRow title="Format"><Segmented value={f.notify_format} onChange={v => setF({ ...f, notify_format: v })} options={[{ value: 'apprise', label: 'Apprise' }, { value: 'ntfy', label: 'ntfy' }, { value: 'json', label: 'JSON' }]} /></SettingRow>
        <div className="row"><button type="button" className="btn primary" disabled={busy} onClick={() => save()}>Save</button><button type="button" className="btn" disabled={!f.notify_configured} onClick={test}>Send a test</button></div>
      </Section>
    </div>
  )
}

function Users() {
  const { user, users, reloadMeta, status } = useApp()
  const { toast } = useToast()
  const [edit, setEdit] = useState<Partial<User> | null>(null)
  const [del, setDel] = useState<User | null>(null)
  const isAdmin = user?.role === 'admin'
  const run = async (fn: () => Promise<unknown>, msg: string) => { try { await fn(); await reloadMeta(); toast(msg) } catch (e) { toast((e as Error).message, 'err') } }
  return (
    <Section title="People on this box" actions={isAdmin && <button type="button" className="btn primary sm" onClick={() => setEdit({ role: 'member' })}><Icon name="plus" size={14} />Add person</button>}
      sub="Everyone signs in with their own account, links their own apps and sees only their own data. Admins manage accounts; they never see anyone else’s data.">
      <div className="set-people">
        {users.map(u => (
          <div key={u.id} className="set-person">
            <Avatar name={u.name} email={u.email} size={34} />
            <div className="grow">
              <div className="set-person-name">{u.name || <span className="muted">—</span>}{u.id === user?.id && <span className="badge">you</span>}{u.role === 'admin' && <span className="badge accent">admin</span>}</div>
              <div className="muted small ellipsis">{u.email}</div>
            </div>
            {isAdmin && <span className="row" style={{ justifyContent: 'flex-end' }}><button type="button" className="btn ghost sm" onClick={() => setEdit(u)}>Edit</button>{u.id !== user?.id && <button type="button" className="btn ghost sm danger-text" onClick={() => setDel(u)}>Remove</button>}</span>}
          </div>
        ))}
      </div>
      {status?.auth_mode !== 'local' && <p className="muted small mt">Auth mode is <code>{status?.auth_mode}</code>: users are created automatically on first visit; passwords are not used here.</p>}
      {edit && <UserModal user={edit} local={status?.auth_mode === 'local'} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); reloadMeta() }} />}
      {del && <Confirm confirmLabel="Remove" title={`Remove ${del.name || del.email}?`} message="Their account is deleted together with everything Insights holds for them." onCancel={() => setDel(null)} onConfirm={() => { const d = del; setDel(null); run(() => api.del(`${V1}/users/${d.id}`), 'User removed') }} />}
    </Section>
  )
}

function UserModal({ user, local, onClose, onSaved }: { user: Partial<User>; local: boolean; onClose: () => void; onSaved: () => void }) {
  const { toast } = useToast()
  const [f, setF] = useState({ name: user.name || '', email: user.email || '', password: '', role: user.role || 'member' })
  const [busy, setBusy] = useState(false)
  const save = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    try { if (user.id) await api.put(`${V1}/users/${user.id}`, f); else await api.post(`${V1}/users`, f); toast(user.id ? 'User saved' : 'User added'); onSaved() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={user.id ? 'Edit person' : 'Add a person'} onClose={onClose} size="sm">
      <form onSubmit={save} className="grid" style={{ gap: 14 }}>
        <Field label="Name"><input value={f.name} onChange={e => setF({ ...f, name: e.target.value })} autoFocus required maxLength={60} /></Field>
        <Field label="Email" help="Used to sign in."><input type="email" value={f.email} onChange={e => setF({ ...f, email: e.target.value })} required /></Field>
        {local && <Field label={user.id ? 'New password (leave empty to keep)' : 'Password'} help="At least 8 characters."><input type="password" value={f.password} onChange={e => setF({ ...f, password: e.target.value })} minLength={user.id ? 0 : 8} required={!user.id} autoComplete="new-password" /></Field>}
        <Field group label="Role"><Segmented value={f.role} onChange={v => setF({ ...f, role: v })} options={[{ value: 'member', label: 'Member' }, { value: 'admin', label: 'Admin' }]} /></Field>
        <div className="form-actions"><button type="button" className="btn" onClick={onClose}>Cancel</button><button className="btn primary" disabled={busy}>{user.id ? 'Save' : 'Add person'}</button></div>
      </form>
    </Modal>
  )
}

function Profile() {
  const { user, setUser, status } = useApp()
  const { toast } = useToast()
  const [f, setF] = useState({ name: user?.name || '', email: user?.email || '', current_password: '', new_password: '' })
  const [busy, setBusy] = useState(false)
  const save = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    try { setUser(await api.put(`${V1}/auth/me`, f)); setF(x => ({ ...x, current_password: '', new_password: '' })); toast('Profile saved') } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <form onSubmit={save} className="stack loose">
      <div className="set-profile">
        <Avatar name={user?.name} email={user?.email} size={56} />
        <div className="grow"><h3>{user?.name || user?.email}</h3><p className="muted small">{user?.email} · {user?.role}</p></div>
      </div>
      <Section title="You">
        <div className="stack">
          <Field label="Name"><input value={f.name} onChange={e => setF({ ...f, name: e.target.value })} /></Field>
          <Field label="Email"><input type="email" value={f.email} onChange={e => setF({ ...f, email: e.target.value })} /></Field>
        </div>
      </Section>
      {status?.auth_mode === 'local' && <Section title="Password" sub="Leave empty to keep the current one."><div className="stack">
        <Field label="Current password"><input type="password" value={f.current_password} onChange={e => setF({ ...f, current_password: e.target.value })} autoComplete="current-password" /></Field>
        <Field label="New password" help="At least 8 characters."><input type="password" value={f.new_password} onChange={e => setF({ ...f, new_password: e.target.value })} autoComplete="new-password" /></Field>
      </div></Section>}
      <div className="row"><button className="btn primary" disabled={busy}>Save changes</button></div>
    </form>
  )
}

function Tokens() {
  const { toast } = useToast()
  const { settings } = useApp()
  const { data, reload } = useAsync(() => api.get<APIToken[]>(`${V1}/tokens`), [])
  const [name, setName] = useState('')
  const [fresh, setFresh] = useState('')
  const [del, setDel] = useState<APIToken | null>(null)
  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    try { const r = await api.post<{ token: string }>(`${V1}/tokens`, { name: name || 'token' }); setFresh(r.token); setName(''); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const base = settings?.base_url || window.location.origin
  return (
    <div className="stack loose">
      <Section title="Personal tokens" icon="key" sub={<>Use as <code>Authorization: Bearer &lt;token&gt;</code>. A token acts as you and reads what you can read. See <code>docs/api.md</code>.</>}>
        <form onSubmit={create} className="row mb"><input value={name} onChange={e => setName(e.target.value)} placeholder="Token name (e.g. Homepage)" /><button className="btn primary"><Icon name="plus" size={15} />Create</button></form>
        {fresh && <div className="set-fresh mb"><div className="row"><Icon name="check-circle" size={16} /><b>Copy it now — it is shown once.</b></div><pre className="mono">{fresh}</pre></div>}
        {data && data.length > 0 ? (
          <table className="table compact">
            <thead><tr><th>Name</th><th>Prefix</th><th>Last used</th><th>Created</th><th /></tr></thead>
            <tbody>{data.map(t => <tr key={t.id}><td>{t.name}</td><td className="mono">{t.prefix}…</td><td className="muted">{t.last_used_at ? fmtDateTime(t.last_used_at) : 'never'}</td><td className="muted">{fmtDateTime(t.created_at)}</td><td className="right"><button type="button" className="btn ghost sm danger-text" onClick={() => setDel(t)}>Revoke</button></td></tr>)}</tbody>
          </table>
        ) : <p className="muted">No tokens yet.</p>}
        {del && <Confirm confirmLabel="Revoke" title={`Revoke “${del.name}”?`} message="Anything using this token stops working immediately." onCancel={() => setDel(null)} onConfirm={async () => { await api.del(`${V1}/tokens/${del.id}`); setDel(null); reload() }} />}
      </Section>
      <Section title="Endpoints" icon="code" sub={<>At <code>{base}/api/v1</code>.</>}>
        <dl className="set-dl">
          <div><dt><code>GET /views/car-costs?from=&amp;to=</code></dt><dd className="muted">The car-cost view: confirmed, to review, left out, each with its records.</dd></div>
          <div><dt><code>GET /coverage?days=91</code></dt><dd className="muted">Records per app per day, and which days are complete, stale or hidden.</dd></div>
          <div><dt><code>GET /sources</code></dt><dd className="muted">Your linked apps, their state and last pull.</dd></div>
          <div><dt><code>GET /queue</code></dt><dd className="muted">Possible duplicates waiting for you (car costs and work sessions).</dd></div>
          <div><dt><code>GET /views/projects?from=&amp;to=</code></dt><dd className="muted">Project economics: hours, invoiced, paid and the effective rate, per client and invoice.</dd></div>
          <div><dt><code>GET /timeline?from=&amp;to=&amp;app=</code></dt><dd className="muted">Everything from every linked app, in time order.</dd></div>
          <div><dt><code>GET /readiness</code></dt><dd className="muted">Whether each view can be trusted, and what is missing.</dd></div>
          <div><dt><code>GET /measures</code></dt><dd className="muted">The counting rule of every measure.</dd></div>
        </dl>
      </Section>
    </div>
  )
}

function Data() {
  const { user } = useApp()
  return (
    <div className="stack loose">
      {user?.role === 'admin' && <Section title="Database backup" icon="database" sub="The whole box, every account — admins only.">
        <p className="muted">A consistent copy of the SQLite database (<code>VACUUM INTO</code>): links, reviews, settings and the record of every pull. The Parquet snapshots are not in it; they are copies of your apps and come back with the next pull. After a restore, Insights hides everything until Pocket Core and a fresh pull confirm what is still allowed and still exists.</p>
        <a className="btn primary" href={`${V1}/backup`}><Icon name="download" size={15} />Download database</a>
      </Section>}
      <Section title="Export" icon="archive" sub="Your own work in Insights as JSON: your reviews (same / separate), the clients you chose for Pocket Time projects, your privacy tiers and your car categories. The records themselves live in their apps.">
        <div className="row wrap"><a className="btn" href={`${V1}/export.json`}><Icon name="download" size={15} />Export JSON</a></div>
      </Section>
    </div>
  )
}

function About() {
  const { data, error } = useAsync(() => api.get<Record<string, unknown>>(`${V1}/settings/system`), [])
  const [keys, setKeys] = useState(false)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const counts = (data.counts || {}) as Record<string, number>
  const core = (data.core || {}) as { configured?: boolean; registered?: boolean; url?: string; error?: string }
  const tiles: [string, number | undefined, string][] = [['Pulls', counts.pulls, 'refresh'], ['Snapshots', counts.snapshots, 'archive'], ['Reviews', counts.decisions, 'review'], ['Deleted records', counts.tombstones, 'trash']]
  const rows: [string, React.ReactNode][] = [
    ['Version', <code key="v">{String(data.version)}</code>],
    ['Uptime', String(data.uptime)],
    ['Runtime', `${String(data.go)} · ${String(data.os)}/${String(data.arch)} · DuckDB ${String(data.duckdb || '?')}`],
    ['Time zone', String(data.timezone)],
    ['Sign-in', String(data.auth_mode)],
    ['Pocket Core', core.configured ? (core.registered ? <span key="c" className="ok">connected · {core.url}</span> : <span key="c" className="bad">{core.error || 'not registered yet'}</span>) : <span key="c" className="muted">not configured</span>],
    ['Database', <span key="db"><code>{String(data.db_path)}</code> · {fmtBytes(Number(data.db_bytes))}</span>],
    ['Your snapshots', fmtBytes(Number(data.lake_bytes))],
    ['People', `${counts.users ?? 0} accounts on this box`],
  ]
  return (
    <div className="stack loose">
      <div className="set-about-hero">
        <img src="/favicon.svg" alt="" width={48} height={48} />
        <div>
          <h3>Pocket Insights</h3>
          <p className="muted small">Reads your data from your other Pocket apps (only the ones you link, only through Pocket Core), links records that belong together and shows views you can check against the originals. One binary, one SQLite file plus Parquet snapshots, one volume.</p>
        </div>
      </div>
      <div className="set-stats">
        {tiles.map(([label, n, icon]) => (
          <div key={label} className="set-stat"><Icon name={icon} size={16} /><span className="set-stat-n tnum">{(n ?? 0).toLocaleString()}</span><span className="set-stat-l">{label}</span></div>
        ))}
      </div>
      <Section title="This server">
        <dl className="set-dl">
          {rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}
        </dl>
      </Section>
      <div className="row wrap">
        <button type="button" className="btn" onClick={() => setKeys(true)}><Icon name="keyboard" size={15} />Keyboard shortcuts</button>
        <a className="btn" href="https://github.com/abjelosevic88/pocket-homelab-insights" target="_blank" rel="noreferrer"><Icon name="external" size={15} />Project on GitHub</a>
      </div>
      <p className="muted small">Open source (MIT). Part of the Pocket apps. Insights only reads; it never changes anything in your other apps. AI is not used.</p>
      {keys && <ShortcutsSheet onClose={() => setKeys(false)} />}
    </div>
  )
}

// ---- privacy tiers ----

function Privacy() {
  const { toast } = useToast()
  const { data, error, reload } = useAsync(() => api.get<PrivacyResponse>(`${V1}/privacy`), [])
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const save = async (app: string, tier: string) => {
    try { await api.put(`${V1}/privacy`, { app, tier }); toast('Saved'); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  return (
    <div className="stack loose">
      <div className="callout info"><Icon name="info" size={15} /><span>{data.note}</span></div>
      <Section title="Linked apps" icon="lock" sub="Each app has a tier. A table, view or result gets the strictest tier of the tables it reads: one Tier C input makes the whole view Tier C.">
        {data.apps.map(a => (
          <SettingRow key={a.app} title={a.name} help={`${data.meaning[a.tier]}${a.tier !== a.default ? ` (default ${a.default})` : ''}`}>
            <Segmented size="sm" value={a.tier} onChange={t => save(a.app, t)} options={['A', 'B', 'C'].map(t => ({ value: t, label: t, title: data.meaning[t] }))} />
          </SettingRow>
        ))}
      </Section>
      <Section title="Views" icon="layers" sub="Worked out from the tables each view reads, along the model graph.">
        <dl className="set-dl">{data.views.map(v => <div key={v.name}><dt>{v.name}</dt><dd><span className={`tier-badge t${v.tier}`}>Tier {v.tier}</span> <span className="muted small">{data.meaning[v.tier]}</span></dd></div>)}</dl>
      </Section>
      <Section title="Never pulled" icon="eye-off" sub="These are never linked, so nothing from them ever crosses to Insights. This cannot be changed.">
        <p className="muted">{data.never.map(n => 'Pocket ' + n.charAt(0).toUpperCase() + n.slice(1)).join(', ')}; and file contents and message bodies from any app (an export that carries them is refused until it can be read through a route that filters at the source).</p>
      </Section>
    </div>
  )
}

// ---- models and checks ----

function Models() {
  const { toast } = useToast()
  const [rebuild, setRebuild] = useState(0)
  const { data, error } = useAsync(() => api.get<ModelsResponse>(`${V1}/models${rebuild ? '?rebuild=1' : ''}`), [rebuild])
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading label="Building…" />
  const apps = Object.keys(data.apps || {})
  return (
    <div className="stack loose">
      <div className={`callout ${data.ok ? 'info' : 'danger'}`}><Icon name={data.ok ? 'check-circle' : 'alert'} size={15} />
        <span>{data.ok ? `Every check passed. Built ${fmtDateTime(data.run.finished_at)} in ${data.ms} ms from ${apps.length ? apps.map(a => APP_NAME[a] || a).join(', ') : 'no linked app'}.` : `A check failed: ${(data.failures || []).join('; ')}. Views that read it say so instead of showing a number.`}</span></div>
      <Section title="Steps" icon="database" sub="SQL steps that run in order whenever your data changes (a pull, a deletion, a link switched off, a choice you made). Each is checked before anything reads it." actions={<button type="button" className="btn sm" onClick={() => { setRebuild(n => n + 1); toast('Building again…') }}><Icon name="refresh" size={14} />Build again</button>}>
        {data.steps.map(st => <StepRow key={st.name} st={st} />)}
      </Section>
      <Section title="Clean tables" icon="layers" sub="One per app and kind of record, written by the adapters: only the declared fields, without deleted records.">
        {data.sources.map(st => <StepRow key={st.name} st={st} />)}
      </Section>
    </div>
  )
}

function StepRow({ st }: { st: StepResult }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="model-step">
      <div className="row">
        <code>{st.name}</code>
        <span className={`dot ${st.state === 'ok' ? 'ok' : st.state === 'empty' ? 'off' : 'warn'}`} title={st.state} />
        <span className="muted small grow">{st.state === 'empty' ? 'not linked: empty' : st.state === 'ok' ? `${st.rows.toLocaleString()} rows` : st.state}{st.error ? ` · ${st.error}` : ''}</span>
        <span className={`tier-badge t${st.tier}`}>Tier {st.tier}</span>
        {st.doc && <button type="button" className="btn ghost icon-only sm" onClick={() => setOpen(!open)} aria-label="What it is"><Icon name={open ? 'chevron-up' : 'chevron-down'} size={14} /></button>}
      </div>
      {open && <p className="muted small mt">{st.doc}{st.reads && st.reads.length ? ` Reads: ${st.reads.join(', ')}.` : ''}</p>}
      {st.checks.length > 0 && <div className="checks">{st.checks.map((c, i) => <span key={i} className={`check-pill ${c.ok ? '' : c.warn ? 'warnp' : 'bad'}`} title={c.detail || ''}>{c.ok ? '✓' : '✗'} {c.doc}{!c.ok && c.detail ? `: ${c.detail}` : ''}</span>)}</div>}
    </div>
  )
}

// ---- storage and history ----

function Storage() {
  const { data, error } = useAsync(() => api.get<StorageResponse>(`${V1}/storage`), [])
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const pct = data.cap > 0 ? Math.min(100, (data.used / data.cap) * 100) : 0
  return (
    <div className="stack loose">
      <Section title="Space" icon="archive" sub={`Your snapshots and derived results. The limit for each person is ${fmtBytes(data.cap)} (DISK_CAP_BYTES).`}>
        <div className={`meter ${pct > 80 ? 'hot' : ''}`}><i style={{ width: `${Math.max(1, pct)}%` }} /></div>
        <p className="muted small mt">{fmtBytes(data.used)} of {fmtBytes(data.cap)} ({pct.toFixed(pct < 1 ? 2 : 0)}%). Near the limit you get a notice naming the apps that use the most; past it, old snapshots are thinned first, then a pull is not kept.</p>
        <table className="table compact mt"><tbody>{data.apps.map(a => <tr key={a.app}><td>{a.name}</td><td className="muted">{a.snapshots.length ? `${a.snapshots.length} ${a.snapshots.length === 1 ? 'snapshot' : 'snapshots'}${a.snapshots.length ? `, ${a.snapshots[0].day} to ${a.snapshots[a.snapshots.length - 1].day}` : ''}` : ''}</td><td className="num">{fmtBytes(a.bytes)}</td></tr>)}</tbody></table>
      </Section>
      <Section title="History" icon="calendar" sub="Dated snapshots are kept so later analyses can be tested honestly on what was known at the time.">
        <dl className="set-dl">
          <div><dt>Daily snapshots</dt><dd>the last of each day for {data.retention.daily_days} days</dd></div>
          <div><dt>Monthly snapshots</dt><dd>{data.retention.monthly_months ? `the last of each month for ${data.retention.monthly_months} months` : 'the last of each month, for ever'}</dd></div>
          <div><dt>Change lists</dt><dd>what each pull added and removed, for {data.retention.change_days} days</dd></div>
          <div><dt>Deleted records</dt><dd>hidden at once from every snapshot; compaction {data.retention.compaction}</dd></div>
        </dl>
      </Section>
      <Section title="Recent changes" icon="activity" sub="What each published pull added and removed.">
        {data.changes.length === 0 ? <p className="muted">No pulls yet.</p> : <table className="table compact"><thead><tr><th>Day</th><th>App</th><th className="num">Added</th><th className="num">Removed</th><th className="num">Records</th></tr></thead><tbody>
          {data.changes.map(c => <tr key={c.id}><td>{c.day}</td><td>{APP_NAME[c.app] || c.app}</td><td className="num" title={c.added_ids.slice(0, 20).join(', ')}>{c.added ? `+${c.added}` : '—'}</td><td className="num" title={c.deleted_ids.slice(0, 20).join(', ')}>{c.deleted ? `−${c.deleted}` : '—'}</td><td className="num">{c.total.toLocaleString()}</td></tr>)}
        </tbody></table>}
      </Section>
    </div>
  )
}
