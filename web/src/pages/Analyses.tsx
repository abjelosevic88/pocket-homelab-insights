// The wider analyses, by the plan's areas: each with whether it can be
// shown and why not.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { appShort } from '../lib/insights'
import { AREA_ICON, type WideList } from '../lib/wide'
import { Icon } from '../components/icons'
import { useOnChange } from '../components/Layout'
import { Loading, useAsync } from '../pocket-ui/ui'

const STATE: Record<string, [string, string]> = { ready: ['Ready', 'ok'], thin: ['Ready, with notes', 'warn'], not_ready: ['Not ready', 'off'] }

export default function Analyses() {
  const { data, error, reload } = useAsync(() => api.get<WideList>(`${V1}/analyses`), [])
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data) return <Loading />
  return (
    <div className="stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Analyses</h2>
        <p className="muted">Questions that need several apps at once: what you own and what it costs, where work stalls, how your days go, where you spend time, your year. Each says how it is worked out, which apps it read and what it still needs.</p>
      </div></div>
      {data.areas.map(area => {
        const list = data.analyses.filter(a => a.area === area.key)
        if (!list.length) return null
        return (
          <section key={area.key} className="stack">
            <h3 className="group-h"><Icon name={AREA_ICON[area.key] || 'chart'} size={15} /> {area.title}</h3>
            <div className="view-grid">{list.map(a => {
              const [label, tone] = STATE[a.state]
              return (
                <Link key={a.id} to={a.path} className={`view-card ${a.state === 'not_ready' ? 'off' : ''}`}>
                  <div className="grow">
                    <div><b>{a.name}</b>{a.tier !== 'A' && <span className="muted small"> · Tier {a.tier}</span>}</div>
                    <div className="muted small">{a.doc}</div>
                    <div className="small"><span className={`ready-chip ${tone}`}><span className={`dot ${tone}`} />{label}</span>{a.state !== 'not_ready' && a.rows > 0 && <span className="muted"> · {a.rows.toLocaleString()} rows</span>}</div>
                    {a.missing && <div className="muted small">{a.missing}</div>}
                    <div className="muted small">{a.apps.map(appShort).join(' · ')}</div>
                  </div>
                  <Icon name="chevron-right" size={16} className="muted" />
                </Link>
              )
            })}</div>
          </section>
        )
      })}
    </div>
  )
}
