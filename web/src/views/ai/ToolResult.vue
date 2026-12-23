<script setup lang="ts">
import { ui } from '../../i18n'

import { computed } from 'vue'
import { parseToolResult, parseActionResult } from '../../toolResults'
const props = defineProps<{ data: unknown }>()
const card = computed(() => parseToolResult(props.data))
const action = computed(() => parseActionResult(props.data))
const numbers = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 6 })
</script>
<template>
  <section class="tool-result stack tight">
    <template v-if="action?.kind === 'web_search'">
      <b>{{ ui('搜索来源') }}</b>
      <a
        v-for="(link, i) in action.sources"
        :key="i"
        :href="link.url"
        rel="noreferrer noopener"
        target="_blank"
      >
        {{ i + 1 }}. {{ link.host }} · {{ link.title }} ↗
      </a>
    </template>
    <template v-else-if="action?.kind === 'browser'">
      <span v-if="action.restored" class="tag">{{ ui('已复用登录会话') }}</span>
      <a
        v-if="!action.host.endsWith('.example')"
        :href="action.url"
        rel="noreferrer noopener"
        target="_blank"
      >
        {{ ui('查看原始页面') }} · {{ action.host }} ↗
      </a>
      <div v-if="action.trace.length" class="row wrap">
        <span v-for="(row, i) in action.trace" :key="i" class="step">
          {{ i + 1 }} · {{ row.action }}
          <code>{{ row.selector }}</code>
        </span>
      </div>
      <div class="receipt" v-if="action.upload">
        <b>{{ ui('已提交文件') }} · {{ action.upload.file }} · {{ action.upload.bytes }} B</b>
        <small>{{ action.upload.destination }}</small>
        <small>SHA-256 · {{ action.upload.sha256 }}</small>
      </div>
    </template>
    <small v-else-if="action?.kind === 'sandbox'">
      {{ action.label }} · {{ ui('退出码 0') }} · {{ action.duration }} ms
      <span v-if="action.project">· {{ action.project }}</span>
      <span v-if="action.script">· {{ action.script }}</span>
      <span v-if="action.packages">· {{ action.packages }}</span>
      <span class="hash" v-if="action.sourceHash">
        {{ ui('脚本摘要') }} · SHA-256 · {{ action.sourceHash }}
      </span>
    </small>
    <template v-else-if="card">
      <h3>{{ card.title }}</h3>
      <div v-if="card.type === 'table'" class="scroll">
        <table>
          <thead>
            <tr>
              <th v-for="(h, i) in card.columns" :key="i">{{ h }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(cells, i) in card.rows" :key="i">
              <td v-for="(v, j) in cells" :key="j">{{ v ?? '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="card.type === 'chart'" class="scroll">
        <div v-for="(bar, i) in card.bars" :key="i" class="bar">
          <span>{{ bar.name }}</span>
          <div class="rail">
            <i
              :class="{ negative: bar.value < 0 }"
              :style="{
                left: 100 * ((Math.min(0, bar.value) - card.min) / (card.max - card.min)) + '%',
                width: 100 * (Math.abs(bar.value) / (card.max - card.min)) + '%',
              }"
            />
          </div>
          <b>{{ numbers.format(bar.value) }}</b>
        </div>
      </div>
      <div v-else class="products scroll">
        <article v-for="(x, i) in card.items" :key="i" class="panel pad stack tight">
          <small v-if="x.sku">{{ x.sku }}</small>
          <b>{{ x.name }}</b>
          <p v-if="x.description">{{ x.description }}</p>
          <strong v-if="x.price !== undefined">{{ numbers.format(x.price) }} {{ x.unit }}</strong>
        </article>
      </div>
    </template>
    <details :open="!card && !action">
      <summary>{{ card || action ? ui('查看原始 JSON') : ui('结构化结果') }}</summary>
      <pre class="answer">{{ JSON.stringify(data, null, 2) }}</pre>
    </details>
  </section>
</template>
<style scoped>
.receipt {
  display: grid;
  gap: 4px;
  padding: 10px 12px;
  font-size: 13px;
  background: var(--tint);
  border-radius: 8px;
}
.hash {
  display: block;
  margin-top: 4px;
}
.step {
  padding: 5px 8px;
  border: 1px solid var(--line);
  border-radius: 6px;
  font-size: 12px;
  overflow-wrap: anywhere;
  min-width: 0;
}
.tool-result {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}
.scroll,
pre {
  max-width: 100%;
  overflow: auto;
  max-height: 380px;
}
.scroll table {
  min-width: 100%;
}
.scroll td {
  max-width: 360px;
  white-space: normal;
  vertical-align: top;
}
.bar {
  display: grid;
  grid-template-columns: 25% minmax(40px, 1fr) auto;
  align-items: center;
  gap: 12px;
  margin: 12px 0;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.rail {
  height: 10px;
  background: var(--line);
  position: relative;
  border-radius: 3px;
}
.rail i {
  position: absolute;
  background: var(--accent-solid, var(--brand));
  height: 100%;
  border-radius: 3px;
}
.rail i.negative {
  background: #ce6243;
}
.products {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 185px), 1fr));
  gap: 10px;
}
.products strong {
  color: var(--brand);
}
summary {
  font-size: 13px;
  color: var(--muted);
}
</style>
