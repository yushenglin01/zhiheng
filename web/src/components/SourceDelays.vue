<script setup lang="ts">
import type { SourceDelay } from '../dashboards'
import { ui } from '../i18n'
defineProps<{ items?: SourceDelay[] }>()
</script>
<template>
  <div v-if="items?.length" class="alert stack tight break" role="status">
    <div v-for="s in items" :key="s.name">
      <b>{{ ui('数据延迟') }}</b>
      · {{ ui('{0} 截至 {1}，业务日已结束 {2} 小时', s.name, s.to, s.hours) }}
      <strong v-if="s.blocked" class="bad">· {{ ui('暂停新派单') }}</strong>
    </div>
  </div>
</template>
