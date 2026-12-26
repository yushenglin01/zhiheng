/**
 * Opt-in end-to-end check on the isolated Codex demo. Only these fresh,
 * synthetic sources are selected for the model request. Each run leaves its
 * own dashboard in the demo admin's space. No scheduler or recipients.
 */
const { chromium, expect } = require('../../web/node_modules/@playwright/test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const [port, consent] = process.argv.slice(2)
if (!/^872[2-9]$/.test(port) || consent !== '--confirm-synthetic-cloud') {
  console.error('Usage: node scripts/codex-demo/verify-dashboard.cjs 8727 --confirm-synthetic-cloud')
  process.exit(2)
}
const origin = 'http://localhost:' + port
const run = String(Date.now())
const output = path.resolve(__dirname, '../../artifacts', 'dashboard-acceptance-' + run)
const day = (n) => new Date(Date.UTC(2026, 11, 12 + n)).toISOString().slice(0, 10)
const fixture = (name, header, keys, fields, metric) => ({
  name: name + ' · ' + run,
  lines: [header],
  spec: {
    dateField: 'c0',
    deptField: 'c1',
    business: {
      topic: name,
      grain: '合成验收数据',
      calendar: '按业务日期',
      uniqueBy: keys,
    },
    dimensions: fields.map((name, i) => ({
      key: 'c' + (i + 2),
      name,
      level: 'member',
    })),
    metrics: [{ ...metric, level: 'member' }],
  },
})
const money = (key, name) => ({
  key,
  name,
  unit: '元',
  field: 'c5',
  divisor: 100,
  agg: 'sum',
  note: '单位分，除以 100 展示元。',
})
const cost = fixture(
  '合成投放计划',
  'business_day,dept,channel,product,plan_id,cost_fen',
  ['c4'],
  ['渠道', '游戏'],
  money('cost', '投放消耗'),
)
const paid = fixture(
  '合成支付流水',
  'paid_day,department,game,media,order_id,paid_fen',
  ['c4'],
  ['游戏', '渠道'],
  money('paid', '支付成功流水'),
)
const games = fixture('合成游戏资料', 'as_of,department,segment,game', ['c1', 'c3'], ['产品分组', '游戏'], {
  key: 'records',
  name: '资料条数',
  agg: 'count',
  unit: '条',
})
games.spec.business.calendar = '当前快照的资料日期'
for (const dept of ['华东运营', '华南运营']) {
  for (const [game, group, offset] of [
    ['海岛', '自研', 10],
    ['星桥', '联运', -10],
  ]) {
    games.lines.push([day(14), dept, group, game].join(','))
    for (let n = 0; n < 14; n++) {
      for (const [channel, spend, success] of [
        ['搜索广告', 50, 60],
        ['短视频广告', 100, 80],
      ]) {
        for (let i = 0; i < 2; i++)
          cost.lines.push(
            [day(n), dept, channel, game, 'A' + cost.lines.length, (spend + offset) * 100].join(','),
          )
        for (let i = 0; i < 3; i++)
          paid.lines.push(
            [
              day(n),
              dept,
              game,
              channel,
              'P' + paid.lines.length,
              (success + offset - (n < 7 ? 10 : 0)) * 100,
            ].join(','),
          )
      }
    }
  }
}

async function verify() {
  const chrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  const browser = await chromium.launch({
    executablePath: fs.existsSync(chrome) ? chrome : undefined,
    args: ['--disable-background-networking', '--disable-component-update', '--disable-sync'],
  })
  const page = await browser.newPage({
    baseURL: origin,
    locale: 'zh-CN',
    viewport: { width: 1440, height: 1000 },
    reducedMotion: 'reduce',
  })
  page.setDefaultTimeout(12000)
  const errors = []
  const ok = async (pending) => {
    const r = await pending
    assert.ok(r.ok(), new URL(r.url()).pathname + ' returned ' + r.status())
    return r.json()
  }
  const click = (name, where = page) => where.getByRole('button', { name, exact: true }).click()
  const call = async (suffix, action) => {
    const [result] = await Promise.all([
      ok(
        page.waitForResponse(
          (r) => new URL(r.url()).pathname === '/api' + suffix && r.request().method() === 'POST',
          { timeout: 75000 },
        ),
      ),
      action(),
    ])
    return result
  }
  const snap = (name) =>
    page.screenshot({
      path: path.join(output, name + '.png'),
      animations: 'disabled',
    })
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
    const api = (route, data, method = data ? 'POST' : 'GET') =>
      ok(
        page.request.fetch('/api' + route, {
          method,
          data,
          maxRedirects: 0,
          headers: { Origin: origin, 'X-CSRF-Token': session.csrf },
        }),
      )
    const demo = (await api('/bi/models')).find((m) => m.cloudDemo)
    assert.ok(demo, 'Pair the isolated Codex model first')
    fs.mkdirSync(output, { recursive: true })
    const ids = []
    for (const [i, source] of [cost, paid, games].entries()) {
      const csv = source.lines.join('\n') + '\n'
      fs.writeFileSync(path.join(output, ['cost', 'paid', 'games'][i] + '.csv'), csv)
      const src = await api('/sources', {
        kind: 'csv',
        name: source.name,
        csv,
      })
      assert.equal(src.name, source.name)
      const route = '/sources/' + src.id
      const draft = await api(route + '/draft', { revision: src.revision, spec: source.spec }, 'PUT')
      const release = await api(route + '/publish', {
        revision: draft.revision,
        spec: source.spec,
      })
      await expect
        .poll(
          async () => {
            const state = await api('/releases/' + release.id)
            assert.notEqual(state.phase, 'failed')
            return state.phase
          },
          { timeout: 75000 },
        )
        .toBe('ready')
      ids.push(src.id)
    }
    await page.route('**/*', (r) => {
      const u = new URL(r.request().url())
      if (u.origin !== origin && !['blob:', 'data:'].includes(u.protocol)) {
        errors.push('unexpected origin')
        return r.abort()
      }
      if (u.pathname === '/api/dashboards/design') {
        const body = r.request().postDataJSON()
        if (
          body.modelId !== demo.id ||
          !body.confirmCloud ||
          JSON.stringify(body.sources.map((s) => s.id)) !== JSON.stringify(ids) ||
          !body.sources[2].lookup
        ) {
          errors.push('unexpected model request')
          return r.abort()
        }
      }
      return r.continue()
    })
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto('/cards?tab=smart&sources=' + ids.join(','))
    await expect(page.locator('.selected-source')).toHaveCount(3)
    await expect(page.locator('textarea')).toHaveCount(0)
    await page.getByLabel('将来源 3 作为快照维表').check()
    await page
      .getByLabel('想看什么看板？')
      .fill(
        '生成 2026-12-19 至 2026-12-25 的完整经营看板。按渠道和游戏关联投放消耗与支付成功流水，按游戏从资料维表带出产品分组，并展示这三个维度。计算投放回报率（支付成功流水除以投放消耗，显示百分比）。给出每日趋势及前七天环比。',
      )
    await page.getByLabel('报表模型').selectOption(String(demo.id))
    await expect(page.getByRole('button', { name: '生成完整看板' })).toBeDisabled()
    await page.getByLabel(/仅使用合成数据/).check()
    await snap('01-source')
    const [designed, rendered] = await Promise.all([
      call('/dashboards/design', () => click('生成完整看板')),
      ok(
        page.waitForResponse((r) => new URL(r.url()).pathname === '/api/dashboards/run', { timeout: 75000 }),
      ),
    ])
    const p = designed.plan
    assert.equal(p.compare, true)
    assert.equal(p.match, 'strict')
    assert.deepEqual(p.links.map((l) => l.fields.join('/')).sort(), ['c2/c3/', 'c3/c2/c3', '//c2'].sort())
    assert.equal(p.formulas.length, 1)
    assert.deepEqual(
      [p.formulas[0].op, p.formulas[0].left, p.formulas[0].right],
      ['percent', 's2_paid', 's1_cost'],
    )
    assert.equal(rendered.checks.length, 2)
    for (const proof of rendered.checks) {
      assert.equal(proof.full, true)
      assert.deepEqual([proof.keys, proof.matched, proof.multi, proof.direct], [56, 56, 56, 336])
      assert.deepEqual(proof.rawRows, [112, 168, 4])
    }
    assert.deepEqual(rendered.result.total, {
      s1_cost: 8400,
      s2_paid: 11760,
      calc1: 140,
    })
    assert.deepEqual(rendered.result.previous[0].total, {
      s1_cost: 8400,
      s2_paid: 10080,
      calc1: 120,
    })
    const figures = (i) => rendered.result.extra.find((v) => v.plan.group === 'k' + (i + 1))
    const segment = p.links.findIndex((l) => l.fields[2] === 'c2')
    assert.deepEqual(
      figures(segment)
        .rows.map((r) => r.s1_cost)
        .sort(),
      [3640, 4760],
    )
    assert(!JSON.stringify(rendered).includes('scope_dept'))
    fs.writeFileSync(path.join(output, 'plan.json'), JSON.stringify(designed, null, 2))
    const roi = page.locator('[data-metric="calc1"] strong')
    await expect(roi).toHaveText('140.00%')
    await click('保存看板')
    const modal = page.getByRole('dialog')
    await modal.getByLabel('看板名称').fill('合成关联验收 · ' + run)
    const saved = await call('/dashboards', () => click('确认保存', modal))
    await page.waitForURL('**/cards?tab=smart&id=' + saved.id)
    await page.reload()
    await expect(roi).toHaveText('140.00%')
    await page.locator('.trace summary').click()
    await expect(page.locator('.trace')).toContainText('56 / 56')
    await snap('02-joined')
    await page.locator('.trace summary').click()
    const [file] = await Promise.all([page.waitForEvent('download'), click('导出 Excel')])
    await file.saveAs(path.join(output, 'dashboard.xlsx'))
    const channel = p.links.findIndex((l) => l.fields[0] === 'c2')
    const tile = page.locator('article[data-group="k' + (channel + 1) + '"]').first()
    await click('条形图', tile)
    const reply = await call('/dashboards/run', () => tile.getByRole('button', { name: /搜索广告/ }).click())
    assert.deepEqual(reply.result.total, {
      s1_cost: 2800,
      s2_paid: 5040,
      calc1: 180,
    })
    await expect(roi).toHaveText('180.00%')
    await snap('03-filter')
    assert.deepEqual(errors, [])
    console.log(
      'PASS cloud GPT, two facts and a dimension, 56 matched keys and 140% return, filtered to 180%.',
    )
    console.log(page.url(), output)
  } finally {
    await browser.close()
  }
}
verify().catch((e) => {
  console.error(e.message)
  process.exitCode = 1
})
