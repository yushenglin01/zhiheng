<script setup lang="ts">
import { ui } from '../i18n'

import { Database, ChevronDown } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
const ws = useWorkspace()
</script>
<template>
  <label v-if="ws.live.length" class="compact-select">
    <Database />
    <select v-model="ws.selected" :aria-label="ui('当前数据源')">
      <option v-for="s in ws.live" :key="s.id" :value="s.id">{{ s.name }}</option>
    </select>
    <ChevronDown />
  </label>
</template>
