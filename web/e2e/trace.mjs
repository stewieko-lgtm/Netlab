// Adım 8 uçtan uca testi: konsol (xterm), canlı paket animasyonu, Paket İzi paneli, dar ekran.
// Kullanım: node e2e/trace.mjs
import { execFileSync, spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { createRequire } from 'node:module'

const require = createRequire(import.meta.url)
const { chromium } = require('playwright')

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '../..')
const SHOTS = process.env.SHOTS_DIR || path.join(os.tmpdir(), 'netlab-shots')
const DOC_IMG = path.join(root, 'docs/img/trace.png')
const PASSWORD = 'iz-testi-12345'
mkdirSync(SHOTS, { recursive: true })
// README görüntüsü yalnızca README_SHOTS=1 ile (docs/img/trace.png) yeniden üretilir.
const README_SHOTS = process.env.README_SHOTS === '1'
if (README_SHOTS) mkdirSync(path.dirname(DOC_IMG), { recursive: true })

const tmp = mkdtempSync(path.join(os.tmpdir(), 'netlab-e2e-trace-'))
const bin = path.join(tmp, 'netlab')
const cfgPath = path.join(tmp, 'config.json')

function freePort() {
  return new Promise((resolve, reject) => {
    const s = net.createServer()
    s.listen(0, '127.0.0.1', () => {
      const { port } = s.address()
      s.close(() => resolve(port))
    })
    s.on('error', reject)
  }).then((port) =>
    // VM web proxy aralığı (40000-40099) dinleme portu olarak reddedilir.
    port >= 40000 && port <= 40099 ? freePort() : port,
  )
}

const step = (m) => console.log(`\n== ${m}`)
function assert(cond, msg) {
  if (!cond) throw new Error(`BAŞARISIZ: ${msg}`)
}

let server = null
let browser = null
let failed = false

const NODES = [
  { id: 'pc1', name: 'pc1', kind: 'pc', x: 100, y: 200, interfaces: [{ name: 'eth0', ipv4: '10.1.1.10/24' }, { name: 'eth1' }, { name: 'eth2' }, { name: 'eth3' }], config: { gateway: '10.1.1.1' } },
  { id: 'r1', name: 'r1', kind: 'router', x: 420, y: 200, interfaces: [{ name: 'eth0', ipv4: '10.1.1.1/24' }, { name: 'eth1', ipv4: '10.1.2.1/24' }, { name: 'eth2' }, { name: 'eth3' }, { name: 'eth4' }, { name: 'eth5' }, { name: 'eth6' }, { name: 'eth7' }] },
  { id: 'pc2', name: 'pc2', kind: 'pc', x: 740, y: 200, interfaces: [{ name: 'eth0', ipv4: '10.1.2.10/24' }, { name: 'eth1' }, { name: 'eth2' }, { name: 'eth3' }], config: { gateway: '10.1.2.1' } },
]
const LINKS = [
  { id: 'l1', a: { nodeId: 'pc1', interface: 'eth0' }, b: { nodeId: 'r1', interface: 'eth0' } },
  { id: 'l2', a: { nodeId: 'r1', interface: 'eth1' }, b: { nodeId: 'pc2', interface: 'eth0' } },
]

async function login(page, base) {
  await page.goto(base)
  await page.getByLabel('Parola').fill(PASSWORD)
  await page.getByRole('button', { name: 'Giriş yap' }).click()
  await page.getByRole('heading', { name: 'Laboratuvarlar' }).waitFor()
}

