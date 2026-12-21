<script setup lang="ts">
import { ui, uiLabels } from '../i18n'

import { BookOpenText } from '@lucide/vue'
import { ref } from 'vue'
import SourcePage from './SourcePage.vue'
const selected = ref<Hit>()
const modes = uiLabels({ exact: '精确匹配', synonym: '同义词', vector: '向量相关' })
import type { Hit } from '../types'
defineProps<{ hits: Hit[]; warning?: string }>()
</script>
<template>
  <div class="stack">
    <div v-if="warning" class="alert" role="status">{{ warning }}。</div>
    <div v-if="!hits.length" class="empty">{{ ui('没有匹配的可见内容，请缩短关键词再试。') }}</div>
    <article v-for="(h, i) in hits" :key="i" class="stack tight panel pad">
      <div class="row wrap">
        <BookOpenText />
        <small>[{{ i + 1 }}]</small>
        <h3 class="break">{{ h.title }}</h3>
        <span class="tag">{{ h.source }} · {{ h.id }}{{ h.revision ? ' · v' + h.revision : '' }}</span>
      </div>
      <p class="break">{{ h.content }}</p>
      <div v-if="h.page && h.revision && h.source === '平台知识库'" class="row wrap">
        <small v-if="h.match">{{ modes[h.match] }}</small>
        <button class="link" @click="selected = h">
          {{ ui('核对原文 · 第 {0} 页 · 第 {1} 段起', h.page, h.paragraph) }}
        </button>
      </div>
    </article>
    <SourcePage
      v-if="selected?.page && selected.revision"
      :id="selected.id"
      :revision="selected.revision"
      :page="selected.page"
      :paragraph="selected.paragraph"
      :title="selected.title"
      @close="selected = undefined"
    />
  </div>
</template>
<style scoped>
p {
  line-height: 1.85;
  color: var(--body-ink, #444f70);
}
svg {
  color: var(--brand);
}
</style>
