<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { useRoute } from 'vue-router'
import { onMounted, ref } from 'vue'
import { Search, ChevronRight, ChevronLeft, RefreshCw } from '@lucide/vue'
import type { Audit } from '../types'
import { api, message } from '../api'
import { dateTime } from '../utils'
import Empty from '../components/Empty.vue'
import ChangeDetail from '../components/ChangeDetail.vue'
import { computed } from 'vue'
const selected = ref<Audit>()
const route = useRoute()
const loginLog = computed(() => route.name === 'logins')
const resultFilter = ref('')
const action: Record<string, string> = uiLabels({
  'ai.template.save': '保存员工模板',
  'ai.template.delete': '删除员工模板',
  'ai.run.stop': '管理员终止运行',
  'ai.skill.export': '导出技能包',
  'ai.model.save': '保存模型',
  'ai.model.delete': '删除模型',
  'ai.model.test': '测试模型',
  'ai.agent.save': '保存数字员工',
  'ai.agent.delete': '删除数字员工',
  'ai.skill.save': '保存技能',
  'ai.skill.delete': '删除技能',
  'ai.tool.save': '登记工具',
  'ai.tool.delete': '删除工具',
  'ai.tool.test': '校验工具',
  'ai.run.submit': '发起运行',
  'ai.run.finish': '运行结束',
  'ai.run.cancel': '取消运行',
  'ai.run.read': '读取运行结果',
  'ai.review.approve': '批准执行',
  'ai.review.reject': '驳回请求',
  'document.preview': '预览 Word 文档',
  'knowledge.brief.save': '保存知识专题',
  'knowledge.brief.read': '阅读知识专题',
  'knowledge.brief.refresh': '更新专题引用',
  'knowledge.brief.delete': '删除知识专题',
  'ai.memory.save': '保存个人记忆',
  'ai.memory.delete': '删除个人记忆',
  'ai.flow.save': '保存工作流',
  'ai.flow.delete': '删除工作流草稿',
  'ai.flow.publish': '发布工作流',
  'ai.flow.pause': '停用工作流',
  'ai.flow.rotate': '签发工作流触发令牌',
  'ai.flow.revoke': '撤销工作流触发令牌',
  'ai.flow.start': '发起工作流',
  'ai.flow.finish': '工作流结束',
  'ai.flow.read': '读取工作流结果',
  'ai.flow.export': '导出工作流报告',
  'ai.flow.preview': '查看待审批流程',
  'ai.flow.approve': '批准工作流',
  'ai.flow.reject': '驳回工作流',
  'ai.flow.cancel': '取消工作流',
  'ai.flow.schedule': '定时触发工作流',
  'policy.check': '试算数据权限',
  'role.grant': '角色授权',
  'role.create': '新建角色',
  'role.delete': '删除角色',
  'role.update': '编辑角色',
  'department.save': '保存部门',
  'department.delete': '删除部门',
  'position.save': '保存岗位',
  'position.delete': '删除岗位',
  'menu.save': '配置菜单',
  'menu.delete': '删除目录',
  'site.update': '修改系统配置',
  'user.archive': '归档或恢复用户',
  'session.revoke': '强制下线',
  login: '登录',
  'workspace.retire': '删除空间',
  'workspace.recover': '恢复空间',
  'setup.initialize': '首次初始化',
  'setup.finish': '关闭初始化提醒',
  'setup.probe': '初始化模型探测',
  'feature.rollout': '调整功能灰度',
  'telemetry.probe': '追踪连接测试',
  'telemetry.policy': '追踪采样策略',
  'sso.link': '绑定企业身份',
  'sso.unlink': '解除企业身份',
  'sso.login': '企业登录',
  'connection.create': '登记连接',
  'connection.rotate': '轮换凭据',
  'connection.enable': '启用连接',
  'connection.disable': '停用连接',
  'connection.check': '检查连接',
  'card.add': '添加看板卡片',
  'card.remove': '移除看板卡片',
  'card.top': '置顶看板卡片',
  pivot: '透视查询',
  'pivot.export': '导出透视表',
  'task.query': '复核查询',
  'task.publish': '归档复核文档',
  logout: '退出登录',
  password: '修改密码',
  'user.update': '更新成员',
  'user.create': '创建成员',
  query: '查询',
  ask: '问数',
  export: '导出',
  'source.create': '接入数据源',
  'source.replace': '替换快照',
  'source.preview': '预览数据源',
  'source.draft': '保存草稿',
  'source.publish': '提交发布',
  'source.rollback': '回退口径',
  'source.refresh': '刷新快照',
  'source.auto': '定期刷新',
  'source.schedule': '设置周期',
  'release.publish': '发布指标',
  'release.rollback': '执行回退',
  'release.refresh': '发布快照',
  'knowledge.search': '检索知识',
  'document.save': '保存文档',
  'document.delete': '删除文档',
  'task.create': '创建任务',
  'task.submit': '提交成果',
  'task.approve': '验收',
  'task.return': '退回',
  'task.cancel': '取消任务',
  'report.run': '运行报表',
  'report.delivery': '分发报表',
  'report.save': '保存报表',
  'delivery.read': '读取报表',
  'delivery.retry': '重试分发',
  'demo.initialize': '初始化演示',
  'chat.delete': '删除会话',
})
const outcome: Record<string, string> = uiLabels({
  success: '成功',
  denied: '拒绝',
  failed: '失败',
  queued: '重试中',
  ready: '已生效',
  done: '已送达',
})
const list = ref<Audit[]>([]),
  busy = ref(false),
  error = ref(''),
  q = ref(''),
  applied = ref(''),
  page = ref(1),
  total = ref(0)
