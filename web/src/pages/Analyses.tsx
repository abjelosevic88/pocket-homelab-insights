// The wider analyses, by the plan's areas: each with whether it can be
// shown and why not.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { appShort } from '../lib/insights'
import { type WideList } from '../lib/wide'
import { Icon } from '../components/icons'
import { useOnChange } from '../components/Layout'
import { Loading, useAsync } from '../pocket-ui/ui'

const STATE: Record<string, [string, string]> = { ready: ['Ready', 'ok'], thin: ['Ready, with notes', 'warn'], not_ready: ['Not ready', 'off'] }

export default function Analyses() {
  const { data, error, reload } = useAsync(() => api.get<WideList>(`${V1}/analyses`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  const ready = data.analyses.filter(a => a.state !== 'not_ready')
  const waiting = data.analyses.filter(a => a.state === 'not_ready')
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Reports</h2>
        <p className="muted">Questions that need several apps at once: your year, where you spend time, what things cost per use, how your days go. Only the ones your linked apps can answer are shown first.</p>
      </div></div>
      {ready.length === 0 && <p className="muted">None of these can be answered from the apps you have linked yet.</p>}
      {data.areas.map(area => {
        const list = ready.filter(a => a.area === area.key)
        if (!list.length) return null
        return (
          <section key={area.key} className="stack">
            <h3 className="group-h">{area.title}</h3>
            <div className="view-grid">{list.map(a => {
              const [label, tone] = STATE[a.state]
              return (
                <Link key={a.id} to={a.path} className={`view-card ${a.state === 'not_ready' ? 'off' : ''}`}>
                  <div className="grow">
                    <div><b>{a.name}</b></div>
                    <div className="muted small">{a.doc}</div>
                    {a.state === 'thin' && <div className="small"><span className={`ready-chip ${tone}`}><span className={`dot ${tone}`} />{label}</span></div>}
                    <div className="muted small">{a.apps.length > 4 ? `From ${a.apps.length} apps` : `From ${a.apps.map(appShort).join(', ')}`}</div>
                  </div>
                  <Icon name="chevron-right" size={16} className="muted" />
                </Link>
              )
            })}</div>
          </section>
        )
      })}
      {waiting.length > 0 && <Waiting list={waiting} />}
    </div>
  )
}

/** Reports that need apps or data you do not have yet, folded away. */
function Waiting({ list }: { list: WideList['analyses'] }) {
  const [open, setOpen] = useState(false)
  return (
    <section className="stack">
      <button type="button" className="linkish" onClick={() => setOpen(!open)}><Icon name={open ? 'chevron-down' : 'chevron-right'} size={14} />{list.length} more {list.length === 1 ? 'report needs' : 'reports need'} apps or data you don't have yet</button>
      {open && <div className="view-grid">{list.map(a => (
        <Link key={a.id} to={a.path} className="view-card off">
          <div className="grow">
            <div><b>{a.name}</b></div>
            <div className="muted small">{a.missing || a.doc}</div>
          </div>
          <Icon name="chevron-right" size={16} className="muted" />
        </Link>
      ))}</div>}
    </section>
  )
}
