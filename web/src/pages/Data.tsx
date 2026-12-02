// Data and sharing: everything about how Insights gets and gives data, in
// one place, so the main menu can stay about your life (money, work, car).
import { Link } from 'react-router-dom'
import { useApp } from '../lib/app-context'
import { Icon } from '../components/icons'
import { useShell } from '../components/Layout'

interface Entry { to: string; icon: string; title: string; text: string; n?: number }

export default function Data() {
  const { user } = useApp()
  const shell = useShell()
  const readable = (shell?.sources || []).filter(s => s.readable).length
  const groups: { title: string; items: Entry[] }[] = [
    { title: 'Your data', items: [
      { to: '/sources', icon: 'layers', title: 'Linked apps', text: `${readable} ${readable === 1 ? 'app is' : 'apps are'} read. Which apps Insights reads, when it last read them, and reading them again now.` },
      { to: '/review', icon: 'review', title: 'To check', text: 'Payments and work sessions that may have been entered twice. You decide; nothing is guessed.', n: shell?.pending || 0 },
      { to: '/coverage', icon: 'calendar', title: 'Coverage', text: 'A calendar of the days each app has records for, so a gap in logging is not mistaken for a quiet month.' },
      { to: '/matches', icon: 'users', title: 'Places, people and things', text: 'The same place, person or thing named in different apps, linked once you agree.' },
    ] },
    { title: 'Sharing out', items: [
      { to: '/ai', icon: 'sparkles', title: 'Pocket AI', text: 'Whether Pocket AI may ask Insights questions, which model, and what it may see.' },
      { to: '/weekly', icon: 'note', title: 'Weekly note', text: 'A short summary written into Pocket Notes once a week, if you switch it on.' },
      { to: '/outputs/tables', icon: 'share', title: 'Into Pocket Tables', text: 'Copy a report into Pocket Tables, to see it on the phone or build on it.' },
      { to: '/outputs/flows', icon: 'zap', title: 'Day types to Pocket Flows', text: 'Tell Pocket Flows each morning what kind of day yesterday was, to start automations.' },
    ] },
    { title: 'For digging deeper', items: [
      { to: '/notebooks', icon: 'code', title: 'Notebooks', text: 'Ask your own questions in SQL over your data, with charts. For people who like that.' },
      { to: '/analyses/experiments', icon: 'target', title: 'Self-experiments', text: 'Try a change for a few weeks and see whether it made a difference.' },
      ...(user?.role === 'admin' ? [{ to: '/homelab', icon: 'server', title: 'Homelab', text: 'For admins: releases, errors, outages and upkeep of the apps on this box.' }] : []),
    ] },
  ]
  return (
    <div className="hub stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Data and sharing</h2>
        <p className="muted">How Insights gets your data, what it shares and with whom, and tools for digging deeper. You can use Insights without ever opening these.</p>
      </div></div>
      {groups.map(g => (
        <section key={g.title} className="stack">
          <h3 className="group-h">{g.title}</h3>
          <div className="hub-grid">{g.items.map(e => (
            <Link key={e.to} to={e.to} className="hub-card">
              <span className="tile-ico"><Icon name={e.icon} size={15} /></span>
              <div className="grow"><b>{e.title}{!!e.n && <span className="badge-n">{e.n}</span>}</b><span className="muted small">{e.text}</span></div>
            </Link>
          ))}</div>
        </section>
      ))}
    </div>
  )
}