let token = 0
async function load(n = 1, search = q.value) {
  const t = ++token
  busy.value = true
  error.value = ''
  try {
    const key = Object.keys(action).find((k) => action[k] === search) || search
    const res = await api<{ items: Audit[]; total: number }>(
      (loginLog.value ? '/system/logins' : '/events') +
        '?page=' +
        n +
        '&outcome=' +
        resultFilter.value +
        '&q=' +
        encodeURIComponent(key),
    )
    if (t === token) {
      page.value = n
      total.value = res.total
      list.value = res.items
      applied.value = search
    }
  } catch (e) {
    if (t === token) error.value = message(e)
  } finally {
    if (t === token) busy.value = false
  }
}
onMounted(() => load())
</script>
<template>
  <div class="page">
    <div class="title-row">
      <div>
        <h1>{{ loginLog ? ui('登录日志') : ui('审计日志') }}</h1>
        <p>
          {{
            ui(
              '{0}时间均为北京时间。',
              loginLog ? ui('查看登录、退出及登录失败记录。') : ui('追踪权限、发布、取数和分发操作。'),
            )
          }}
        </p>
      </div>
      <button :disabled="busy" @click="load()">
        <RefreshCw :class="{ spin: busy }" />
        {{ ui('刷新') }}
      </button>
    </div>
    <ChangeDetail v-if="selected" :event="selected" @close="selected = undefined" />
    <section class="panel">
      <form class="panel-head" @submit.prevent="load()">
        <h2>
          {{ ui('操作记录') }}
          <small>{{ ui('共 {0} 条', total) }}</small>
        </h2>
        <div class="row">
          <select v-model="resultFilter" :aria-label="ui('结果筛选')" @change="load()">
            <option value="">{{ ui('全部结果') }}</option>
            <option value="success">{{ ui('成功') }}</option>
            <option value="denied">{{ ui('拒绝') }}</option>
            <option v-if="!loginLog" value="failed">{{ ui('失败') }}</option>
          </select>
          <label class="input-icon grow">
            <Search />
            <input
              v-model.trim="q"
              :aria-label="ui('搜索审计日志')"
              maxlength="48"
              :placeholder="ui('操作、成员、对象或请求编号')"
            />
          </label>
          <button class="primary" :disabled="busy">{{ ui('搜索') }}</button>
        </div>
      </form>
      <Empty v-if="busy || error || !list.length" :text="ui('没有匹配的记录')" :busy="busy" :error="error" />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('时间') }}</th>
              <th>{{ ui('操作者') }}</th>
              <th>{{ ui('操作') }}</th>
              <th>{{ ui('操作对象') }}</th>
              <th>{{ ui('结果') }}</th>
              <th>{{ ui('请求编号') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="v in list" :key="v.id">
              <td>{{ dateTime(v.createdAt) }}</td>
              <td>{{ v.actorName || ui('未登录') }}</td>
              <td>
                <span>{{ action[v.action] || v.action }}</span>
                <template v-if="action[v.action]">
                  <br />
                  <small>{{ v.action }}</small>
                </template>
              </td>
              <td class="wrap-cell">
                {{ v.target || '—' }}
                <div v-if="v.hasChange">
                  <button class="link" @click="selected = v">{{ ui('查看变更') }}</button>
                </div>
              </td>
              <td>
                <span
                  :class="[
                    'tag',
                    ['success', 'done', 'ready'].includes(v.outcome)
                      ? 'positive'
                      : v.outcome === 'queued'
                        ? 'warn'
                        : 'negative',
                  ]"
                >
                  {{ outcome[v.outcome] || v.outcome }}
                </span>
              </td>
              <td>
                <code>{{ v.requestId }}</code>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="panel-head">
        <small>{{ ui('每页 40 条') }}</small>
        <div class="row">
          <button
            class="icon"
            :aria-label="ui('上一页')"
            :disabled="page === 1 || busy"
            @click="load(page - 1, applied)"
          >
            <ChevronLeft />
          </button>
          {{ page }} / {{ Math.max(1, Math.ceil(total / 40)) }}
          <button
            class="icon"
            :aria-label="ui('下一页')"
            :disabled="page * 40 >= total || busy"
            @click="load(page + 1, applied)"
          >
            <ChevronRight />
          </button>
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
form .row {
  width: min(100%, 525px);
  display: grid;
  grid-template-columns: 116px minmax(100px, 1fr) auto;
}
@media (max-width: 600px) {
  form .row {
    grid-template-columns: minmax(0, 1fr) auto;
    width: 100%;
  }
  form select {
    grid-column: 1/-1;
  }
  form .row label {
    width: 100%;
    min-width: 0;
  }
  form .row label input {
    padding-right: 6px;
  }
}
code {
  font-size: 12px;
  color: var(--muted);
  user-select: all;
}
</style>
