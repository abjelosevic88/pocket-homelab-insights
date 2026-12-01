// README screenshots and a browser smoke test, against a demo instance (DEMO_DATA=true invents a Garage, a Money, a Pocket Time and an Invoicing):
//
//   DATA_DIR=/tmp/insights-demo DEMO_DATA=true ADMIN_EMAIL=demo@example.com ADMIN_PASSWORD=demodemo1 ADMIN_NAME=Maya PORT=18306 ./pocket-insights
//   CDP=http://127.0.0.1:19271 BASE=http://127.0.0.1:18306 node scripts/screenshots.mjs   # any Chrome with remote debugging
//   SHOTS=0 … node scripts/screenshots.mjs                                                  # checks only
// playwright-core comes from web/node_modules, or set PW_FROM to a package.json next to an install of it.
import { createRequire } from 'node:module'
import assert from 'node:assert/strict'

const require = createRequire(process.env.PW_FROM || new URL('../web/package.json', import.meta.url))
let pw
try { pw = require('playwright') } catch { pw = require('playwright-core') }
const { chromium } = pw
const base = process.env.BASE || 'http://127.0.0.1:18306'
const shots = process.env.SHOTS !== '0'
const dir = new URL('../docs/screenshots/', import.meta.url).pathname
const browser = process.env.CDP ? await chromium.connectOverCDP(process.env.CDP) : await chromium.launch()
const errors = []

async function session({ phone = false, dark = false } = {}) {
  const ctx = await browser.newContext({
    viewport: phone ? { width: 390, height: 844 } : { width: 1440, height: 900 },
    deviceScaleFactor: phone ? 3 : 2, isMobile: phone, hasTouch: phone, colorScheme: dark ? 'dark' : 'light',
    userAgent: phone ? 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1' : undefined,
  })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e}`))
  page.on('console', m => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) errors.push(m.text()) })
  await page.goto(base + '/login')
  const res = await page.evaluate(() => fetch('/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email: 'demo@example.com', password: 'demodemo1' }) }).then(r => r.status))
  assert.equal(res, 200, 'demo sign-in')
  return { ctx, page }
}
async function go(page, path, wait = 1500, still = true) {
  await page.goto(base + path, { waitUntil: 'networkidle' })
  // headless Chrome freezes CSS fade-ins: show everything at once
  if (still) await page.addStyleTag({ content: '*, *::before, *::after { transition: none !important; animation: none !important; }' })
  await page.evaluate(() => document.fonts.ready)
  await page.waitForTimeout(wait)
}
async function shot(page, name) { if (shots) await page.screenshot({ path: dir + name + '.png' }) }

// ---- desktop ----
{
  const { ctx, page } = await session()
  await go(page, '/')
  assert.ok((await page.content()).includes('Car costs'), 'Overview shows the car costs')
  await shot(page, 'desktop-home')
  await go(page, '/car-costs')
  assert.ok((await page.content()).includes('To review'), 'Car costs shows the parts')
  await shot(page, 'desktop-car-costs')
  await go(page, '/car-costs?part=review')
  await shot(page, 'desktop-review')
  await go(page, '/projects')
  assert.ok((await page.content()).includes('Effective hourly rate'), 'Project economics shows its numbers')
  await shot(page, 'desktop-projects')
  await go(page, '/projects?part=invoices')
  await shot(page, 'desktop-projects-invoices')
  await go(page, '/timeline')
  assert.ok((await page.content()).includes('Also in'), 'The timeline shows a shared-id record once')
  await shot(page, 'desktop-timeline')
  await go(page, '/coverage')
  await shot(page, 'desktop-coverage')
  await go(page, '/sources')
  await shot(page, 'desktop-sources')
  await go(page, '/settings/models')
  assert.ok((await page.content()).includes('work_sessions'), 'Models list their steps')
  await shot(page, 'desktop-models')
  await go(page, '/settings/privacy')
  await shot(page, 'desktop-privacy')
  for (const p of ['/review', '/car-costs?part=left', '/car-costs?part=reviewed&range=all', '/projects?part=review', '/projects?part=left', '/projects?part=projects', '/projects?part=sessions', '/settings/storage', '/settings/car', '/settings/pulls', '/settings/about']) await go(page, p, 600)
  await ctx.close()
}

// ---- phone ----
{
  const { ctx, page } = await session({ phone: true, dark: true })
  await go(page, '/')
  await shot(page, 'phone-home')
  await go(page, '/car-costs')
  await shot(page, 'phone-car-costs')
  await go(page, '/projects')
  await shot(page, 'phone-projects')
  await go(page, '/timeline')
  await shot(page, 'phone-timeline')
  await go(page, '/review')
  await shot(page, 'phone-review')
  await go(page, '/coverage')
  await shot(page, 'phone-coverage')
  await ctx.close()
}

await browser.close()
if (errors.length) {
  console.error('browser errors:\n' + errors.join('\n'))
  process.exit(1)
}
console.log('ok')
