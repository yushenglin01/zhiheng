<script setup lang="ts">
import { ui, uiLabels } from '../../i18n'

import { onMounted, ref } from 'vue'
import { api, message, success } from '../../api'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
const titles = uiLabels({ routing: '工具推荐', worker: '协作结果', goal: '目标验收' })
const hints = uiLabels({
  routing: '匹配词过短时改为手选工具',
  worker: '对重试或工具结果增加人工复核',
  goal: '对修订结果和 JSON 产物增加业务复核',
})
const labels: Record<string, string> = uiLabels({
  accepted: '自动通过',
  inspect: '人工复核',
  suggest: '推荐工具',
  choose: '手选工具',
  same: '一致',
  applied: '已启用',
  held: '已保留',
  low: '低于阈值',
  queued: '等待试算',
  shadow: '只观察',
  off: '关闭',
  active: '参与决策',
})
interface Policy {
  scenario: keyof typeof titles
  mode: 'off' | 'active' | 'shadow'
  threshold: number
  revision: number
}
interface Comparison extends Policy {
  id: number
  previous: string
  proposed: string
  effective: string
  confidence: number
  reason: string
  createdAt: string
}
defineEmits<{ close: [] }>()
const policies = ref<Policy[]>([]),
  events = ref<Comparison[]>([]),
  issue = ref(''),
  busy = ref(false)
const path = '/ai/runtime/decisions'
async function load(draft?: Policy) {
  if (busy.value) return
  busy.value = true
  issue.value = ''
  try {
    if (draft) {
      await api(
        path,
        { scenario: draft.scenario, mode: draft.mode, threshold: draft.threshold, revision: draft.revision },
        'PUT',
      )
      success(titles[draft.scenario] + ui('设置已保存'))
    }
    const d = await api<{ policies: Policy[]; events: Comparison[] }>(path)
    policies.value = d.policies
    events.value = d.events
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
</script>
<template>
  <Modal :title="ui('决策策略')" wide @close="$emit('close')">
    <div class="stack">
      <p>
        {{
          ui(
            '只观察时，后台试算并保留旧判断。参与决策后，仅对达到阈值的建议增加复核。授权、预算和必需的人工验收始终生效。',
          )
        }}
      </p>
      <div v-if="issue" class="alert bad" role="alert">{{ issue }}</div>
      <section v-for="p in policies" :key="p.scenario" class="spread wrap panel pad">
        <div>
          <b>{{ titles[p.scenario] }} · v{{ p.revision }}</b>
          <p>{{ hints[p.scenario] }}</p>
        </div>
        <div class="row wrap">
          <label>
            {{ ui('模式') }}
            <select v-model="p.mode">
              <option v-for="k in ['off', 'shadow', 'active']" :value="k" :key="k">{{ labels[k] }}</option>
            </select>
          </label>
          <label>
            {{ ui('阈值 %') }}
            <input type="number" min="50" max="100" v-model.number="p.threshold" />
          </label>
          <button :disabled="busy || p.threshold < 50 || p.threshold > 100" @click="load(p)">
            {{ ui('保存') }}
          </button>
        </div>
      </section>
      <div class="spread">
        <h3>{{ ui('最近试算与决策') }}</h3>
        <button :disabled="busy" @click="load()">{{ ui('刷新记录') }}</button>
      </div>
      <small>{{ ui('只保留场景、决策和规则置信度，保留 30 天。阈值针对规则分数。') }}</small>
      <div class="table-wrap" v-if="events.length">
        <table>
          <thead>
            <tr>
              <th>{{ ui('时间') }}</th>
              <th>{{ ui('场景') }}</th>
              <th>{{ ui('原判断') }}</th>
              <th>{{ ui('建议') }}</th>
              <th>{{ ui('置信度') }}</th>
              <th>{{ ui('实际采用') }}</th>
              <th>{{ ui('依据') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="x in events" :key="x.id">
              <td>{{ dateTime(x.createdAt) }}</td>
              <td>{{ titles[x.scenario] }} · v{{ x.revision }}</td>
              <td>{{ labels[x.previous] }}</td>
              <td>{{ labels[x.proposed] || '—' }}</td>
              <td>{{ x.confidence || '—' }}%</td>
              <td>{{ labels[x.effective] }}</td>
              <td>{{ labels[x.reason] }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else>{{ ui('暂无试算记录') }}</p>
    </div>
  </Modal>
</template>
<style scoped>
input {
  max-width: 82px;
}
.table-wrap {
  overflow: auto;
  max-height: 340px;
}
</style>