async function main() {
  step('Go binary derleniyor')
  execFileSync('go', ['build', '-o', bin, './cmd/netlab'], { cwd: root, stdio: 'inherit' })
  const port = await freePort()
  writeFileSync(cfgPath, JSON.stringify({ listen: `127.0.0.1:${port}`, dataDir: path.join(tmp, 'data'), runtime: 'netns' }))
  execFileSync(bin, ['passwd', '-config', cfgPath], { input: PASSWORD + '\n' })
  step(`Sunucu başlatılıyor (127.0.0.1:${port})`)
  server = spawn(bin, ['serve', '-config', cfgPath], { stdio: ['ignore', 'pipe', 'pipe'] })
  let serverLog = ''
  server.stdout.on('data', (d) => (serverLog += d))
  server.stderr.on('data', (d) => (serverLog += d))
  const base = `http://127.0.0.1:${port}`
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(`${base}/api/me`)).status === 401) break
    } catch { /* henüz hazır değil */ }
    if (i > 100) throw new Error('Sunucu açılmadı:\n' + serverLog)
    await new Promise((r) => setTimeout(r, 100))
  }

  browser = await chromium.launch()
  const problems = []
  globalThis.__problems = problems
  const watch = (p) => {
    p.on('console', (m) => {
      if (m.type() === 'error' && !/status of 401/.test(m.text())) problems.push(`console: ${m.text()}`)
    })
    p.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`))
  }
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 })
  const page = await ctx.newPage()
  watch(page)
  globalThis.__page = page
  const shot = (name, p = page) => p.screenshot({ path: path.join(SHOTS, `${name}.png`) })

  step('Giriş ve PC1–R1–PC2 lab kurulumu (API)')
  await login(page, base)
  const created = await page.request.post(`${base}/api/labs`, { data: { name: 'Iz testi', nodes: NODES, links: LINKS } })
  assert(created.ok(), 'lab oluşturulamadı: ' + (await created.text()))
  const labId = (await created.json()).id
  await page.goto(`${base}/#/lab/${labId}`)
  await page.locator('.dnode').nth(2).waitFor()
  await page.locator('.loading').waitFor({ state: 'detached' })

  // Çalışmıyorken: konsol düğmesi pasif ve açıklamalı; çift tık açıklayıcı ileti verir.
  await page.locator('.dnode-name', { hasText: /^pc1$/ }).click()
  assert(await page.getByRole('button', { name: 'Konsol' }).isDisabled(), 'çalışmıyorken Konsol düğmesi pasif olmalı')
  await page.getByText('Konsol için lab çalışıyor olmalı.').first().waitFor()
  assert((await page.getByText('Boş bırakın').count()) === 1, 'IP yönergesi')
  assert((await page.locator('.empty-ifaces summary').first().innerText()).includes('boş arayüz'), 'boş arayüzler katlanmalı')

  step('Başlat')
  await page.getByRole('button', { name: 'Başlat', exact: true }).first().click()
  await page.waitForFunction(() => document.querySelectorAll('.dnode.status-running').length === 3, null, { timeout: 90000 })
  await page.getByText('Çalışırken salt okunur').first().waitFor()
  assert((await page.locator('.lock-note').count()) === 0, 'sarı kutu kalkmalı')
  await page.getByTestId('bottom-panel').getByRole('tab', { name: 'Paket İzi' }).waitFor()
  await page.getByTestId('packet-layer').waitFor({ state: 'attached', timeout: 5000 })

  step('Yan sayfa (dsf 2) ve azaltılmış hareket sayfası hazırlanıyor')
  const ctx2 = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 })
  const p2 = await ctx2.newPage()
  watch(p2)
  await login(p2, base)
  await p2.goto(`${base}/#/lab/${labId}`)
  await p2.waitForFunction(() => document.querySelectorAll('.dnode.status-running').length === 3, null, { timeout: 30000 })
  const ctx3 = await browser.newContext({ viewport: { width: 1200, height: 800 }, reducedMotion: 'reduce' })
  const p3 = await ctx3.newPage()
  watch(p3)
  await login(p3, base)
  await p3.goto(`${base}/#/lab/${labId}`)
  await p3.waitForFunction(() => document.querySelectorAll('.dnode.status-running').length === 3, null, { timeout: 30000 })

  step('pc1 konsolu (çift tık)')
  await page.locator('.dnode', { has: page.locator('.dnode-name', { hasText: /^pc1$/ }) }).locator('.dnode-icon').dblclick()
  const tabPc1 = page.getByRole('tab', { name: 'pc1' })
  await tabPc1.waitFor()
  await page.locator('[data-testid="console-pc1"][data-state="open"]').waitFor({ timeout: 20000 })
  await page.waitForTimeout(500)
  await shot('01-konsol-acik')
  const termText = () => page.locator('[data-testid="console-pc1"] .xterm-rows').innerText()
  const typeCmd = async (cmd) => {
    await page.locator('[data-testid="console-pc1"] .xterm-helper-textarea').focus()
    await page.keyboard.type(cmd)
    await page.keyboard.press('Enter')
  }
  // Konsol komutu gerçekten çalışsın (sh ya da bash istemi)
  await typeCmd('echo merhaba-$((6*7))')
  await page.waitForFunction(() => /merhaba-42/.test(document.querySelector('[data-testid="console-pc1"] .xterm-rows')?.textContent ?? ''), null, { timeout: 10000 })

  step('ping: terminal çıktısı, canlı paket, iz paneli')
  await typeCmd('ping -c 3 10.1.2.10')
  await page.getByRole('tab', { name: 'Paket İzi' }).click()
  await page.getByTestId('packet').first().waitFor({ timeout: 10000 })
  await shot('02-ping-animasyon')
  const types = await page.evaluate(() => [...document.querySelectorAll('[data-testid="packet"]')].map((e) => e.getAttribute('data-type')))
  console.log('anlık paketler:', types.join(','))
  assert(await page.getByTestId('edge-glow').count() >= 1, 'kenar parıltısı')
  await page.getByTestId('trace-session').first().waitFor()
  // ping ~2 sn sürer; oturumda >= 4x3 paket
  await page.waitForFunction(() => Number(document.querySelector('[data-testid="trace-session"][data-kind="ping"]')?.getAttribute('data-hops') ?? 0) >= 12, null, { timeout: 15000 })
  await page.waitForTimeout(1500) // son animasyonlar bitsin
  const pingRows = await page.locator('[data-testid="trace-session"][data-kind="ping"] [data-testid="hop-row"]').count()
  assert(pingRows >= 12, `ping oturumunda en az 12 hop beklenir: ${pingRows}`)
  const title = await page.locator('[data-testid="trace-session"][data-kind="ping"] .tsess-title strong').first().innerText()
  assert(title === 'pc1 → pc2 ping', 'oturum başlığı: ' + title)
  const rowText = await page.locator('[data-testid="hop-row"]').first().innerText()
  assert(/pc1:eth0 ↔ r1:eth0/.test(rowText) && /pc1 → r1/.test(rowText) && /İstek/.test(rowText), 'ilk satır: ' + rowText)
  await shot('03-ping-izi')
  // Tek hop yeniden oynatma ve oturum yeniden oynatma
  await page.waitForFunction(() => document.querySelectorAll('[data-testid="packet"]').length === 0)
  await page.locator('[data-testid="hop-row"]').nth(1).click()
  await page.getByTestId('packet').first().waitFor({ timeout: 3000 })
  await page.waitForFunction(() => document.querySelectorAll('[data-testid="packet"]').length === 0)
  await page.locator('[data-testid="trace-session"] .tsess-title').first().click()
  await page.getByTestId('packet').first().waitFor({ timeout: 3000 })
  await page.waitForFunction(() => document.querySelectorAll('[data-testid="packet"]').length === 0, null, { timeout: 20000 })
  // Terminal çıktısı
  await tabPc1.click()
  await page.waitForFunction(() => /3 packets transmitted, 3 (packets )?received/.test(document.querySelector('[data-testid="console-pc1"] .xterm-rows')?.textContent ?? ''), null, { timeout: 15000 })
  assert(/bytes from 10\.1\.2\.10/.test(await termText()), 'terminalde ping çıktısı')
  await shot('04-ping-terminal')

  step('duraklat / hız / temizle')
  await page.getByRole('tab', { name: 'Paket İzi' }).click()
  await page.getByRole('button', { name: /Duraklat/ }).click()
  await page.getByText('Animasyon duraklatıldı').waitFor()
  const before = await page.locator('[data-testid="hop-row"]').count()
  await tabPc1.click()
  await typeCmd('ping -c 1 10.1.2.10')
  await page.waitForTimeout(1500)
  await page.getByRole('tab', { name: 'Paket İzi' }).click()
  assert((await page.getByTestId('packet').count()) === 0, 'duraklatıldığında animasyon olmamalı')
  await page.waitForFunction((n) => document.querySelectorAll('[data-testid="hop-row"]').length > n || document.querySelectorAll('[data-testid="trace-session"]').length > 1, before, { timeout: 5000 })
  await page.getByRole('button', { name: /Devam/ }).click()
  await page.getByLabel('Animasyon hızı').fill('2')
  assert((await page.getByTestId('speed-value').innerText()) === '2×', 'hız göstergesi')
  await page.getByLabel('Animasyon hızı').fill('1')

  step('traceroute: hop rozetleri ve yol özeti')
  await page.getByRole('button', { name: 'Temizle' }).click()
  assert((await page.getByTestId('trace-session').count()) === 0, 'Temizle sonrası oturum yok')
  await tabPc1.click()
  await typeCmd('traceroute -n -q1 -N1 10.1.2.10')
  await page.getByRole('tab', { name: 'Paket İzi' }).click()
  // Dsf-2 sayfası: animasyonun ortasında rozet + paket birlikte
  const capture = p2.waitForFunction(
    () => document.querySelectorAll('[data-testid="hop-badge"]').length >= 2 && document.querySelectorAll('[data-testid="packet"]').length >= 1 && document.querySelectorAll('[data-testid="trace-path"]').length >= 1,
    null,
    { timeout: 20000, polling: 'raf' },
  )
  await page.getByTestId('hop-badge').first().waitFor({ timeout: 10000 })
  await shot('05-traceroute-animasyon')
  await capture
  if (README_SHOTS) await p2.screenshot({ path: DOC_IMG })
  else await p2.screenshot({ path: path.join(SHOTS, 'doc-trace.png') })
  await page.waitForFunction(() => /Yol: pc1 → r1 → pc2 \(2 hop\)/.test(document.querySelector('[data-testid="trace-path"]')?.textContent ?? ''), null, { timeout: 15000 })
  const badges = await page.evaluate(() => [...document.querySelectorAll('[data-testid="hop-badge"]')].map((e) => e.textContent))
  console.log('rozetler:', badges.join(','))
  assert(badges.includes('1') || badges.length >= 1, 'hop rozeti')
  assert((await page.locator('[data-testid="trace-session"][data-kind="traceroute"] .tsess-title strong').first().innerText()) === 'pc1 → pc2 traceroute', 'traceroute başlığı')
  const rows = await page.locator('[data-testid="trace-session"][data-kind="traceroute"] [data-testid="hop-row"]').allInnerTexts()
  assert(rows.some((r) => /Traceroute denemesi/.test(r)) && rows.some((r) => /Süre doldu \(TTL\)/.test(r)) && rows.some((r) => /Ulaşılamaz/.test(r)), 'traceroute tür etiketleri')
  await page.waitForFunction(() => document.querySelectorAll('[data-testid="packet"]').length === 0, null, { timeout: 15000 })
  await shot('06-traceroute-izi')
  await tabPc1.click()
  await page.waitForFunction(() => /10\.1\.2\.10/.test((document.querySelector('[data-testid="console-pc1"] .xterm-rows')?.textContent ?? '').split('traceroute to')[1] ?? ''), null, { timeout: 15000 })

  step('azaltılmış hareket: paket yok, parıltı var')
  await typeCmd('ping -c 2 10.1.2.10')
  await p3.getByTestId('edge-glow').first().waitFor({ timeout: 10000 })
  assert((await p3.getByTestId('packet').count()) === 0, 'prefers-reduced-motion: paket öğesi olmamalı')
  await p3.getByTestId('trace-session').first().waitFor()
  await ctx3.close()
  await page.waitForFunction(() => /2 packets transmitted/.test(document.querySelector('[data-testid="console-pc1"] .xterm-rows')?.textContent ?? ''), null, { timeout: 15000 })

  step('açık tema: konsol ve panel')
  await page.getByRole('button', { name: 'Açık temaya geç' }).click()
  await page.waitForTimeout(300)
  await shot('07-acik-tema-konsol')
  await page.getByRole('tab', { name: 'Paket İzi' }).click()
  await shot('08-acik-tema-iz')
  await page.getByRole('button', { name: 'Koyu temaya geç' }).click()

  step('Panel katlama ve yüksekliği')
  const panel = page.getByTestId('bottom-panel')
  const h0 = (await panel.boundingBox()).height
  await page.getByRole('separator', { name: 'Alt panel yüksekliği' }).focus()
  await page.keyboard.press('ArrowUp')
  const h1 = (await panel.boundingBox()).height
  assert(h1 > h0, `yükseklik artmalı: ${h0} -> ${h1}`)
  await page.getByRole('button', { name: 'Alt paneli katla' }).click()
  assert((await panel.boundingBox()).height < 60, 'katlanınca yalnız sekme çubuğu')
  await page.getByRole('button', { name: 'Alt paneli aç' }).click()

  step('Yeniden sığdırma: alt panel değişince otomatik; elle yakınlaştırma sonrası durur; Sığdır yeniden açar')
  const vp = () => page.locator('.react-flow__viewport').evaluate((e) => e.style.transform)
  const settle = () => page.waitForTimeout(700)
  await settle()
  const v0 = await vp()
  await page.getByRole('button', { name: 'Alt paneli katla' }).click()
  await settle()
  const v1 = await vp()
  assert(v1 !== v0, `panel katlanınca görünüm yeniden sığmalı: ${v0} == ${v1}`)
  await page.getByRole('button', { name: 'Alt paneli aç' }).click()
  await settle()
  assert((await vp()) === v0, `panel açılınca ilk sığdırmaya dönmeli: ${v0} != ${await vp()}`)
  await page.locator('.react-flow__pane').hover({ position: { x: 300, y: 80 } })
  await page.mouse.wheel(0, -400)
  await settle()
  const vz = await vp()
  assert(vz !== v0, 'tekerlek yakınlaştırması görünümü değiştirmeli')
  await page.getByRole('button', { name: 'Alt paneli katla' }).click()
  await settle()
  assert((await vp()) === vz, 'elle yakınlaştırmadan sonra otomatik sığdırma durmalı')
  await page.getByRole('button', { name: 'Alt paneli aç' }).click()
  await settle()
  assert((await vp()) === vz, 'elle yakınlaştırmadan sonra panel açılınca da görünüm sabit kalmalı')
  await page.locator('.react-flow__controls-fitview').click()
  await settle()
  assert((await vp()) === v0, 'Sığdır görünümü eski hâle getirmeli')
  await page.getByRole('button', { name: 'Alt paneli katla' }).click()
  await settle()
  assert((await vp()) === v1, 'Sığdır sonrası otomatik sığdırma yeniden açık olmalı')
  await page.getByRole('button', { name: 'Alt paneli aç' }).click()
  await settle()

  step('Katman sırası: parıltı etiketlerin altında, etiketler paketlerin üstünde')
  const zo = await page.evaluate(() => {
    const z = (sel) => { const e = document.querySelector(sel); return e ? Number(getComputedStyle(e).zIndex) : null }
    return { glow: z('.packet-glow'), labels: z('.react-flow__edgelabel-renderer') }
  })
  assert(zo.glow !== null && zo.labels !== null && zo.glow < zo.labels && zo.labels > 0, `z-index: ${JSON.stringify(zo)}`)

  step('Dar ekran (400 px)')
  const ctx4 = await browser.newContext({ viewport: { width: 400, height: 800 }, deviceScaleFactor: 1 })
  const p4 = await ctx4.newPage()
  watch(p4)
  await login(p4, base)
  const overflow = async (label) => {
    const r = await p4.evaluate(() => ({
      sw: document.documentElement.scrollWidth,
      iw: window.innerWidth,
      off: [...document.querySelectorAll('.topbar button, .topbar input')].filter((b) => { const r = b.getBoundingClientRect(); return r.right > window.innerWidth + 0.5 || r.left < -0.5 }).map((b) => b.getAttribute('aria-label') || b.textContent),
    }))
    assert(r.sw === r.iw, `${label}: yatay taşma sw=${r.sw} iw=${r.iw}`)
    assert(r.off.length === 0, `${label}: ekran dışı düğme: ${r.off}`)
  }
  await overflow('lab listesi')
  await shot('09-dar-liste', p4)
  await p4.goto(`${base}/#/lab/${labId}`)
  try {
    await p4.waitForFunction(() => document.querySelectorAll('.dnode.status-running').length === 3, null, { timeout: 30000 })
  } catch (e) {
    await shot('hata-dar', p4)
    throw e
  }
  await p4.waitForTimeout(500)
  await overflow('editör')
  const canvasFrac = async () => p4.evaluate(() => document.querySelector('[data-testid="canvas"]').getBoundingClientRect().height / window.innerHeight)
  const f1 = await canvasFrac()
  assert(f1 >= 0.45, `dar ekranda alt panel açıkken tuval >= %45 olmalı: ${f1.toFixed(2)}`)
  await shot('10-dar-editor', p4)
  await p4.locator('.dnode-name', { hasText: /^r1$/ }).click()
  await p4.getByRole('button', { name: 'Özellikleri aç' }).click()
  await overflow('editör+sayfa')
  const f2 = await canvasFrac()
  assert(f2 >= 0.45, `dar ekranda özellikler açıkken tuval >= %45 olmalı: ${f2.toFixed(2)}`)
  assert((await p4.getByTestId('bottom-panel').getAttribute('class')).includes('is-open') === false, 'özellikler açılınca alt panel kapanmalı')
  await shot('11-dar-ozellikler', p4)
  await p4.getByRole('tab', { name: 'Paket İzi' }).click()
  assert((await p4.getByTestId('bottom-panel').getAttribute('class')).includes('is-open'), 'alt panel açılmalı')
  assert((await p4.getByRole('button', { name: 'Özellikleri aç' }).count()) === 1, 'alt panel açılınca özellikler kapanmalı')
  const nodeH = await p4.locator('.dnode-icon').first().evaluate((e) => e.getBoundingClientRect().width)
  assert(nodeH >= 30, `400 px'de ikon okunur boyutta olmalı: ${nodeH}`)
  await ctx4.close()

  step('Durdur: konsol bağlantısı kapanır')
  await page.getByRole('button', { name: 'Durdur', exact: true }).first().click()
  await page.waitForFunction(() => document.querySelectorAll('.dnode.status-stopped').length === 3, null, { timeout: 60000 })
  await tabPc1.click()
  await page.locator('[data-testid="console-pc1"][data-state="closed"]').waitFor({ timeout: 10000 })
  await page.waitForFunction(() => /bağlantı kapandı — yeniden bağlan/.test(document.querySelector('[data-testid="console-pc1"] .xterm-rows')?.textContent ?? ''))
  await page.getByRole('button', { name: 'Yeniden bağlan' }).waitFor()
  assert((await page.getByTestId('packet-layer').count()) === 0, 'çalışmayan labda animasyon katmanı olmamalı')
  await shot('12-durdu')
  await page.getByRole('button', { name: 'pc1 konsolunu kapat' }).click()
  assert((await page.getByRole('tab', { name: 'pc1' }).count()) === 0, 'sekme kapanmalı')
  await ctx2.close()

  assert(problems.length === 0, 'tarayıcı hataları:\n' + problems.join('\n'))
  console.log('\nTÜM ADIMLAR GEÇTİ. Ekran görüntüleri:', SHOTS)
}

