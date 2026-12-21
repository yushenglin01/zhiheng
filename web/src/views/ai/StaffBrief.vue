<script setup lang="ts">
import { ui } from '../../i18n'

import { ref } from 'vue'
import { Sparkles } from '@lucide/vue'
defineProps<{ team?: boolean; info: string }>()
const emit = defineEmits<{ draft: [text: string] }>()
const request = ref('')
function make() {
  if (request.value.trim()) emit('draft', request.value.trim())
}
</script>
<template>
  <div class="brief stack tight">
    <label>
      {{ team ? ui('一句话组建团队') : ui('一句话创建员工') }}
      <input
        maxlength="240"
        v-model="request"
        @keydown.enter.prevent="make"
        :placeholder="
          team
            ? ui('例：核对渠道消耗、查询制度口径并撰写业务简报')
            : ui('例：创建名为渠道分析师的员工，统计消耗并查阅指标口径')
        "
      />
    </label>
    <div class="spread wrap">
      <small>{{ ui('仅按当前可选资源填写草稿，核对并保存后生效。') }}</small>
      <button type="button" :disabled="!request.trim()" @click="make">
        <Sparkles />
        {{ team ? ui('建议分工') : ui('生成岗位草稿') }}
      </button>
    </div>
    <small v-if="info" role="status">{{ info }}</small>
  </div>
</template>
<style scoped>
.brief {
  border: 1px solid var(--line);
  background: var(--soft, var(--lavender, #f7f8ff));
  border-radius: 12px;
  padding: 14px;
}
.brief small {
  overflow-wrap: anywhere;
  line-height: 1.65;
}
</style>
