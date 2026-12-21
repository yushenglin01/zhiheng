<script setup lang="ts">
import { ui } from '../i18n'

import { computed } from 'vue'
import type { Metric, Result } from '../types'
import { fmt } from '../utils'
const p = withDefaults(defineProps<{ data: Result; metric: Metric; limit?: number }>(), { limit: 5 })
const rank = computed(() => {
  const k = p.metric.key
  const list = p.data.rows
    .filter((r) => r[k] != null)
    .sort((a, b) => Number(b[k]) - Number(a[k]))
    .slice(0, p.limit)
  const max = Math.max(...list.map((v) => Math.abs(Number(v[k])))) || 1
  return list.map((r) => ({
    label: r[p.data.plan.group] ?? '未填写',
    value: fmt(r[k], p.metric),
    width: (Math.abs(Number(r[k])) / max) * 100,
    negative: Number(r[k]) < 0,
  }))
})
</script>
<template>
  <div class="rank">
    <div v-if="!rank.length" class="empty">{{ ui('该时段没有可对比的数据') }}</div>
    <div v-for="(v, i) in rank" :key="i" class="rank-row">
      <div class="index">{{ i + 1 }}</div>
      <div class="grow">
        <div class="spread">
          <span class="ellipsis" :title="String(v.label)">{{ v.label }}</span>
          <b>{{ v.value }}</b>
        </div>
        <div class="bar"><span :class="{ minus: v.negative }" :style="{ width: v.width + '%' }" /></div>
      </div>
    </div>
    <small v-if="data.limited">{{ ui('仅按已返回的 500 组排名') }}</small>
  </div>
</template>
<style scoped>
.rank {
  display: grid;
  gap: 17px;
  align-content: start;
  padding: 0 23px 22px;
}
.rank-row {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.index {
  display: grid;
  place-items: center;
  color: var(--quiet-ink, #737d98);
  font-family: system-ui;
  font-size: 11px;
  font-weight: 620;
  background: var(--wash, #f4f6fb);
  border-radius: 5px;
  width: 21px;
  height: 21px;
  flex: none;
}
.rank-row:nth-child(-n + 3) .index {
  color: var(--brand);
  background: var(--tint);
}
.bar {
  height: 6px;
  width: 100%;
  margin-top: 7px;
  border-radius: 6px;
  background: var(--lavender, #eff1fb);
  overflow: hidden;
}
.bar span {
  display: block;
  height: 100%;
  background: var(--accent-solid, var(--brand));
  border-radius: 6px;
}
.bar .minus {
  background: var(--coral);
}
.rank b {
  font-family: system-ui;
  font-weight: 560;
}
@media (max-width: 950px) {
  .rank {
    padding: 0 16px 17px;
  }
}
</style>