function leftovers() {
  const out = []
  for (const [cmd, args] of [['ip', ['-o', 'link']], ['ip', ['netns', 'list']]]) {
    try {
      const txt = execFileSync(cmd, args, { encoding: 'utf8' })
      for (const l of txt.split('\n')) if (/nl-/.test(l)) out.push(l.trim())
    } catch { /* yok say */ }
  }
  try {
    const ps = execFileSync('pgrep', ['-af', 'dnsmasq'], { encoding: 'utf8' })
    out.push(...ps.split('\n').filter((l) => /netlab|br-inet/.test(l)))
  } catch { /* pgrep: eşleşme yok */ }
  return out
}

try {
  await main()
} catch (e) {
  failed = true
  console.error(e)
  if (globalThis.__problems?.length) console.error('Tarayıcı hataları:\n' + globalThis.__problems.join('\n'))
  try { await globalThis.__page?.screenshot({ path: path.join(SHOTS, 'hata.png') }) } catch { /* yok say */ }
} finally {
  if (browser) await browser.close()
  if (server) {
    server.kill('SIGTERM')
    await new Promise((resolve) => {
      const t = setTimeout(() => { server.kill('SIGKILL'); resolve() }, 60000)
      server.on('exit', () => { clearTimeout(t); resolve() })
    })
  }
  const left = leftovers()
  if (left.length) {
    failed = true
    console.error('ARTIK KAYNAK VAR:\n' + left.join('\n'))
  } else {
    console.log('Artık kaynak yok (netns/link/dnsmasq).')
  }
  rmSync(tmp, { recursive: true, force: true })
  process.exit(failed ? 1 : 0)
}
