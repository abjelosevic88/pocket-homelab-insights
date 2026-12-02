// Home: how things stand, in sentences. Last month's money and where it
// went, a few payments worth a look, work and the car. Each part opens the
// page with the details; what needs the person (possible duplicates) is
// said once, at the top.
import { Link } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import type { CatLine, CatMonth, Source, Summary, UnusualItem } from '../lib/types'
import { canOpen, day, hours, money } from '../lib/insights'
import { fmtDate } from '../lib/format'
import { Icon } from '../components/icons'
import { useOnChange, useShell } from '../components/Layout'
import { NotUnusualButton } from '../components/NotUnusual'
import { Loading, useAsync } from '../pocket-ui/ui'

/** "November" (or "November 2025" when it is not this year). */
export function monthWord(m: string, today: string): string {
  const [y, mm] = m.split('-').map(Number)
  const d = new Date(y, mm - 1, 1)
  return d.toLocaleDateString(undefined, y === Number(today.slice(0, 4)) ? { month: 'long' } : { month: 'long', year: 'numeric' })
}

export default function Home() {
  const { data, error, reload } = useAsync(() => api.get<Summary>(`${V1}/summary`), [])
  const shell = useShell()
  useOnChange(reload)
  if (error) return <div className="callout danger"><Icon name="alert" size={15} /><span>{error}</span></div>
  if (!data || !shell) return <Loading />
  const sources = shell.sources
  const readable = sources.filter(s => s.readable)
  const demo = readable.length > 0 && readable.every(s => s.demo)
  const nothing = !data.money && !data.work && !data.car
  return (
    <div className="home stack loose">
      <div className="home-head"><div className="grow">
        <h2 className="home-title">Home</h2>
        <p className="muted">Your Pocket apps, read together. Tap anything to see the records behind it.</p>
      </div></div>
      {demo && <div className="callout info"><Icon name="info" size={15} /><span>This is <b>invented demo data</b> to try things out. Your own data shows up once you link your apps.</span></div>}
      {shell.pending > 0 && (
        <Link to="/review" className="callout warn linkish-block">
          <Icon name="review" size={15} />
          <span><b>{shell.pending} {shell.pending === 1 ? 'thing' : 'things'} to check.</b> {shell.pending === 1 ? 'A payment or work session looks' : 'Payments or work sessions look'} like {shell.pending === 1 ? 'it was' : 'they were'} entered twice. Until you decide, {shell.pending === 1 ? 'it is' : 'they are'} not counted.</span>
          <Icon name="chevron-right" size={15} className="push" />
        </Link>
      )}
      {nothing ? <FirstSteps sources={sources} /> : <>
        {data.money && <MoneyCard s={data} />}
        {data.money && <WorthALook s={data} />}
        {(data.work || data.car) && (
          <div className="home-pair">
            {data.work && <WorkCard s={data} />}
            {data.car && <CarCard s={data} />}
          </div>
        )}
        {!data.work && !data.car && <p className="muted small">Link Pocket Invoicing or Pocket Garage to see your work and your car here too. <Link to="/sources">Linked apps</Link></p>}
      </>}
    </div>
  )
}

function Diff({ amount, usual, cur, more = 'more', less = 'less' }: { amount: number; usual: number; cur: string; more?: string; less?: string }) {
  const d = amount - usual
  if (!usual) return null
  if (Math.abs(d) < usual * 0.05) return <span className="diff same">about the same as usual</span>
  return <span className={`diff ${d > 0 ? 'up' : 'down'}`}><Icon name={d > 0 ? 'arrow-up' : 'arrow-down'} size={13} />{money(Math.abs(d), cur, { whole: true })} {d > 0 ? more : less} than usual</span>
}

