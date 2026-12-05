// Uçtan uca duman testi: Go binary'sini derler, netns runtime ile sunucuyu başlatır,
// Playwright ile editörü baştan sona dener. Kullanım: node e2e/smoke.mjs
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
const DOC_IMG = path.join(root, 'docs/img/editor.png')
const PASSWORD = 'duman-testi-123'
mkdirSync(SHOTS, { recursive: true })
// README görüntüsü yalnızca README_SHOTS=1 ile (docs/img/editor.png) yeniden üretilir.
const README_SHOTS = process.env.README_SHOTS === '1'
if (README_SHOTS) mkdirSync(path.dirname(DOC_IMG), { recursive: true })

const tmp = mkdtempSync(path.join(os.tmpdir(), 'netlab-e2e-'))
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
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 })
  const page = await ctx.newPage()
  const problems = []
  globalThis.__problems = problems
  page.on('console', (m) => {
    if (m.type() === 'error' && !/status of 401/.test(m.text())) problems.push(`console: ${m.text()}`)
  })
  page.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`))
  globalThis.__page = page
  const shot = (name) => page.screenshot({ path: path.join(SHOTS, `${name}.png`) })

  step('Giriş')
  await page.goto(base)
  await page.getByLabel('Parola').waitFor()
  await shot('01-giris')
  await page.getByLabel('Parola').fill('yanlis-parola')
  await page.getByRole('button', { name: 'Giriş yap' }).click()
  await page.getByText('Parola yanlış.').waitFor()
  await page.getByLabel('Parola').fill(PASSWORD)
  await page.getByRole('button', { name: 'Giriş yap' }).click()
  await page.getByRole('heading', { name: 'Laboratuvarlar' }).waitFor()
  await shot('02-lab-listesi-bos')

  step('Yeni lab')
  await page.getByRole('button', { name: 'Yeni lab' }).click()
  await page.getByLabel('Lab adı').waitFor()
  assert(/#\/lab\/lab-[0-9a-f]{6}/.test(page.url()), 'URL hash lab kimliğini içermeli: ' + page.url())
  await page.getByLabel('Lab adı').fill('Duman testi')
  await page.getByRole('button', { name: 'Bilgisayar ekle' }).waitFor()
  await page.locator('.loading').waitFor({ state: 'detached' })
  await page.waitForTimeout(200)

  const canvas = page.getByTestId('canvas')
  const dropAt = async (kind, x, y) => {
    await page.locator(`.pcard[data-kind="${kind}"]`).dragTo(canvas, { targetPosition: { x, y } })
    if (process.env.DEBUG_E2E) console.log('drop', kind, x, y, await page.locator('.react-flow__node').evaluateAll((els) => els.map((e) => e.style.transform)))
  }
  step('Cihazlar sürükle-bırak')
  await dropAt('pc', 140, 300)
  await dropAt('router', 440, 300)
  await dropAt('pc', 740, 300)
  await page.locator('.dnode').nth(2).waitFor()
  assert((await page.locator('.dnode').count()) === 3, '3 düğüm bekleniyordu')
  assert((await page.locator('.dnode-name', { hasText: /^pc1$/ }).count()) === 1, 'pc1 adı')
  assert((await page.locator('.dnode-name', { hasText: /^r1$/ }).count()) === 1, 'r1 adı')
  assert((await page.locator('.dnode-name', { hasText: /^pc2$/ }).count()) === 1, 'pc2 adı')
  await shot('03-cihazlar')

  // Delete ile silme denemesi: geçici bir anahtar ekle, seç, sil.
  await dropAt('switch', 440, 120)
  await page.locator('.dnode.kind-switch').waitFor()
  await page.locator('.dnode.kind-switch .dnode-name').click()
  await page.keyboard.press('Delete')
  await page.waitForFunction(() => document.querySelectorAll('.dnode.kind-switch').length === 0)

  const connect = async (fromName, toName) => {
    const from = page.locator('.dnode', { has: page.locator('.dnode-name', { hasText: new RegExp(`^${fromName}$`) }) })
    const to = page.locator('.dnode', { has: page.locator('.dnode-name', { hasText: new RegExp(`^${toName}$`) }) })
    await from.locator('.dnode-icon').hover()
    const pb = await from.locator('.dnode-port').boundingBox()
    const tb = await to.locator('.dnode-icon').boundingBox()
    await page.mouse.move(pb.x + pb.width / 2, pb.y + pb.height / 2)
    await page.mouse.down()
    await page.mouse.move(tb.x + tb.width / 2 - 10, tb.y + tb.height / 2, { steps: 12 })
    await page.mouse.move(tb.x + tb.width / 2, tb.y + tb.height / 2, { steps: 4 })
    await page.mouse.up()
  }

  step('Kablolar')
  await connect('pc1', 'r1')
  const dlg = page.getByRole('dialog')
  await dlg.waitFor()
  assert((await dlg.getByLabel('pc1 arayüzü').inputValue()) === 'eth0', 'pc1 için ilk boş arayüz eth0')
  assert((await dlg.getByLabel('r1 arayüzü').inputValue()) === 'eth0', 'r1 için ilk boş arayüz eth0')
  await shot('04-arayuz-secimi')
  await dlg.getByRole('button', { name: 'Tamam' }).click()
  await dlg.waitFor({ state: 'hidden' })
  await connect('r1', 'pc2')
  await dlg.waitFor()
  assert((await dlg.getByLabel('r1 arayüzü').inputValue()) === 'eth1', 'ikinci kablo r1 için eth1 önerilmeli')
  await dlg.getByRole('button', { name: 'Tamam' }).click()
  await dlg.waitFor({ state: 'hidden' })
  await page.waitForFunction(() => document.querySelectorAll('.react-flow__edge').length === 2)

  step('IP adresleri')
  const select = (name) => page.locator('.dnode-name', { hasText: new RegExp(`^${name}$`) }).click()
  await select('pc1')
  await page.getByLabel('eth0 IPv4').fill('10.1.1.10')
  await page.getByText('Önek uzunluğu gerekli').waitFor() // anlık doğrulama
  await page.getByLabel('eth0 IPv4').fill('10.1.1.10/24')
  await page.getByLabel('Varsayılan ağ geçidi').fill('10.1.1.1')
  await select('r1')
  await page.getByLabel('eth0 IPv4').fill('10.1.1.1/24')
  await page.getByLabel('eth1 IPv4').fill('10.1.2.1/24')
  await select('pc2')
  await page.getByLabel('eth0 IPv4').fill('10.1.2.10/24')
  await page.getByLabel('Varsayılan ağ geçidi').fill('10.1.2.1')
  await page.locator('.react-flow__edge').first().locator('path.react-flow__edge-interaction').click({ force: true })
  await page.getByText('A ucu', { exact: true }).waitFor()
  await shot('05-ip-ve-kablo-secili')

  step('Kaydet ve yenile')
  assert(await page.getByText('Kaydedilmemiş değişiklik').isVisible(), 'kaydedilmemiş göstergesi')
  await page.keyboard.press('Control+s')
  await page.getByText('✓ Kaydedildi').waitFor()
  await page.reload()
  await page.locator('.dnode').nth(2).waitFor()
  assert((await page.locator('.dnode').count()) === 3, 'yenilemeden sonra 3 düğüm')
  await page.waitForFunction(() => document.querySelectorAll('.react-flow__edge').length === 2)
  assert((await page.getByLabel('Lab adı').inputValue()) === 'Duman testi', 'lab adı korunmalı')
  await select('r1')
  assert((await page.getByLabel('eth1 IPv4').inputValue()) === '10.1.2.1/24', 'IP korunmalı')
  await shot('06-yenileme-sonrasi')

  step('Başlat')
  await page.getByRole('button', { name: 'Başlat', exact: true }).first().click()
  await page.waitForFunction(() => document.querySelectorAll('.dnode.status-running').length === 3, null, { timeout: 90000 })
  await page.getByRole('status', { name: 'Durum: Çalışıyor' }).first().waitFor()
  await page.getByText('Düzenlemek için durdurun').first().waitFor()
  assert(await page.getByLabel('Cihaz adı').isDisabled(), 'çalışırken alanlar kilitli')
  await page.waitForTimeout(600)
  await shot('07-calisiyor')

  step('Açık tema')
  await page.getByRole('button', { name: 'Açık temaya geç' }).click()
  await page.waitForTimeout(300)
  assert((await page.locator('html').getAttribute('data-theme')) === 'light', 'açık tema')
  await shot('08-acik-tema')
  await page.getByRole('button', { name: 'Koyu temaya geç' }).click()

  step('Durdur')
  await page.getByRole('button', { name: 'Durdur', exact: true }).first().click()
  await page.waitForFunction(
    () => document.querySelectorAll('.dnode.status-stopped').length === 3 && !document.querySelector('.lock-hint'),
    null,
    { timeout: 60000 },
  )
  await shot('09-durdu')

  if (README_SHOTS) {
    step('Docs ekran görüntüsü (2x, durmuş lab, r1 seçili)')
    const ctx2 = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 })
    const p2 = await ctx2.newPage()
    await p2.goto(base)
    await p2.getByLabel('Parola').fill(PASSWORD)
    await p2.getByRole('button', { name: 'Giriş yap' }).click()
    await p2.getByRole('heading', { name: 'Laboratuvarlar' }).waitFor()
    await p2.getByRole('button', { name: /labını aç/ }).click()
    await p2.waitForFunction(() => document.querySelectorAll('.dnode.status-stopped').length === 3, null, { timeout: 30000 })
    await p2.locator('.dnode-name', { hasText: /^r1$/ }).click()
    await p2.getByLabel('eth1 IPv4').waitFor()
    await p2.waitForTimeout(800)
    await p2.screenshot({ path: DOC_IMG })
    await ctx2.close()
  }

  step('Lab listesi')
  await page.getByRole('button', { name: 'Laboratuvar listesine dön' }).click()
  await page.getByRole('heading', { name: 'Laboratuvarlar' }).waitFor()
  await page.locator('.lab-card').first().waitFor()
  await shot('10-lab-listesi')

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
