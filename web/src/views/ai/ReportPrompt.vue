<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, computed } from 'vue'
import Modal from '../../components/Modal.vue'
import { useWorkspace } from '../../stores/workspace'
import { message } from '../../api'
import { cadence, type Definition } from '../../workflow'
import type { EmployeeView } from '../../ai'
import { reportDraft } from '../../reportDraft'
const props = defineProps<{ staff: EmployeeView[] }>()
const emit = defineEmits<{ close: []; use: [d: Definition] }>()
const ws = useWorkspace()
const sources = computed(() =>
  ws.live.filter((src) =>
    props.staff.some((a) => a.skills.some((s) => s.kind === 'data' && s.sources.includes(src.id))),
  ),
)
const sourceID = ref(sources.value[0]?.id)
const source = computed(() => sources.value.find((s) => s.id === sourceID.value))
const prompt = ref('')
const proposal = computed(() => {
  if (!source.value || !prompt.value.trim()) return {}
  try {
    const value = reportDraft(prompt.value, source.value, props.staff)
    if (value.schedule && !ws.can('ai:flow:schedule')) throw Error(ui('当前角色没有定时执行权限。'))
    if (value.nodes.some((n) => n.kind === 'delivery') && !ws.can('ai:flow:send'))
      throw Error(ui('当前角色没有投递权限。'))
    return { value }
  } catch (e) {
    return { error: message(e) }
  }
})
</script>
<template>
  <Modal :title="ui('一句话生成报表流程')" @close="emit('close')">
    <div class="stack">
      <p>
        {{
          ui(
            '根据已授权的指标、维度和员工在本机生成。只提取周期、指标、分组、口径和审批投递意图。其他筛选条件请在编排中确认。',
          )
        }}
      </p>
      <template v-if="source">
        <label>
          {{ ui('已发布数据源') }}
          <select v-model="sourceID">
            <option v-for="s in sources" :value="s.id" :key="s.id">{{ s.name }}</option>
          </select>
        </label>
        <label>
          {{ ui('报表需求') }}
          <textarea
            v-model="prompt"
            rows="3"
            maxlength="320"
            :placeholder="ui('每周一上午九点按渠道汇总上周投放消耗，附口径并审批')"
          ></textarea>
        </label>
        <div class="actions">
          <button
            v-for="m in source.spec.metrics"
            :key="m.key"
            :disabled="(prompt + m.name).length > 320"
            @click="prompt += m.name"
          >
            {{ m.name }}
          </button>
        </div>
        <div role="status" aria-live="polite" class="draft-result">
          <p v-if="proposal.error">{{ proposal.error }}</p>
          <template v-else-if="proposal.value">
            <b>{{ proposal.value.name }} · {{ cadence(proposal.value.schedule) }}</b>
            <div v-for="n in proposal.value.nodes" :key="n.key">{{ n.question || n.name }}</div>
            <small v-if="proposal.value.nodes.some((n) => n.kind === 'delivery')">
              {{ ui('请在编排中从已授权名单选择收件人。') }}
            </small>
          </template>
          <span v-else>{{ ui('输入需求后在此核对草稿。定时任务默认北京时间 08:30。') }}</span>
        </div>
      </template>
      <p v-else>{{ ui('暂无能用于报表的员工和数据源。请检查问数权限及员工绑定。') }}</p>
    </div>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button
        :disabled="!proposal.value"
        class="primary"
        @click="proposal.value && emit('use', proposal.value)"
      >
        {{ ui('带入编排') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
.draft-result {
  padding: 14px 16px;
  border-radius: 10px;
  line-height: 1.9;
  background: var(--faint);
  overflow-wrap: anywhere;
}
.draft-result b {
  color: var(--active);
}
</style>