function MoneyCard({ s }: { s: Summary }) {
  const m = s.money!
  const cur = m.currency
  const last = m.last
  const word = monthWord(last.month, s.today)
  const now = m.now
  const cats = last.categories.slice(0, 6)
  const max = Math.max(1, ...cats.map(c => Math.max(c.amount, c.usual)))
  const rest = last.categories.slice(6).reduce((a, c) => a + c.amount, 0)
  const dayOfMonth = Number(s.today.slice(8, 10))
  return (
    <Link to="/money" className="card home-card">
      <div className="card-body stack">
        <div className="home-card-head"><span className="tile-ico"><Icon name="wallet" size={16} /></span><h3>Money in {word}</h3><Icon name="chevron-right" size={17} className="muted push" /></div>
        {last.count === 0 ? <p>Nothing was logged in Pocket Money in {word}.</p> : <>
          <p className="home-lead">You spent <b className="tnum">{money(last.spent, cur, { whole: true })}</b>{last.income > 0 && <> and received <b className="tnum">{money(last.income, cur, { whole: true })}</b></>}.</p>
          {last.usual_months.length > 0
            ? <p className="home-line"><Diff amount={last.spent} usual={last.usual_spent} cur={cur} more="more spent" less="less spent" /> <span className="muted">A usual month is about {money(last.usual_spent, cur, { whole: true })}.</span></p>
            : <p className="muted small">After a few complete months, this will say whether that is more or less than usual.</p>}
          {cats.length > 0 && (
            <div className="cat-bars" aria-label={`Where the money went in ${word}`}>
              {cats.map(c => <CatBar key={c.category} c={c} max={max} cur={cur} usualKnown={last.usual_months.length > 0} />)}
              {rest > 0 && <div className="cat-more muted small">and {money(rest, cur, { whole: true })} in {last.categories.length - 6} more {last.categories.length - 6 === 1 ? 'category' : 'categories'}</div>}
            </div>
          )}
        </>}
        <p className="home-foot muted small">
          {monthWord(now.month, s.today)} so far ({dayOfMonth} {dayOfMonth === 1 ? 'day' : 'days'}): {money(now.spent, cur, { whole: true })} spent{now.income ? `, ${money(now.income, cur, { whole: true })} received` : ''}.
          {m.forecast && <> Expected for the whole month: about {money(m.forecast.expense, cur, { whole: true })} out{m.forecast.income ? ` and ${money(m.forecast.income, cur, { whole: true })} in` : ''}.</>}
        </p>
      </div>
    </Link>
  )
}

export function CatBar({ c, max, cur, usualKnown }: { c: CatLine; max: number; cur: string; usualKnown: boolean }) {
  const high = usualKnown && c.usual > 0 && c.amount > c.usual * 1.5 && c.amount - c.usual > max * 0.05
  const fresh = usualKnown && c.usual === 0
  return (
    <div className="cat-bar">
      <div className="cat-bar-name ellipsis">{c.category}</div>
      <div className="cat-bar-track">
        <div className={`cat-bar-fill ${high ? 'high' : ''}`} style={{ width: `${(c.amount / max) * 100}%` }} />
        {usualKnown && c.usual > 0 && <div className="cat-bar-usual" style={{ left: `${(c.usual / max) * 100}%` }} title={`Usual: ${money(c.usual, cur, { whole: true })}`} />}
      </div>
      <div className="cat-bar-amt tnum">{money(c.amount, cur, { whole: true })}</div>
      <div className="cat-bar-note muted small">{high ? <span className="diff up">usually {money(c.usual, cur, { whole: true })}</span> : fresh ? 'new' : usualKnown ? `usually ${money(c.usual, cur, { whole: true })}` : ''}</div>
    </div>
  )
}

function WorthALook({ s }: { s: Summary }) {
  const m = s.money!
  const cur = m.currency
  const items = m.unusual.items
  // a month that ran high only because of one payment already listed says nothing new
  const months = m.unusual.months.filter(x => !x.partial && !(x.count === 1 && items.some(it => it.category === x.category && it.date.startsWith(x.month))))
  return (
    <section className="stack">
      <div className="row"><h3 className="group-h grow">Worth a look</h3>{(items.length > 0 || months.length > 0) && <Link to="/spending" className="small">All unusual spending</Link>}</div>
      {items.length === 0 && months.length === 0
        ? <p className="muted">No payment in the last two months was far above what you usually pay.</p>
        : <div className="look-list">
          {items.map(it => <LookItem key={it.key} it={it} cur={cur} />)}
          {months.map(cm => <LookMonth key={cm.month + cm.category} cm={cm} cur={cur} today={s.today} />)}
        </div>}
    </section>
  )
}

function LookItem({ it, cur }: { it: UnusualItem; cur: string }) {
  return (
    <div className="look card"><div className="card-body">
      <div className="look-main">
        <div className="grow">
          <div className="look-title"><b className="tnum">{money(it.amount, cur)}</b> {it.title !== it.category ? <>to <b>{it.title}</b></> : null}</div>
          <div className="muted small">{day(it.date)}{it.category ? ` · ${it.category}` : ''}</div>
          <div className="look-why">{it.rule === 'category'
            ? <>A payment in {it.category} is usually about {money(it.median, cur, { whole: true })}.</>
            : <>You rarely pay for {it.category}, and this is bigger than 9 in 10 of your payments.</>}
            {it.context?.all_day ? <> That day: {it.context.all_day}.</> : it.place ? <> Paid at {it.place}.</> : null}
          </div>
        </div>
      </div>
      <div className="look-acts">
        {canOpen(it.url) && <a className="btn sm" href={it.url} target="_blank" rel="noreferrer"><Icon name="external" size={13} />Open in Money</a>}
        <NotUnusualButton payee={it.title} category={it.category} />
      </div>
    </div></div>
  )
}

