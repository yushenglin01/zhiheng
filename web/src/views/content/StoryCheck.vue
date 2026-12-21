<script setup lang="ts">
import { ui } from '../../i18n'

import { ShieldAlert, CircleCheck, Info } from '@lucide/vue'
import type { Report } from '../../content'
defineProps<{ report: Report }>()
</script>
<template>
  <div class="stack tight" aria-live="polite">
    <b v-if="!report.blocks.length" class="row ok">
      <CircleCheck />
      {{ ui('通过基础检查') }}
    </b>
    <div v-for="(v, i) in report.blocks" :key="i" class="row error">
      <ShieldAlert />
      {{ v }}
    </div>
    <div v-for="v in report.warnings" :key="v" class="row note">
      <Info />
      {{ v }}
    </div>
    <b>{{ ui('文风 {0} / 100', report.score) }}</b>
    <small v-for="s in report.signals" :key="s.code">
      {{ ui('{0} · {1} 处，扣 {2} 分', s.advice, s.count, s.penalty) }}
    </small>
    <small>
      {{
        ui(
          '{0} 字 · {1} 段 · 重复 {2} · 套话 {3}',
          report.characters,
          report.paragraphs,
          report.repeated,
          report.fillers,
        )
      }}
    </small>
  </div>
</template>
<style scoped>
.ok {
  color: var(--green-ink, #187957);
}
.error {
  color: var(--red-ink, #b93741);
}
.note {
  color: var(--amber-ink, #7b5724);
}
.row {
  font-size: 13px;
  line-height: 1.6;
}
.row svg {
  flex-shrink: 0;
}
</style>
