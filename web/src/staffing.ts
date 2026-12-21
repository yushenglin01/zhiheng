import { ui } from './i18n'
import { employee, key, kinds, type Kind, type Options, type EmployeeView } from './ai'
import type { Member, TeamConfig } from './boards'

const roles: Record<Kind, { match: RegExp; title: string; duty: string }> = {
  data: {
    match: /问数|指标|数据|统计|消耗|营收|渠道|财务|分析|投放|roi/i,
    title: '经营分析师',
    duty: '按授权范围核对指标、时间和异常变化',
  },
  knowledge: {
    match: /制度|文档|手册|检索|知识|口径|政策|资料|依据|weknora/i,
    title: '知识专员',
    duty: '检索获准资料，给出口径与原文出处',
  },
  tool: {
    match: /工具|工单|接口|审批查询|mcp/i,
    title: '流程专员',
    duty: '通过已审批工具核实状态，记录结果与异常',
  },
  chat: {
    match: /写作|起草|润色|文案|邮件|撰写|总结|简报|对话/,
    title: '文稿助理',
    duty: '汇总已经核实的信息，标清假设与待确认事项',
  },
}
const order = Object.keys(roles) as Kind[]
function intents(q: string) {
  return order
    .filter((k) => roles[k].match.test(q))
    .sort((a, b) => q.search(roles[a].match) - q.search(roles[b].match))
}
function compact(s: string, limit: number) {
  return Array.from(s.trim()).slice(0, limit).join('')
}
function title(q: string, fallback: string) {
  return compact(q.match(/(?:叫作?|名为|名称为|命名为)[「“"]?([^，。；、”」"\s]{2,32})/)?.[1] || fallback, 48)
}
export function draftEmployee(q: string, o: Options, sources: { name: string; id: number }[]) {
  const d = employee(),
    notes: string[] = []
  const named = o.skills.filter((s) => q.includes(s.name)).sort((a, b) => b.name.length - a.name.length)
  const wanted = Array.from(new Set([...named.map((x) => x.kind), ...intents(q)]))
  if (!wanted.length) wanted.push('chat')
  const chosen: Options['skills'] = []
  let models = o.models.slice()
  for (const kind of wanted) {
    const s = named.find((x) => x.kind === kind) || o.skills.find((x) => x.kind === kind && kind !== 'tool')
    if (!s) {
      notes.push(kind === 'tool' ? '请在技能清单中明确选择已获批的工具' : '暂无可用的' + kinds[kind])
      continue
    }
    const valid = models.filter((m) =>
      kind === 'knowledge' ? m.extract : kind === 'tool' ? !m.chat : kind === 'chat' ? m.chat : true,
    )
    if (!valid.length) {
      notes.push(kinds[kind] + ' 缺少兼容模型，建议单独配置')
      continue
    }
    chosen.push(s)
    models = valid
  }
  if (!chosen.length) throw Error(notes.join('。') || ui('没有与需求匹配的技能'))
  const first = chosen[0]
  d.name = title(q, roles[first.kind].title)
  d.code = 'staff_' + key().slice(0, 10)
  d.persona = roles[first.kind].title
  d.goal = compact(q, 240)
  d.greeting = compact('请告诉我需要处理的范围。我会' + roles[first.kind].duty + '。', 240)
  d.skillId = first.id
  d.extraSkills = chosen.slice(1).map((x) => x.id)
  d.modelId = (models.find((m) => !m.chat) || models.find((m) => m.id === o.defaults.modelId) || models[0]).id
  d.requiresReview = chosen.some((x) => x.kind === 'tool') || /人工审批|需审批|先审核/.test(q)
  if (chosen.some((x) => x.kind === 'data')) {
    const matches = sources.filter((x) => q.includes(x.name))
    d.sourceId = matches.length === 1 ? matches[0].id : null
    if (!d.sourceId) notes.push('未唯一指定数据源，问数时由本人选择')
  }
  if (chosen.some((x) => x.kind === 'chat'))
    d.instruction = roles.chat.duty + '。限定在以下职责范围内：' + d.goal
  if (chosen.some((x) => x.kind === 'knowledge')) {
    if (/weknora/i.test(q) && o.remoteKnowledge) d.bindings.knowledge = 'remote'
    else {
      d.bindings.knowledge = 'local'
      if (/weknora/i.test(q)) notes.push('WeKnora 未登记，草稿仅使用平台知识库')
    }
  } else d.bindings.knowledge = 'off'
  return { draft: d, info: [chosen.map((x) => x.name).join('、'), ...notes].join(' · ') }
}

export function draftTeam(q: string, roster: EmployeeView[], assigned: number[]) {
  const members: Member[] = [],
    notes: string[] = []
  const pool = roster
    .filter((x) => x.active && !assigned.includes(x.id))
    .flatMap((e) => e.skills.filter((s) => s.available).map((s) => ({ e, s })))
  const needed = Array.from(
    new Set([
      ...pool.filter((x) => q.includes(x.s.skill) || q.includes(x.e.name)).map((x) => x.s.kind),
      ...intents(q),
    ]),
  )
  function take(kind: Kind) {
    const ranked = pool.filter((x) => x.s.kind === kind && !members.some((m) => m.agentId === x.e.id))
    function score(x: (typeof ranked)[number]) {
      return (
        (q.includes(x.e.name) ? 100 : 0) +
        (q.includes(x.s.skill) ? 30 : 0) +
        (x.e.skillId === x.s.skillId ? 10 : 0) -
        x.e.skills.length
      )
    }
    const best = ranked.sort((a, b) => score(b) - score(a))[0]
    if (!best) return false
    members.push({
      agentId: best.e.id,
      skillId: best.s.skillId,
      name: best.e.name,
      duty: compact(roles[kind].duty + ' · ' + q, 120),
      kind,
    })
    return true
  }
  for (const kind of needed) {
    if (!take(kind)) notes.push('缺少可用的' + kinds[kind] + '成员')
  }
  for (const k of ['data', 'knowledge', 'chat', 'data', 'knowledge', 'chat'] as Kind[]) {
    if (members.length < 2) take(k)
  }
  if (members.length < 2) throw Error(ui('需要两位未加入其他团队的可用员工，请先补充编制'))
  const lead = members.find((m) => m.kind === 'chat') || members[0]
  const draft: TeamConfig = {
    name: title(q, compact(q.split(/[，。；、]/)[0], 16) + '协作组'),
    note: compact(q, 240),
    enabled: true,
    leadId: lead.agentId,
    coordinator: lead.kind === 'chat',
    members,
  }
  return { draft, info: [members.map((x) => x.name + ' · ' + kinds[x.kind]).join('，'), ...notes].join('。') }
}