function LookMonth({ cm, cur, today }: { cm: CatMonth; cur: string; today: string }) {
  return (
    <div className="look card"><div className="card-body">
      <div className="look-title"><b>{cm.category}</b> ran high in {monthWord(cm.month, today)}</div>
      <div className="look-why">{money(cm.total, cur, { whole: true })} across {cm.count} {cm.count === 1 ? 'payment' : 'payments'}, {cm.median ? `where about ${money(cm.median, cur, { whole: true })} is usual` : 'where there is usually nothing'}.</div>
      <div className="look-acts"><Link className="btn sm" to="/spending?part=months">See the payments</Link></div>
    </div></div>
  )
}

function WorkCard({ s }: { s: Summary }) {
  const w = s.work!
  const cur = w.currency
  const word = monthWord(s.last_month, s.today)
  const oldest = w.open[0]
  return (
    <Link to="/projects" className="card home-card">
      <div className="card-body stack">
        <div className="home-card-head"><span className="tile-ico"><Icon name="receipt" size={16} /></span><h3>Work</h3><Icon name="chevron-right" size={17} className="muted push" /></div>
        <p>In {word} you {w.last.minutes > 0 ? <>worked <b>{hours(w.last.minutes, true)}</b> and </> : null}invoiced <b className="tnum">{money(w.last.invoiced, cur, { whole: true })}</b>{w.last.invoices ? ` on ${w.last.invoices} ${w.last.invoices === 1 ? 'invoice' : 'invoices'}` : ''}.</p>
        {w.outstanding > 0
          ? <p><b className="tnum">{money(w.outstanding, cur, { whole: true })}</b> is still unpaid{oldest ? <span className="muted">; the oldest is {oldest.number} to {oldest.client}, from {fmtDate(oldest.date)}</span> : null}.</p>
          : <p className="muted">Every invoice is paid.</p>}
        {w.unbilled_minutes > 0 && <p className="muted small">{hours(w.unbilled_minutes, true)} of billable work is not on an invoice yet.</p>}
        <p className="home-foot muted small">{monthWord(s.this_month, s.today)} so far: {hours(w.now.minutes, true)} worked, {money(w.now.invoiced, cur, { whole: true })} invoiced.</p>
      </div>
    </Link>
  )
}

function CarCard({ s }: { s: Summary }) {
  const c = s.car!
  const cur = c.currency
  const year = s.today.slice(0, 4)
  return (
    <Link to="/car-costs" className="card home-card">
      <div className="card-body stack">
        <div className="home-card-head"><span className="tile-ico"><Icon name="wrench" size={16} /></span><h3>Car</h3><Icon name="chevron-right" size={17} className="muted push" /></div>
        <p>The car has cost <b className="tnum">{money(c.year, cur, { whole: true })}</b> in {year} so far{c.count ? `, over ${c.count} ${c.count === 1 ? 'payment' : 'payments'}` : ''}.</p>
        {c.last_year !== undefined && c.last_year > 0 && <p className="muted">All of {Number(year) - 1}: {money(c.last_year, cur, { whole: true })}.</p>}
        {c.latest && <p className="home-foot muted small">Latest: {c.latest.title}{c.latest.vehicle ? `, ${c.latest.vehicle}` : ''}, {fmtDate(c.latest.date)}, {money(c.latest.amount, cur)}.</p>}
        {c.unresolved > 0 && <p className="muted small">{money(c.unresolved, cur, { whole: true })} more may be the same cost entered twice; it is not counted until you check it.</p>}
      </div>
    </Link>
  )
}

function FirstSteps({ sources }: { sources: Source[] }) {
  return (
    <div className="card"><div className="card-body stack">
      <h3>Link your apps</h3>
      <p>Insights reads your other Pocket apps, but only the ones you allow. Start with Pocket Money: it gives you the money summary here.</p>
      <ol className="steps-list">
        <li>Open <b>Pocket Core</b>, then <b>Settings → Apps acting for me</b>.</li>
        <li>Switch on <b>Pocket Insights → Pocket Money</b>. Add Garage for the car and Invoicing (and Time) for work.</li>
        <li>Come back here. Insights reads them within the hour, then every night.</li>
      </ol>
      <p className="muted small">Switching a link off later removes what Insights holds from that app. {sources.length > 0 && <Link to="/sources">See every app Insights can read</Link>}</p>
    </div></div>
  )
}

