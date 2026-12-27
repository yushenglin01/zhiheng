<script setup lang="ts">
import { Monitor, Moon, Sun, Languages } from '@lucide/vue'
import {
  language,
  languageError,
  theme,
  setLanguage,
  setTheme,
  type Language,
  type Theme,
} from '../appearance'
const themes = [
  { value: 'light', zh: '浅色', en: 'Light', icon: Sun },
  { value: 'dark', zh: '深色', en: 'Dark', icon: Moon },
  { value: 'system', zh: '跟随系统', en: 'System', icon: Monitor },
] as const
async function changeLanguage(e: Event) {
  const select = e.target as HTMLSelectElement
  await setLanguage(select.value as Language)
  select.value = language.value
}
function choose(mode: Theme) {
  setTheme(mode)
}
</script>
<template>
  <div class="appearance">
    <label class="language">
      <Languages />
      <select
        :aria-label="language === 'en' ? 'Interface language' : '界面语言'"
        :value="language"
        @change="changeLanguage"
      >
        <option value="zh-CN">简体中文</option>
        <option value="en">English</option>
      </select>
    </label>
    <small class="bad" role="alert" v-if="languageError">英文资源加载失败，请保存工作后刷新页面。</small>
    <div class="choices" role="group" :aria-label="language === 'en' ? 'Theme' : '主题'">
      <button
        v-for="t in themes"
        :key="t.value"
        type="button"
        :title="language === 'en' ? t.en : t.zh"
        :aria-label="language === 'en' ? t.en : t.zh"
        :aria-pressed="theme === t.value"
        @click="choose(t.value)"
      >
        <component :is="t.icon" />
      </button>
    </div>
  </div>
</template>
<style scoped>
.appearance {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.language {
  display: flex;
  align-items: center;
  flex-direction: row;
  gap: 4px;
  color: var(--muted);
}
.language select {
  border: 0;
  color: var(--ink);
  font-size: 13px;
  background: transparent;
  padding: 4px;
  width: auto;
  min-height: 32px;
  cursor: pointer;
}
.choices {
  display: flex;
  border: 1px solid var(--line);
  border-radius: 9px;
  padding: 2px;
  gap: 2px;
  background: var(--faint);
}
.appearance .choices button {
  border: 0;
  background: transparent;
  padding: 0;
  min-height: 30px;
  width: 32px;
  border-radius: 6px;
  justify-content: center;
}
.appearance .choices button svg.lucide {
  margin: 0;
  color: var(--muted);
  width: 16px;
  height: 16px;
}
.appearance .choices button[aria-pressed='true'] {
  box-shadow: var(--shadow);
  background: var(--white);
}
.appearance .choices button[aria-pressed='true'] svg.lucide,
.appearance .choices button:hover svg.lucide {
  color: var(--brand);
}
</style>
