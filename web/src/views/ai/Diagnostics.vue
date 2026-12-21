<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { onMounted, ref } from 'vue'
import { api, message } from '../../api'
import { dateTime } from '../../utils'
import { useWorkspace } from '../../stores/workspace'
import Modal from '../../components/Modal.vue'
defineEmits<{ close: [] }>()
const ws = useWorkspace()
interface Check {
  id: number
  kind: 'model' | 'tool'
  service: string
  state: string
  detail: string
  elapsedMs: number
  checkedAt: string
  cause: string
  cooldown: number
}
const report = ref<{ items: Check[]; history: Check[] }>()
const busy = ref(false),
  error = ref(''),
  history = ref(false)
const states: Record<string, string> = uiLabels({
  ok: '已验证',
  reachable: '可达',
  unknown: '待检查',
  down: '不可用',
  error: '调用失败',
  missing: '未配置',
  cooldown: '冷却中',
})
const causes: Record<string, string> = uiLabels({
  startup: '启动',
  periodic: '定时',
  manual: '手动',
  configuration: '配置更新',
  inference: '调用测试',
})
async function inspect(run = false) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    report.value = await api('/ai/diagnostics', run ? {} : undefined)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => void inspect())
</script>
<template>
  <Modal :title="ui('服务诊断')" @close="$emit('close')">
    <div class="stack">
      <p>
        {{
          ui('模型只检查内网连通性。工具检查会读取接口声明，不执行工具。实际推理能力请在模型管理单独测试。')
        }}
      </p>
      <div class="actions">
        <button :class="{ primary: !history }" @click="history = false">{{ ui('当前状态') }}</button>
        <button :class="{ primary: history }" @click="history = true">{{ ui('最近记录') }}</button>
      </div>
      <p role="alert" class="alert" v-if="error">{{ error }}</p>
      <template v-if="report">
        <p v-if="history && !report.history.length">{{ ui('暂无检查记录。') }}</p>
        <div
          v-for="row in history ? report.history : report.items"
          :key="row.kind + '-' + row.service + '-' + row.id"
          class="check"
        >
          <div>
            <strong>{{ row.kind === 'model' ? ui('模型') : ui('工具') }} · {{ row.service }}</strong>
            <span class="tag" :class="{ alert: row.state === 'down' || row.state === 'error' }">
              {{ states[row.state] || row.state }} {{ row.cooldown > 0 ? row.cooldown + ui(' 秒') : '' }}
            </span>
          </div>
          <p>{{ row.detail }}</p>
          <div>
            <small v-if="row.id">
              {{ causes[row.cause] }} · {{ dateTime(row.checkedAt) }} · {{ row.elapsedMs }} ms
            </small>
            <RouterLink v-if="!history" :to="row.kind === 'model' ? '/models' : '/tools'">
              {{ row.kind === 'model' ? ui('模型管理') : ui('工具管理') }} →
            </RouterLink>
          </div>
        </div>
      </template>
    </div>
    <template #footer>
      <button :disabled="busy" @click="inspect()">{{ ui('刷新状态') }}</button>
      <button
        v-if="ws.can('ai:model:test') && ws.can('ai:tool:test')"
        class="primary"
        :disabled="busy"
        @click="inspect(true)"
      >
        {{ busy ? ui('检查中…') : ui('重新检查') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.check {
  border-bottom: 1px solid var(--line);
  padding: 0 0 14px;
  overflow-wrap: anywhere;
}
.check div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.check p {
  margin: 7px 0;
}
.check a {
  color: var(--active);
  font-size: 13px;
}
</style>
