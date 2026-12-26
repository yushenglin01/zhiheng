<script setup lang="ts">
import { computed, ref } from 'vue'
import { Sparkles } from '@lucide/vue'
import { bi, type Selection, type Understanding } from '../bi'
import type { Detail, Spec } from '../types'
import { message } from '../api'
import { formula } from '../model'
import { ui } from '../i18n'
import BIModelPicker from './BIModelPicker.vue'
import Modal from './Modal.vue'
const props = defineProps<{ detail: Detail; dirty: boolean }>()
const emit = defineEmits<{ close: []; apply: [spec: Spec] }>()
const hint = ref(''),
  includeComments = ref(false),
  model = ref<Selection>()
const proposal = ref<Understanding>()
const draft = computed(() => proposal.value?.proposal.spec)
const busy = ref(false),
  error = ref('')
const col = (key: string) => props.detail.columns.find((c) => c.key === key)?.name
async function understand() {
  if (!model.value || busy.value) return
  error.value = ''
  busy.value = true
  try {
    proposal.value = await bi.understand(props.detail.source, model.value, hint.value, includeComments.value)
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="ui('用 AI 理解数据')" wide @close="!busy && emit('close')">
    <form v-show="!proposal" id="understand-source" class="stack" @submit.prevent="understand">
      <div class="spread wrap">
        <h3 class="break">{{ detail.source.name }}</h3>
        <span class="tag">
          {{ ui('{0} 行 · {1} 列', detail.rowCount.toLocaleString(), detail.columns.length) }}
        </span>
      </div>
      <label>
        {{ ui('补充业务背景（可选）') }}
        <input
          v-model.trim="hint"
          maxlength="500"
          :disabled="busy"
          :placeholder="ui('例如，金额以分存储，收入按支付成功日统计，需同时展示扣退款净额')"
        />
      </label>
      <label v-if="detail.source.kind !== 'csv'" class="check">
        <input v-model="includeComments" type="checkbox" :disabled="busy" />
        {{ ui('允许模型读取已选字段的数据库注释') }}
      </label>
      <small>
        {{
          ui(
            '模型会收到数据源名称、字段名和类型、主键或索引标记、汇总统计、常用状态值和补充说明。明细行与连接凭据保留在本地。',
          )
        }}
      </small>
      <BIModelPicker v-model="model" :disabled="busy" />
      <div v-if="busy" class="alert" role="status">{{ ui('正在分析字段、行粒度和候选指标…') }}</div>
    </form>
    <div v-if="proposal && draft" class="stack">
      <div class="spread wrap">
        <h3>{{ draft.business?.topic }}</h3>
        <span class="tag">{{ proposal.model }}</span>
      </div>
      <div class="stack tight">
        <div>{{ ui('行粒度') }} · {{ draft.business?.grain }}</div>
        <div>{{ ui('时间口径') }} · {{ draft.business?.calendar }}</div>
        <small>
          {{ ui('日期字段') }} {{ col(draft.dateField) }} · {{ ui('部门字段') }} {{ col(draft.deptField) }} ·
          {{ ui('唯一键') }} {{ draft.business?.uniqueBy?.map(col).join(' + ') || ui('待确认') }}
        </small>
      </div>
      <div v-if="proposal.proposal.warnings?.length" class="alert">
        <b>{{ ui('请核实以下假设') }}</b>
        <div v-for="(w, i) in proposal.proposal.warnings" :key="i">{{ w }}</div>
      </div>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('业务指标') }}</th>
              <th>{{ ui('计算规则') }}</th>
              <th>{{ ui('别名') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="m in draft.metrics" :key="m.key">
              <td class="wrap-cell">
                <b>{{ m.name }}</b>
                {{ m.unit }}
              </td>
              <td class="wrap-cell">
                {{ formula(m, detail.columns) }}
                <br />
                <small>{{ m.note }}</small>
              </td>
              <td class="wrap-cell">{{ m.aliases || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="row wrap">
        <b>{{ ui('分组与筛选维度') }}</b>
        <span v-for="d in draft.dimensions" :key="d.key" class="tag">{{ col(d.key) }} → {{ d.name }}</span>
      </div>
      <details>
        <summary>{{ ui('查看字段统计') }}</summary>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('原始字段') }}</th>
                <th>{{ ui('缺失行') }}</th>
                <th>{{ ui('不同值') }}</th>
                <th>{{ ui('日期范围或状态') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in proposal.proposal.profile.fields" :key="c.key">
                <td class="wrap-cell">
                  {{ c.name }} · {{ c.nativeType || c.type }}
                  <br />
                  <small>{{ c.comment }}</small>
                </td>
                <td>{{ c.empty }}</td>
                <td>{{ c.distinct }}{{ c.capped ? '+' : '' }}</td>
                <td class="wrap-cell">
                  {{ c.first ? c.first + ' – ' + c.last : c.states?.join(' / ') || '—' }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
      <small>
        {{ ui('应用后会替换编辑区的指标、维度和业务说明，所有候选项仅管理员可见。核对后再保存或发布。') }}
      </small>
      <div v-if="dirty" class="alert">{{ ui('当前有尚未保存的修改，应用后会覆盖这些修改。') }}</div>
    </div>
    <template #footer>
      <div v-if="error" role="alert" class="alert bad">{{ error }}</div>
      <button :disabled="busy" @click="proposal ? (proposal = undefined) : emit('close')">
        {{ proposal ? ui('上一步') : ui('取消') }}
      </button>
      <button v-if="draft" class="primary" @click="emit('apply', draft)">{{ ui('应用到草稿') }}</button>
      <button v-else class="primary" form="understand-source" :disabled="!model || busy">
        <Sparkles />
        {{ ui('分析并建议口径') }}
      </button>
    </template>
  </Modal>
</template>
<style scoped>
summary {
  cursor: pointer;
  color: var(--brand);
  font-size: 14px;
}
</style>
