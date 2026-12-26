/**
 * Opt-in real-browser verification for the isolated, localhost-only Codex demo.
 * Creates a fresh synthetic CSV source and a manual report to the demo admin's
 * own inbox. Never reuses a browser profile or a pre-existing data source.
 */
const { chromium, expect } = require('../../web/node_modules/@playwright/test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const [port, flag] = process.argv.slice(2)
if (!/^872[2-9]$/.test(port) || flag !== '--confirm-synthetic-cloud') {
  console.error('Usage: node scripts/codex-demo/verify-bi.cjs 8727 --confirm-synthetic-cloud')
  process.exit(2)
}
const origin = 'http://localhost:' + port
const run = String(Date.now())
const output = path.resolve(__dirname, '../../artifacts', 'bi-acceptance-' + run)
const sourceName = '合成收款明细 · ' + run
const title = '合成收款验收周报 · ' + run
const businessDay = (n) => new Date(Date.now() + (8 + n * 24) * 3600000).toISOString().slice(0, 10)
const rows = ['pay_day,dept,order_id,region,pay_status,amount_fen,refund_fen']
for (let day = -14; day < 0; day++) {
  for (const [dept, region] of [
    ['华东运营', '东区'],
    ['华南运营', '南区'],
  ]) {
    for (const state of ['paid', 'failed']) {
      rows.push(
        [
          businessDay(day),
          dept,
          'O' + String(rows.length).padStart(3, '0'),
          region,
          state,
          state === 'failed' ? 990000 : day < -7 ? 8000 : 10000,
          state === 'paid' ? 100 : 0,
        ].join(','),
      )
    }
  }
}
const csv = Buffer.from(rows.join('\n'), 'utf8')
const hint =
  '每行一笔订单，按支付日统计。只需要大区维度和两个指标，支付成功流水、扣退款净收入，两者都叫收入。两项都只统计 pay_status 为 paid 的记录，失败订单不算；金额以分存储，报表展示元。净收入为成功流水减退款。'
async function verify() {
  const macChrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  const browser = await chromium.launch({
    executablePath: fs.existsSync(macChrome) ? macChrome : undefined,
    args: ['--disable-background-networking', '--disable-component-update', '--disable-sync'],
  })
  const page = await browser.newPage({
    baseURL: origin,
    locale: 'zh-CN',
    viewport: { width: 1440, height: 1000 },
    reducedMotion: 'reduce',
  })
  const errors = []
  page.setDefaultTimeout(12000)
  const modal = page.getByRole('dialog')
  const click = (name, where = page) => where.getByRole('button', { name, exact: true }).click()
  const take = (name) =>
    page.screenshot({
      path: path.join(output, name + '.png'),
      animations: 'disabled',
    })
  const ok = async (promise) => {
    const r = await promise
    assert.ok(r.ok(), new URL(r.url()).pathname + ' returned ' + r.status())
    return r.json()
  }
  const response = (suffix) =>
    ok(
      page.waitForResponse(
        (r) => new URL(r.url()).pathname.endsWith(suffix) && r.request().method() === 'POST',
        { timeout: 75000 },
      ),
    )
  const call = async (suffix, action) => {
    const [body] = await Promise.all([response(suffix), action()])
    return body
  }
  try {
    const info = await ok(page.request.get('/api/info', { maxRedirects: 0 }))
    assert.equal(info.demo, true)
    assert.ok(!info.publicNetwork)
    const session = await ok(
      page.request.post('/api/login', {
        headers: { Origin: origin },
        data: { login: 'admin', demo: true, password: '' },
        maxRedirects: 0,
      }),
    )
    assert.equal(session.user.login, 'admin')
    const models = await ok(page.request.get('/api/bi/models'))
    const demo = models.find((m) => m.cloudDemo)
    assert.ok(demo, 'No paired cloud model in this demo')
    const consent = async (area) => {
      await area.getByLabel('报表模型').selectOption(String(demo.id))
      await area.getByLabel(/仅使用合成数据/).check()
    }
    await page.route('**/*', (r) => {
      const u = new URL(r.request().url())
      if (u.origin !== origin && !['blob:', 'data:'].includes(u.protocol)) {
        errors.push('unexpected origin')
        return r.abort()
      }
      return r.continue()
    })
    page.on('pageerror', (e) => errors.push(e.message))
    fs.mkdirSync(output, { recursive: true })
    fs.writeFileSync(path.join(output, 'orders.csv'), csv)
    await page.goto('/sources')
    await click('接入数据源')
    await modal.getByLabel('数据源名称').fill(sourceName)
    await modal
      .locator('input[type=file]')
      .setInputFiles({ name: 'orders.csv', mimeType: 'text/csv', buffer: csv })
    await click('预览数据', modal)
    await expect(modal).toContainText('56 行 · 7 列')
    const src = await call('/api/sources', () => click('保存并配置指标', modal))
    assert.equal(src.name, sourceName)
    await page.waitForURL('**/metrics?id=' + src.id)
    await expect(page.getByRole('heading', { name: sourceName })).toBeVisible()
    console.log('Created synthetic source', src.id)
    await click('用 AI 理解数据')
    await modal.getByLabel('补充业务背景').fill(hint)
    await consent(modal)
    const draft = await call('/api/sources/' + src.id + '/understand', () => click('分析并建议口径', modal))
    assert.equal(draft.model, demo.name)
    const { spec, profile } = draft.proposal
    assert.equal(profile.rows, 56)
    assert.equal(spec.dateField, 'c0')
    assert.equal(spec.deptField, 'c1')
    assert.ok(
      spec.metrics.every((m) => m.level === 'admin') && spec.dimensions.every((d) => d.level === 'admin'),
    )
    const region = spec.dimensions.find((d) => d.key === 'c3')
    const match = (m) =>
      m.field === 'c5' && m.divisor === 100 && m.whereField === 'c4' && m.whereValue === 'paid'
    const gross = spec.metrics.find((m) => m.agg === 'sum' && match(m))
    const net = spec.metrics.find((m) => m.agg === 'difference' && m.denominator === 'c6' && match(m))
    assert.ok(region && gross && net, 'Review proposed status, region, units and refund logic')
    await expect(modal).toContainText('pay_status = paid')
    await take('01-proposal')
    await click('应用到草稿', modal)
    await click('保存草稿')
    await expect(page.getByText('已载入草稿', { exact: true })).toBeVisible()
    await click('发布到 Rill')
    await click('确认发布')
    await expect(page.getByRole('button', { name: '一句话生成报表' })).toBeEnabled({ timeout: 70000 })
    await click('一句话生成报表')
    await expect(page.getByLabel('当前数据源')).toHaveValue(String(src.id))
    await page
      .locator('textarea')
      .fill(
        '生成 ' +
          businessDay(-7) +
          ' 至 ' +
          businessDay(-1) +
          ' 的收入周报，按' +
          region.name +
          '拆分，附每日趋势，和前七天环比。',
      )
    await consent(page)
    const choice = await call('/api/reports/compose', () => click('生成报表'))
    const options = choice.clarification?.options
    assert.ok(
      options?.some((o) => o.key === gross.key) && options.some((o) => o.key === net.key),
      'Expected a choice of both revenue definitions',
    )
    await take('02-clarify')
    const res = await call('/api/reports/compose', () =>
      page.locator('.choose-term button').filter({ hasText: net.name }).click(),
    )
    assert.equal(res.model, demo.name)
    const r = res.result
    assert.equal(r.version, choice.version)
    assert.equal(r.plan.sourceId, src.id)
    assert.deepEqual(r.plan.metrics, [net.key])
    assert.equal(r.total[net.key], 1386)
    assert.equal(r.previous[0].total[net.key], 1106)
    const parts = [r, ...(r.extra || [])]
    assert.equal(parts.find((s) => s.plan.group === 'day').rows.length, 7)
    assert.deepEqual(
      parts.find((s) => s.plan.group === region.key).rows.map((row) => row[net.key]),
      [693, 693],
    )
    await expect(page.locator('.totals')).toContainText('1,386.00')
    await take('03-report')
    const download = page.waitForEvent('download')
    await click('导出 Excel')
    const xlsx = path.join(output, 'report.xlsx')
    await (await download).saveAs(xlsx)
    await click('保存为自动报表')
    await modal.getByLabel('报表名称').fill(title)
    await expect(modal.getByLabel('生成方式')).toHaveValue('manual')
    await expect(modal.locator('.recipients input:checked')).toHaveCount(1)
    const saved = await call('/api/reports', () => click('保存报表', modal))
    assert.equal(saved.scheduled, false)
    const persisted = (await ok(page.request.get('/api/reports'))).find((item) => item.id === saved.id)
    assert.deepEqual(persisted.targets, [session.user.id])
    assert.deepEqual(persisted.layout, r.layout)
    const row = page.getByRole('row').filter({ hasText: title })
    await click('立即运行', row)
    await expect(row).toContainText('已送达', { timeout: 65000 })
    const [delivery] = await Promise.all([
      ok(page.waitForResponse((r) => /\/api\/deliveries\/\d+$/.test(r.url()))),
      click('查看报表', row),
    ])
    assert.deepEqual(delivery.total, r.total)
    assert.deepEqual(delivery.layout, r.layout)
    assert.deepEqual(delivery.previous[0].total, r.previous[0].total)
    await take('04-inbox')
    await page.goto('/metrics?id=' + src.id)
    await click('历史报表对账')
    const rec = '/api/sources/' + src.id + '/reconcile'
    await call(rec, () => modal.locator('input[type=file]').setInputFiles(xlsx))
    const groupIndex = parts.findIndex((s) => s.plan.group === region.key) + 1
    await expect(modal.getByLabel('Rill 分组')).toBeVisible()
    if ((await modal.getByLabel('工作表').inputValue()) !== String(groupIndex)) {
      await call(rec, () => modal.getByLabel('工作表').selectOption(String(groupIndex)))
    }
    await modal.getByLabel('Rill 分组').selectOption(region.key)
    const audit = await call(rec, () => click('开始对账', modal))
    assert.equal(audit.rows, 3)
    assert.equal(audit.findings[0].status, 'match')
    assert.equal(audit.findings[0].best.metric, net.key)
    await expect(modal).toContainText('核对结果')
    await take('05-reconcile')
    assert.deepEqual(errors, [])
    console.log(
      'PASS',
      demo.name,
      '56 rows including 28 failed. Net 1386 vs 1106. Two regions, daily trend, manual inbox and XLSX verified.',
    )
    console.log(output)
  } finally {
    await browser.close()
  }
}
verify().catch((err) => {
  console.error(err.message, err.stack?.split('\n').slice(-2).join('\n'))
  process.exitCode = 1
})
