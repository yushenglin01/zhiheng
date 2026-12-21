<script setup lang="ts">
import { ui } from '../../i18n'

import type { Budget } from '../../goals'
const b = defineModel<Budget>({ required: true })
</script>
<template>
  <div class="stack tight">
    <div class="grid">
      <label>
        {{ ui('任务轮次上限') }}
        <input v-model.number="b.turns" type="number" min="0" max="240" />
      </label>
      <label>
        {{ ui('模型调用上限') }}
        <input v-model.number="b.calls" type="number" min="0" max="500" />
      </label>
      <label>
        {{ ui('步骤间隔（秒）') }}
        <input v-model.number="b.cooldown" type="number" min="0" max="86400" />
      </label>
      <label>
        {{ ui('文本自动修订次数') }}
        <input v-model.number="b.repairs" type="number" min="0" max="3" />
      </label>
    </div>
    <small>
      {{
        ui(
          '轮次或调用上限为 0 时沿用平台限额。文本产物明确不合格时可自动修订，最多 3 次。工具和不确定的外部调用不会自动重试。',
        )
      }}
    </small>
  </div>
</template>
