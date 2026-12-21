<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { imageURL, lines, themes, type Story, type Material, type Graphic } from '../../content'
const props = defineProps<{ spec: Story; images: Graphic[]; sources: Material[] }>()
const body = computed(() => lines(props.spec.body)),
  index = ref(0)
const colour = computed(() => themes[props.spec.theme])
const palette = computed(() => ({ '--accent': colour.value.ink, '--pale': colour.value.tint }))
watch(
  () => body.value.length,
  (len) => {
    index.value = Math.min(index.value, len)
  },
)
function image(n: number) {
  const v = props.spec.images.find((i) => i.after === n)
  const data = v && props.images.find((i) => i.id === v.id)
  return data && v ? { url: imageURL(data), alt: v.alt } : undefined
}
</script>
<template>
  <article class="preview" :class="spec.layout" :style="palette">
    <template v-if="spec.layout === 'cards'">
      <div class="card" :class="{ opening: !index }">
        <div class="spread">
          <b>{{ spec.tags[0] || ui('知衡内刊') }}</b>
          <span>{{ index + 1 }} / {{ body.length + 1 }}</span>
        </div>
        <h1 v-if="!index">{{ spec.title || ui('稿件标题') }}</h1>
        <img v-if="image(index)" :src="image(index)?.url" :alt="image(index)?.alt" />
        <p v-if="!index">{{ spec.summary }}</p>
        <div v-else class="copy">{{ body[index - 1]?.replace(/^## /, '') }}</div>
        <i></i>
      </div>
      <div class="row flip">
        <button class="icon" :aria-label="ui('上一张卡片')" :disabled="!index" @click="index--">
          <ChevronLeft />
        </button>
        <span>{{ ui('{0} · 共 {1} 张', index ? ui('正文 ') + index : ui('封面'), body.length + 1) }}</span>
        <button class="icon" :aria-label="ui('下一张卡片')" :disabled="index >= body.length" @click="index++">
          <ChevronRight />
        </button>
      </div>
    </template>
    <template v-else>
      <header>
        <span v-if="spec.tags[0]">{{ spec.tags[0] }}</span>
        <h1>{{ spec.title || ui('稿件标题') }}</h1>
        <p v-if="spec.summary">{{ spec.summary }}</p>
      </header>
      <figure v-if="image(0)">
        <img :src="image(0)?.url" :alt="image(0)?.alt" />
        <figcaption>{{ image(0)?.alt }}</figcaption>
      </figure>
      <p class="hint" v-if="!body.length">{{ ui('正文将在这里实时排版。') }}</p>
      <template v-for="(p, i) in body" :key="i">
        <h2 v-if="p.startsWith('## ')">{{ p.slice(3) }}</h2>
        <p v-else>{{ p }}</p>
        <figure v-if="image(i + 1)">
          <img :src="image(i + 1)?.url" :alt="image(i + 1)?.alt" />
          <figcaption>{{ image(i + 1)?.alt }}</figcaption>
        </figure>
      </template>
    </template>
    <footer class="stack tight" v-if="spec.tags.length || sources.length">
      <div v-if="spec.tags.length" class="row wrap">
        <span v-for="t in spec.tags" :key="t">#{{ t }}</span>
      </div>
      <small v-if="sources.length">{{ ui('参考资料') }}</small>
      <small v-for="s in sources" :key="s.id">《{{ s.title }}》 · v{{ s.revision }}</small>
    </footer>
  </article>
</template>
<style scoped>
.preview {
  word-break: normal;
  overflow-wrap: anywhere;
  color: var(--blue-ink, #1b263c);
  max-width: 710px;
  margin: auto;
  font-size: 16px;
  width: 100%;
}
.preview h1 {
  font-size: clamp(22px, 2.2vw, 30px);
  line-height: 1.42;
  margin: 10px 0;
  letter-spacing: 0;
}
.preview p {
  line-height: 1.9;
  margin: 18px 0;
  white-space: pre-wrap;
}
.preview header {
  padding: 6px 0 14px;
  border-bottom: 1px solid var(--line);
}
.preview header span,
.preview footer span {
  font-size: 13px;
  color: var(--accent);
  font-weight: 580;
}
.preview header p {
  color: var(--body-ink, #55627d);
  margin: 6px 0 0;
  font-size: 15px;
}
.preview h2 {
  color: var(--accent);
  font-size: 20px;
  margin: 28px 0 14px;
  line-height: 1.5;
}
.preview figure {
  margin: 22px 0;
  text-align: center;
}
.preview img {
  max-width: 100%;
  max-height: 440px;
  object-fit: contain;
  border-radius: 10px;
}
.preview figcaption {
  font-size: 13px;
  margin-top: 8px;
  color: var(--muted);
}
.bulletin header {
  background: var(--pale);
  border-top: 4px solid var(--accent);
  padding: 20px 22px;
  border-radius: 0 0 10px 10px;
}
.preview footer {
  border-top: 1px solid var(--line);
  padding-top: 15px;
  margin-top: 22px;
}
.hint {
  font-size: 14px;
  color: var(--muted);
}
.card {
  max-width: 408px;
  width: 100%;
  aspect-ratio: 3/4;
  display: flex;
  flex-direction: column;
  gap: 18px;
  padding: 8%;
  border: 1px solid var(--line);
  border-radius: 8px;
  box-shadow: var(--shadow);
  margin: auto;
}
.card.opening {
  background: var(--pale);
  border-color: transparent;
}
.card .spread,
.flip {
  font-size: 13px;
  color: var(--accent);
}
.card h1 {
  margin: auto 0 0;
}
.card p {
  margin: 0 0 auto;
  font-size: 15px;
}
.card .copy {
  margin: auto 0;
  font-size: 18px;
  line-height: 1.7;
}
.card img {
  max-height: 160px;
}
.card i {
  display: block;
  border-top: 2px solid var(--accent);
  margin-top: auto;
}
.flip {
  justify-content: center;
  margin-top: 16px;
}
</style>
