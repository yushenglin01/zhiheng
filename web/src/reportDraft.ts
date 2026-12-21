import { ui } from './i18n'
import { addReview, type Definition, type Schedule, type Step } from './workflow'
import type { Source } from './types'
import type { EmployeeView } from './ai'

const weekdays = '一二三四五六日'
function timing(q: string): Schedule | undefined {
  const weekly = q.match(/每(?:周|星期)([一二三四五六日天1-7])/)
  const daily = /每天|每日/.test(q)
  if (
    /每月|每季度|工作日|隔周|双周|每隔|每小时/.test(q) ||
    (!weekly && /每周|每星期/.test(q)) ||
    (weekly && daily)
  )
    throw Error(ui('请明确一个每日或每周的执行时间，其他频率可在触发器中设置。'))
  if (!weekly && !daily) return
  const tm = q.match(
    /(早上|上午|中午|下午|晚上|凌晨)?(\d{1,2}|十[一二]?|[一二三四五六七八九])[:点时](半|\d{1,2})?/,
  )
  let at = '08:30'
  if (tm) {
    let h =
      Number(tm[2]) ||
      ['零', '一', '二', '三', '四', '五', '六', '七', '八', '九', '十', '十一', '十二'].indexOf(tm[2])
    if (tm[2] === '0' || tm[2] === '00') h = 0
    if (['下午', '晚上'].includes(tm[1]) && h < 12) h += 12
    const m = tm[3] === '半' ? 30 : Number(tm[3] || 0)
    if (h > 23 || h < 0 || m >= 60) throw Error(ui('时间超出范围，请使用 24 小时制。'))
    at = [h, m].map((x) => String(x).padStart(2, '0')).join(':')
  }
  if (!weekly) return { kind: 'daily', at }
  const day = weekly[1].replace('天', '日')
  return { kind: 'weekly', at, weekday: Number(day) || weekdays.indexOf(day) + 1 }
}
export function reportDraft(input: string, src: Source, staff: EmployeeView[]): Definition {
  const q = input.trim().replace(/：/g, ':').replace(/\s/g, '')
  if (!q || q.length > 320) throw Error(ui('请用 320 字以内描述报表。'))
  const schedule = timing(q)
  const periods =
    q.match(/上个月|上月|本月|这个月|上周|本周|这周|今日|今天|昨日|昨天|前天|(?:最近|近|过去)\d+天/g) ?? []
  if (periods.length > 1 || /同比|环比|季度|今年|去年|明天|下周|未来|预测|\d{4}年|\d{4}-\d/.test(q))
    throw Error(ui('请指定单个相对日期范围。对比分析请在流程里另加取数节点。'))
  const period =
    periods[0] ?? (schedule?.kind === 'weekly' ? '上周' : schedule?.kind === 'daily' ? '昨天' : '近7天')
  const dims = src.spec.dimensions.filter((d) => q.includes(d.name))
  const metrics = src.spec.metrics.filter(
    (m) =>
      q.toLowerCase().includes(m.name.replace(/\s/g, '').toLowerCase()) ||
      new RegExp(
        '(?:^|[^a-z0-9_])' + m.key.replace(/[.*+?^$`{}()|[\]\\]/g, '\\$&') + '(?=$|[^a-z0-9_])',
        'i',
      ).test(q),
  )
  if (!metrics.length && /投放(?:费用|成本)?|花费/.test(q) && !/roi|回报|回收|比率|率/i.test(q)) {
    const spend = src.spec.metrics.find((m) => m.key === 'spend' && /消耗|投放|花费/.test(m.name))
    if (spend) metrics.push(spend)
  }
  if (/仅限|筛选|限定|排除|只看|过滤|大于|小于|不超过|不低于|[<>]=?/.test(q))
    throw Error(ui('含筛选条件，请在取数节点中逐项设置，确认后再发布。'))
  if (!metrics.length) throw Error(ui('没有识别到当前数据源的可用指标，请按下方名称填写。'))
  if (dims.length > 1 || (!dims.length && /(按|分组|拆分)/.test(q)))
    throw Error(ui('请指定一个可用的分组维度。'))
  const dimension = dims[0]
  const data = staff.flatMap((e) =>
    e.skills
      .filter((s) => s.run && s.kind === 'data' && s.sources.includes(src.id))
      .map((s) => ({ agentId: e.id, skillId: s.skillId })),
  )
  const docs = staff.flatMap((e) =>
    e.skills
      .filter((s) => s.run && s.kind === 'knowledge')
      .map((s) => ({ agentId: e.id, skillId: s.skillId })),
  )
  if (!src.currentId || !data.length) throw Error(ui('请选择已发布且有权执行的数据源和问数员工。'))
  const label = metrics.map((m) => m.name).join('和')
  const nodes: Step[] = metrics.map((m, i) => ({
    key: 'data_' + (i + 1),
    kind: 'agent',
    name: m.name.slice(0, 36),
    ...data[0],
    sourceId: src.id,
    question: period + (dimension ? '按' + dimension.name : '') + '查看' + m.name,
    needs: [],
  }))
  if (/口径|知识|依据|文档|资料|定义/.test(q)) {
    if (!docs.length) throw Error(ui('当前无可用于工作流的知识检索员工。'))
    nodes.push({
      key: 'docs',
      kind: 'agent',
      name: '核对指标口径',
      ...docs[0],
      question: label + '的统计口径和计算方法',
      needs: [],
    })
  }
  if (nodes.length > 16) throw Error(ui('一次最多生成 16 个员工步骤。'))
  if (nodes.length > 1)
    nodes.push({ key: 'report', kind: 'merge', name: '汇总指标与依据', needs: nodes.map((n) => n.key) })
  const recipients = /发送|发给|推送|投递|抄送|分发|收件人|转发|通知/.test(q)
  const draft: Definition = {
    name:
      ((dimension?.name ?? '') + label).slice(0, 41) +
      (schedule?.kind === 'weekly' ? '周报' : schedule?.kind === 'daily' ? '日报' : '报告'),
    nodes,
    schedule,
    note: '请确认统计范围、取数条件和接收范围。按执行时的权限重新计算。',
    recipients: [],
  }
  if (recipients || /审批|审核|复核/.test(q)) addReview(draft, recipients)
  return draft
}
