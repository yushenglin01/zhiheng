/**
 * Opt-in end-to-end acceptance on a private Codex demonstration only.
 * Uses new synthetic rows and the built-in demo members. Existing dashboards
 * and rules are never selected. Pauses its own rules, even on failure.
 */
const { chromium, expect } = require('../../web/node_modules/@playwright/test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const [port, flag] = process.argv.slice(2)
if (!/^872[2-9]$/.test(port) || !['--synthetic-only', '--confirm-synthetic-cloud'].includes(flag)) {
  console.error('Usage: node scripts/codex-demo/verify-insights.cjs 8727 --confirm-synthetic-cloud')
  process.exit(2)
}
const cloud = flag === '--confirm-synthetic-cloud'
const origin = 'http://localhost:' + port
const run = String(Date.now())
const output = path.resolve(__dirname, '../../artifacts', 'insights-acceptance-' + run)
const name = '经营巡检 · 合成验收 ' + run
const day = (n) => new Date(Date.UTC(2026, 10, 22 + n)).toISOString().slice(0, 10)
function fixture(recovered) {
  const lines = ['day,department,channel,paid,spend,orders']
  for (let n = 0; n < (recovered ? 35 : 28); n++) {
    // ROI declines one point a day ending exactly on target. Only projected
    // values breach it. The separate order count drops only in the south.
    for (const dept of ['华东运营', '华南运营'])
      for (const channel of ['搜索', '短视频']) {
        lines.push(
          [
            day(n),
            dept,
            channel,
            n < 28 ? 100 - n : 99,
            100,
            dept === '华东运营' ? 100 : n >= 21 && n < 28 ? 20 : 180,
          ].join(','),
        )
      }
  }
  return lines.join('\n') + '\n'
}
const spec = {
  dateField: 'c0',
  deptField: 'c1',
  business: {
    topic: '合成经营指标',
    grain: '每天每个部门每个渠道一行',
    calendar: '按业务日',
    uniqueBy: ['c0', 'c1', 'c2'],
  },
  dimensions: [{ key: 'c2', name: '渠道', level: 'member' }],
  metrics: [
    ['paid', '支付成功流水', '元'],
    ['spend', '投放消耗', '元'],
    ['orders', '订单量', '单'],
  ].map(([key, name, unit], j) => ({
    key,
    name,
    unit,
    level: 'member',
    agg: 'sum',
    field: 'c' + (j + 3),
  })),
}
spec.metrics.push({
  key: 'published_rate',
  name: '原生回报率',
  level: 'member',
  agg: 'ratio',
  field: 'c3',
  denominator: 'c4',
  unit: '%',
})
const file = (f) => path.join(output, f)
const record = (f, x) => fs.writeFileSync(file(f + '.json'), JSON.stringify(x, null, 2))
async function verify() {
  const chrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  const browser = await chromium.launch({
    executablePath: fs.existsSync(chrome) ? chrome : undefined,
    args: ['--disable-background-networking', '--disable-component-update', '--disable-sync'],
  })
  const errors = []
  let dashboard = 0,
    provider,
    approved,
    admin
  const options = {
    baseURL: origin,
    locale: 'zh-CN',
    viewport: { width: 1440, height: 1000 },
    reducedMotion: 'reduce',
  }
  const ok = async (pending, expected = 200) => {
    const r = await pending
    assert.equal(r.status(), expected, new URL(r.url()).pathname + ' returned ' + r.status())
    return r.json()
  }
  const session = async (login) => {
    const page = await browser.newPage(options)
    page.setDefaultTimeout(16000)
    const info = await ok(page.request.get('/api/info', { maxRedirects: 0 }))
    assert(info.demo && !info.publicNetwork)
    const s = await ok(
      page.request.post('/api/login', {
        data: { login, demo: true, password: '' },
        maxRedirects: 0,
        headers: { Origin: origin },
      }),
    )
    assert.equal(s.user.login, login)
    const api = (route, data, method = data ? 'POST' : 'GET', status = 200) =>
      ok(
        page.request.fetch('/api' + route, {
          method,
          data,
          maxRedirects: 0,
          headers: { Origin: origin, 'X-CSRF-Token': s.csrf },
        }),
        status,
      )
    page.on('pageerror', (e) => errors.push(e.message))
    await page.route('**/*', (r) => {
      const u = new URL(r.request().url())
      if (u.origin !== origin && !['blob:', 'data:'].includes(u.protocol)) {
        errors.push('Unexpected origin')
        return r.abort()
      }
      if (u.pathname.endsWith('/analysis') && r.request().method() === 'POST') {
        const body = r.request().postDataJSON()
        if (
          body.explain &&
          (!cloud ||
            !provider ||
            login !== 'admin' ||
            !body.confirmCloud ||
            body.modelId !== provider.id ||
            u.pathname !== '/api/dashboards/' + dashboard + '/analysis' ||
            JSON.stringify(body.sources) !== JSON.stringify(approved))
        ) {
          errors.push('Unexpected model payload')
          return r.abort()
        }
      }
      return r.continue()
    })
    return { api, page, user: s.user }
  }
  const button = (scope, name) => scope.getByRole('button', { name, exact: true })
  const click = (scope, name) => button(scope, name).click()
  const act = async (page, url, action) => {
    const [r] = await Promise.all([
      ok(
        page.waitForResponse(
          (r) => new URL(r.url()).pathname === '/api' + url && r.request().method() === 'POST',
          { timeout: 80000 },
        ),
      ),
      action(),
    ])
    return r
  }
  const snap = (page, f, fullPage = false) =>
    page.screenshot({
      path: file(f + '.png'),
      animations: 'disabled',
      fullPage,
    })
  const rules = async () => (await admin.api('/monitors')).filter((m) => m.dashboardId === dashboard)
  const control = (m, action, expected = 200) =>
    admin.api(
      '/monitors/' + m.id + '/control',
      { version: m.version, action, marker: m.marker },
      'POST',
      expected,
    )
  const awaitRule = async (id, status) => {
    let current
    await expect
      .poll(
        async () => {
          current = (await rules()).find((m) => m.id === id)
          assert(!current?.lastError && !current?.invalid, 'Unexpected monitor error')
          return !current?.pending && current?.lastStatus
        },
        { timeout: 100000, intervals: [300, 750, 1500, 2500] },
      )
      .toBe(status)
    return current
  }
  try {
    admin = await session('admin')
    const { page, api } = admin
    const target = await session('chen')
    const outsider = await session('zhou')
    assert.equal(target.user.department, '华东运营')
    assert.equal(outsider.user.department, '华南运营')
    const publish = async (rel) => {
      await expect
        .poll(
          async () => {
            const status = (await api('/releases/' + rel.id)).phase
            assert.notEqual(status, 'failed')
            return status
          },
          { timeout: 75000 },
        )
        .toBe('ready')
    }
    if (cloud) {
      provider = (await api('/bi/models')).find((v) => v.cloudDemo)
      assert(provider, 'Pair the isolated Codex model first')
    }
    fs.mkdirSync(output, { recursive: true })
    const csv = fixture(false)
    fs.writeFileSync(file('before.csv'), csv)
    const src = await api('/sources', { name, kind: 'csv', csv })
    const source = '/sources/' + src.id
    const draft = await api(source + '/draft', { revision: src.revision, spec }, 'PUT')
    const release = await api(source + '/publish', {
      revision: draft.revision,
      spec,
    })
    await publish(release)
    approved = [{ id: src.id, version: release.id }]
    const plan = {
      title: name,
      from: day(21),
      to: day(27),
      compare: true,
      match: 'strict',
      sources: approved,
      metrics: ['s1_paid', 's1_spend', 's1_orders', 's1_published_rate'],
      links: [{ name: '渠道', fields: ['c2'] }],
      formulas: [
        {
          name: '投放回报率',
          op: 'percent',
          left: 's1_paid',
          right: 's1_spend',
        },
      ],
      charts: [],
    }
    const entry = await api('/dashboards', {
      plan,
      rolling: true,
      generation: 0,
    })
    dashboard = entry.id
    const route = '/dashboards/' + dashboard
    const url = '/cards?tab=smart&id=' + dashboard + '&insights=calc1'
    const policy = {
      metric: 'calc1',
      direction: 'down',
      limit: 30,
      target: 73,
      horizon: 5,
      outlier: true,
    }
    const req = { generation: entry.generation, sources: approved, policy }
    const native = await api(route + '/analysis', {
      ...req,
      policy: { ...policy, metric: 's1_published_rate' },
    })
    assert.equal(native.insight.drivers[0].mode, 'rate')
    assert.equal(native.insight.drivers[0].mix, 0)
    assert.equal(native.insight.drivers[0].within, -7)
    await target.api(route + '/analysis', req, 'POST', 404)
    await target.api(route + '/analysis/export', req, 'POST', 403)
    await api(route + '/analysis', { ...req, policy: { ...policy, horizon: 8 } }, 'POST', 400)
    if (cloud)
      await api(
        route + '/analysis',
        { ...req, explain: true, modelId: provider.id, confirmCloud: false },
        'POST',
        400,
      )
    await page.goto(url)
    const report = page.getByTestId('insight-report')
    await expect(report).toContainText('76%')
    await click(page, '预警设置')
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel(/最小变化幅度/).fill('30')
    await dialog.getByLabel(/日目标/).fill('73')
    await dialog.getByLabel('预测天数').selectOption('5')
    const preview = await act(page, route + '/analysis', () => click(dialog, '试算'))
    assert(preview.reviewKey && preview.reviewKey !== native.reviewKey)
    if (cloud) {
      const refreshed = await api(route + '/analysis', {
        ...req,
        explain: true,
        reviewKey: native.reviewKey,
        modelId: provider.id,
        confirmCloud: true,
      })
      assert(refreshed.reviewChanged && !refreshed.model && !refreshed.briefing)
      assert.equal(refreshed.reviewKey, preview.reviewKey)
      console.log('PASS a changed preview requires fresh consent before GPT')
    }
    const i = preview.insight
    assert.equal(i.status, 'watch')
    assert.equal(i.main.current, 76)
    assert.equal(i.main.previous, 83)
    assert.equal(i.outlook.history.length, 28)
    assert.equal(i.outlook.history.at(-1).value, 73)
    assert.deepEqual(
      i.signals.map((v) => v.id),
      ['forecast'],
    )
    assert.deepEqual(
      i.outlook.future.map((v) => v.value),
      [72, 71, 70, 69, 68],
    )
    assert(i.outlook.future.every((v) => v.risk && v.mae === 0 && v.tests >= 17))
    console.log('PASS forecast-only alert before actual breach', dashboard)
    record('forecast', preview)
    await dialog.getByLabel('跟进负责人').selectOption(String(target.user.id))
    await expect(button(dialog, '启用巡检与派单')).toBeDisabled()
    await dialog.getByLabel(/同意向该负责人/).check()
    await snap(page, '01-enable')
    const saved = await act(page, route + '/monitors', () => click(dialog, '启用巡检与派单'))
    const rule = await awaitRule(saved.id, 'watch')
    assert.equal(rule.history.length, 1)
    assert.equal(rule.history[0].mode, 'worker')
    assert.deepEqual(rule.lastCheck, rule.history[0])
    assert.equal(rule.history[0].dispatch, 'created')
    const taskId = rule.history[0].taskId
    assert.ok(taskId > 0)
    console.log('PASS automatic dispatch', rule.id, taskId)
    await control(rule, 'run')
    assert.deepEqual((await awaitRule(saved.id, 'watch')).history, rule.history)
    await expect(page.locator('[data-monitor="' + saved.id + '"]')).toContainText('任务 #' + taskId)
    await expect(page.locator('.report-bell .badge')).toBeVisible()
    await snap(page, '02-forecast')
    if (cloud) {
      await click(page, '模型解读')
      const select = page.getByLabel('报表模型')
      await select.selectOption(String(provider.id))
      await expect(button(page, '生成简报')).toBeDisabled()
      await page.getByLabel(/仅使用合成数据/).check()
      const gpt = await act(page, route + '/analysis', () => click(page, '生成简报'))
      assert(gpt.model && gpt.briefing.probes.length)
      assert.equal(gpt.reviewKey, preview.reviewKey)
      assert(gpt.briefing.probes.every((p) => gpt.insight.evidence.some((v) => p.evidence === v.id)))
      assert.deepEqual(gpt.insight, preview.insight)
      await expect(report).toContainText(gpt.briefing.summary)
      await snap(page, '03-briefing', true)
      record('briefing', gpt)
      console.log('PASS GPT briefing with checked evidence', gpt.model)
    }
    const [download] = await Promise.all([page.waitForEvent('download'), click(page, '导出分析')])
    await download.saveAs(file('forecast.xlsx'))
    const task = '/tasks/' + taskId
    const linked = await target.api(task)
    assert(
      linked.followup && linked.task.ownerId === admin.user.id && linked.task.assigneeId === target.user.id,
    )
    assert(!linked.task.body.includes('76%') && !linked.task.body.includes(name))
    await outsider.api(task + '/analysis', {}, 'POST', 404)
    await target.page.goto(task.replace('/tasks/', '/tasks?id='))
    const view = target.page.getByRole('dialog')
    const scoped = await act(target.page, task + '/analysis', () => click(view, '按我的权限复核'))
    assert.equal(scoped.insight.scope, target.user.department)
    assert.equal(scoped.insight.metrics.find((m) => m.key === 's1_spend').current, 1400)
    assert.equal(i.metrics.find((m) => m.key === 's1_spend').current, 2800)
    await view
      .getByRole('textbox')
      .fill('合成演练。已按本部门可见数据复算。末日实际值达到目标，下一日预测低于目标，待核对后续实际数据。')
    const submitted = await act(target.page, task + '/transition', () => click(view, '提交成果'))
    assert.equal(submitted.stage, 'review')
    await page.goto('/reports?tab=inbox')
    const row = page.locator('[data-monitor="' + saved.id + '"]')
    await expect(row).toContainText('待验收')
    await expect(row.locator('.brief')).toContainText('72%')
    await expect(row.locator('.brief')).toContainText('组内表现变化')
    await snap(page, '03-inbox')
    await row
      .locator('button')
      .filter({ hasText: '任务 #' + taskId })
      .first()
      .click()
    const review = page.getByRole('dialog')
    await review.getByLabel('验收意见').fill('已核实预测和实际数据分开呈现。')
    const done = await act(page, task + '/transition', () => click(review, '验收通过'))
    assert.equal(done.stage, 'approved')
    record('task', await api(task))
    console.log('PASS scoped recheck, unrelated account blocked, submit and approve')
    await control(rule, 'ack')
    await control(rule, 'pause', 409)
    const other = await api(route + '/monitors', {
      ...req,
      assigneeId: target.user.id,
      policy: { ...policy, metric: 's1_orders', target: undefined },
    })
    const skipped = await awaitRule(other.id, 'alert')
    await outsider.api(
      '/monitors/' + other.id + '/digest',
      { marker: skipped.marker, version: skipped.version },
      'POST',
      404,
    )
    assert.equal(skipped.history[0].dispatch, 'outside')
    assert.equal(skipped.history[0].taskId, undefined)
    console.log('PASS no dispatch when only the other department is affected')
    const next = fixture(true)
    fs.writeFileSync(file('after.csv'), next)
    const latest = await api(source + '/refresh', {
      revision: (await api(source)).source.revision,
      csv: next,
    })
    await publish(latest)
    await api(route + '/analysis', req, 'POST', 409)
    await target.api(task + '/analysis', {}, 'POST', 409)
    await outsider.api(task + '/analysis?latest=1', {}, 'POST', 404)
    const compatible = await target.api(task + '/analysis?latest=1', {})
    assert(compatible.rebased)
    assert.equal(compatible.insight.to, day(27))
    assert.equal(compatible.insight.scope, target.user.department)
    assert.equal(compatible.sources[0].version, latest.id)
    // Deliberately wait for a normal worker tick after publication. A manual
    // run would not demonstrate that a changed source is picked up.
    const recovered = await awaitRule(saved.id, 'normal')
    const otherClear = await awaitRule(other.id, 'normal')
    assert(recovered.history[0].recovered && otherClear.history[0].recovered)
    assert.equal(recovered.history[0].mode, 'worker')
    assert.equal(recovered.history[0].to, day(34))
    assert(!recovered.activeSince && !recovered.acknowledgedAt)
    assert.equal(recovered.history[0].stage, 'approved')
    assert.equal(
      (await api('/tasks')).filter((t) => t.title === '经营预警复核 · 巡检 #' + saved.id).length,
      1,
    )
    record('history', await rules())
    await page.goto('/reports?tab=inbox')
    await expect(row).toContainText('已恢复')
    await row.locator('summary').click()
    await snap(page, '04-recovered')
    assert.deepEqual(errors, [])
    console.log('PASS automatic recovery, rolled dates, stale report refusal', output)
  } finally {
    try {
      if (dashboard && admin) {
        for (const m of await rules()) if (m.enabled) await control(m, 'pause')
        assert((await rules()).every((m) => !m.enabled))
        console.log('Test rules paused')
      }
    } finally {
      await browser.close()
    }
  }
}
verify().catch((e) => {
  console.error(e)
  process.exitCode = 1
})
