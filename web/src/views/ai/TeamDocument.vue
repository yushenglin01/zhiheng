<script setup lang="ts">
import type { Answer } from '../../ai'
defineProps<{ answer: Answer }>()
// Vue escapes each string. In particular, model output must not create live
// links, injected HTML, image fetches or executable Markdown.
function fragments(line = '') {
  return line.split(/(\*\*[^*\n]+\*\*|`[^`\n]+`)/g).map((text, i) => {
    if (i % 2 === 0) return { text }
    if (text.startsWith('`')) return { code: true, text: text.slice(1, -1) }
    return { bold: true, text: text.slice(2, -2).replace(/`([^`\n]+)`/g, '$1') }
  })
}
</script>
<template>
  <article class="brief" v-if="answer.brief?.length">
    <template v-for="(block, i) in answer.brief" :key="i">
      <div v-if="block.kind === 'table' && block.rows?.length" class="grid-scroll" tabindex="0">
        <table>
          <thead>
            <tr>
              <th v-for="(value, col) in block.rows[0]" :key="col" scope="col">
                {{
                  fragments(value)
                    .map((part) => part.text)
                    .join('')
                }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, n) in block.rows.slice(1)" :key="n">
              <td v-for="(value, col) in row" :key="col">
                <template v-for="(part, j) in fragments(value)" :key="j">
                  <strong v-if="part.bold">{{ part.text }}</strong>
                  <code v-else-if="part.code">{{ part.text }}</code>
                  <template v-else>{{ part.text }}</template>
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <pre v-else-if="block.kind === 'code'">{{ block.text }}</pre>
      <component
        v-else
        :is="
          block.kind === 'title'
            ? 'h2'
            : block.kind === 'heading'
              ? 'h3'
              : block.kind === 'quote'
                ? 'blockquote'
                : 'p'
        "
        :class="{ bullet: block.kind === 'bullet' }"
      >
        <template v-for="(part, j) in fragments(block.text)" :key="j">
          <strong v-if="part.bold">{{ part.text }}</strong>
          <code v-else-if="part.code">{{ part.text }}</code>
          <template v-else>{{ part.text }}</template>
        </template>
      </component>
    </template>
  </article>
  <p class="answer" v-else>{{ answer.text }}</p>
</template>
<style scoped>
.brief {
  min-width: 0;
  line-height: 1.75;
  overflow-wrap: anywhere;
  font-size: 14px;
}
.brief h2 {
  font-size: 21px;
  line-height: 1.45;
  margin: 0 0 18px;
}
.brief h3 {
  font-size: 16px;
  margin: 20px 0 6px;
}
.brief p {
  margin: 6px 0;
}
.brief blockquote {
  margin: 8px 0;
  padding: 6px 12px;
  border-left: 3px solid var(--brand);
  background: var(--tint);
}
.brief code {
  padding: 2px 5px;
  border-radius: 4px;
  background: var(--tint);
  white-space: break-spaces;
  overflow-wrap: anywhere;
}
.brief .bullet {
  padding-left: 18px;
  position: relative;
}
.bullet::before {
  position: absolute;
  content: '•';
  color: var(--brand);
  left: 3px;
}
.grid-scroll,
pre {
  overflow: auto;
  max-width: 100%;
  border: 1px solid var(--line);
  border-radius: 10px;
  margin: 12px 0;
}
pre {
  padding: 12px;
}
table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
th,
td {
  text-align: left;
  padding: 8px 14px;
  line-height: 1.55;
  white-space: normal;
  min-width: 5em;
  word-break: normal;
  overflow-wrap: break-word;
}
th {
  background: var(--tint);
  color: var(--active);
  font-weight: 600;
}
td {
  border-top: 1px solid var(--line);
}
@media (max-width: 600px) {
  th,
  td {
    padding: 7px;
    font-size: 12px;
    min-width: 4em;
  }
  .brief h2 {
    font-size: 18px;
  }
}
</style>
