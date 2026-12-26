<script setup lang="ts">
import { BellRing, RefreshCw } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { message } from '../api'
import { ui } from '../i18n'
import { useWorkspace } from '../stores/workspace'
import { insights, needsAttention, type Monitor } from '../insights'
import MonitorRule from './MonitorRule.vue'
const ws = useWorkspace()
const items = ref<Monitor[]>([])
const count = computed(() => items.value.filter(needsAttention).length)
const only = ref(false)
const visible = computed(() => (only.value ? items.value.filter(needsAttention) : items.value))
const error = ref('')
const busy = ref(false)
let timer: number | undefined,
  epoch = 0
async function load() {
  const id = ++epoch
  busy.value = true
  try {
    const rows = await insights.list()
    if (id !== epoch) return
    error.value = ''
    items.value = rows.sort((a, b) => Number(needsAttention(b)) - Number(needsAttention(a)))
    ws.setAttention(count.value)
    if (!count.value) only.value = false
  } catch (e) {
    if (id === epoch) {
      items.value = []
      error.value = message(e)
    }
  } finally {
    if (id === epoch) busy.value = false
  }
}
onMounted(() => {
  void load()
  timer = window.setInterval(() => {
    if (!busy.value && !document.hidden) void load()
  }, 30000)
})
onBeforeUnmount(() => {
  epoch++
  window.clearInterval(timer)
})
</script>
<template>
  <section v-if="items.length || error" class="panel pad stack">
    <div class="spread wrap">
      <h2 class="row">
        <BellRing />
        {{ ui('经营巡检') }}
        <span v-if="count" class="tag negative">{{ ui('{0} 条待关注', count) }}</span>
      </h2>
      <div class="actions">
        <label v-if="count" class="check">
          <input v-model="only" type="checkbox" />
          {{ ui('只看待关注') }}
        </label>
        <button class="icon" :aria-label="ui('刷新巡检')" @click="load">
          <RefreshCw :class="{ spin: busy }" />
        </button>
      </div>
    </div>
    <div v-if="error" class="alert bad" role="alert">{{ error }}</div>
    <MonitorRule
      v-for="(rule, index) in visible"
      :key="rule.id"
      :rule="rule"
      :auto-brief="index < 3 && needsAttention(rule)"
      @changed="load"
    />
  </section>
</template>
