<script setup lang="ts">
import { ui } from '../../i18n'

import { onMounted, ref } from 'vue'
import { api, confirmAction, message, success } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
defineEmits<{ close: [] }>()
type View = {
  available: boolean
  policy: { enabled: boolean; samplePercent: number; revision: number; checkedAt?: string; since?: string }
  stats: { sent: number; retry: number; failed: number; last?: string }
}
const root = '/ai/tracing'
const v = ref<View>(),
  busy = ref(false),
  error = ref(''),
  sample = ref(100),
  consent = ref(false)
async function action(what: 'read' | 'probe' | 'enable' | 'stop') {
  if (busy.value) return
  if (
    what === 'probe' &&
    !(await confirmAction(ui('向登记的内网采集端发送一条不含业务内容的合成事件。'), ui('确认测试')))
  )
    return
  if (what === 'enable' && !consent.value) return
  busy.value = true
  error.value = ''
  try {
    const revision = v.value?.policy.revision
    if (what === 'probe') {
      await api(root + '/test', { revision, confirm: true })
      success(ui('采集端已接收合成事件'))
    } else if (what !== 'read') {
      await api(
        root,
        {
          revision,
          enabled: what === 'enable',
          samplePercent: what === 'stop' ? v.value?.policy.samplePercent : sample.value,
          confirm: consent.value,
        },
        'PUT',
      )
      success(what === 'stop' ? ui('已停止上报') : ui('采样策略已生效'))
    }
    v.value = await api<View>(root)
    sample.value = v.value.policy.samplePercent
    consent.value = false
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => action('read'))
</script>
<template>
  <Modal :title="ui('内网追踪')" @close="$emit('close')">
    <div class="stack">
      <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
      <div class="spread">
        <b>Langfuse · OTLP / HTTP</b>
        <span class="tag" v-if="v" :class="{ positive: v.policy.enabled }">
          {{ v.policy.enabled ? ui('上报中') : v.available ? ui('未启用') : ui('未配置') }}
        </span>
      </div>
      <p>
        {{
          ui(
            '发送任务类型、结果状态、起止时间和匿名追踪标识。排除正文、提示词、错误原文、账号、部门、模型地址和业务数据。',
          )
        }}
      </p>
      <template v-if="v">
        <div v-if="!v.available" class="alert">
          {{ ui('请运维在服务配置中登记内网 Langfuse 项目。独立空间需额外授权。') }}
        </div>
        <template v-else>
          <div class="stats">
            <div v-for="(label, k) in { sent: '已接收', retry: '待重试', failed: '未送达' }" :key="k">
              <small>{{ ui(label) }}</small>
              <strong>{{ v.stats[k] }}</strong>
            </div>
          </div>
          <small>
            {{
              ui(
                '最近 24 小时 · {0}',
                v.stats.last ? ui('最近尝试 ') + dateTime(v.stats.last) : ui('暂无上报'),
              )
            }}
          </small>
          <div class="row wrap">
            <button @click="action('probe')" :disabled="busy">{{ ui('测试连接') }}</button>
            <small>
              {{
                v.policy.checkedAt
                  ? ui('上次通过 ') + dateTime(v.policy.checkedAt)
                  : ui('启用前请在 15 分钟内完成测试')
              }}
            </small>
          </div>
          <label>
            {{ ui('采样比例（%）') }}
            <input type="number" min="1" max="100" v-model.number="sample" :disabled="busy" />
          </label>
          <small>
            {{
              ui(
                '启用或修改采样比例后只采集新启动的任务。关闭后停止上报和重试，已接收的事件由内网采集端保留。',
              )
            }}
          </small>
          <label class="tick">
            <input v-model="consent" type="checkbox" />
            {{ ui('已核对目标项目、传输字段及保留策略') }}
          </label>
        </template>
      </template>
    </div>
    <template #footer>
      <button :disabled="busy" @click="action('read')">{{ ui('刷新统计') }}</button>
      <button v-if="v?.policy.enabled" :disabled="busy" @click="action('stop')">{{ ui('停止上报') }}</button>
      <button
        v-if="v?.available"
        class="primary"
        :disabled="
          busy || !consent || !v.policy.checkedAt || !Number.isInteger(sample) || sample < 1 || sample > 100
        "
        @click="action('enable')"
      >
        {{ v.policy.enabled ? ui('调整采样') : ui('启用上报') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.stats {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
}
.stats div {
  display: grid;
  gap: 5px;
  padding: 14px;
  background: var(--faint);
  border-radius: 12px;
}
.stats strong {
  font-size: 20px;
}
</style>
