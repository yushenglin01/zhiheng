<script setup lang="ts">
import { ui } from '../i18n'

import { ref, computed } from 'vue'
import { Search, ChevronDown, ChevronRight, KeyRound } from '@lucide/vue'
import { toggleCode, type PageDef, type Catalog } from '../access'
const props = defineProps<{ catalog: Catalog; readonly?: boolean }>()
const list = defineModel<string[]>({ required: true })
const query = ref(''),
  folded = ref<string[]>([]),
  showCodes = ref(false)
const domain = ref('')
const groups = [
  ['', '全部'],
  ['work', '工作空间'],
  ['data', '数据管理'],
  ['ai', '智能中心'],
  ['system', '系统管理'],
]
const category = (p: PageDef) =>
  ['system', 'data', 'ai'].includes(p.permission.split(':')[0]) ? p.permission.split(':')[0] : 'work'
const available = computed(() =>
  groups.filter(([key]) => !key || props.catalog.pages.some((p) => category(p) === key)),
)
const visible = computed(() =>
  props.catalog.pages
    .filter((p) => !domain.value || category(p) === domain.value)
    .filter((p) =>
      [p.name, ui(p.name), p.permission, ...(p.actions ?? []).flatMap((a) => [a.code, a.title, ui(a.title)])]
        .join(' ')
        .toLowerCase()
        .includes(query.value.trim().toLowerCase()),
    ),
)
function keys(p: PageDef) {
  return [p.permission, ...(p.actions ?? []).map((a) => a.code)]
}
const checked = (p: PageDef) => keys(p).filter((k) => list.value.includes(k)).length
function toggle(key: string, checked: boolean) {
  list.value = toggleCode(list.value, key, checked, props.catalog.dependencies)
}
function togglePage(p: PageDef) {
  const select = checked(p) < keys(p).length
  for (const k of keys(p)) toggle(k, select)
}
function fold(key: string) {
  folded.value = folded.value.includes(key) ? folded.value.filter((k) => k !== key) : [...folded.value, key]
}
</script>
<template>
  <div class="stack rights">
    <div class="row spread wrap">
      <label class="input-icon">
        <Search />
        <input
          v-model.trim="query"
          :aria-label="ui('搜索权限')"
          :placeholder="ui('搜索页面、操作或权限码')"
        />
      </label>
      <div class="row wrap">
        <button class="flat" :aria-pressed="showCodes" @click="showCodes = !showCodes">
          <KeyRound />
          {{ ui('{0}权限码', showCodes ? ui('隐藏') : ui('显示')) }}
        </button>
        <button class="flat" @click="folded = folded.length ? [] : visible.map((p) => p.key)">
          {{ folded.length ? ui('展开全部') : ui('收起全部') }}
        </button>
        <button v-if="!readonly" class="flat" @click="list = []">{{ ui('清空选择') }}</button>
      </div>
    </div>
    <div class="row spread wrap">
      <div class="pillset grant-filter">
        <button
          v-for="[key, label] in available"
          :key="key"
          :class="{ selected: domain === key }"
          :aria-pressed="domain === key"
          @click="domain = key"
        >
          {{ ui(label) }}
        </button>
      </div>
      <small>{{ ui('已选 {0} 项 · 自动关联所需权限', list.length) }}</small>
    </div>
    <div class="grant-tree">
      <div class="grant-head">
        <b>{{ ui('页面权限') }}</b>
        <b>{{ ui('操作权限') }}</b>
      </div>
      <div v-for="p in visible" :key="p.key" class="grant-row">
        <div class="grant-parent">
          <button
            type="button"
            :disabled="!p.actions?.length"
            :style="{ visibility: p.actions?.length ? undefined : 'hidden' }"
            class="icon"
            :aria-label="ui('展开或收起') + ui(p.name)"
            :aria-expanded="!folded.includes(p.key)"
            @click="fold(p.key)"
          >
            <ChevronRight v-if="folded.includes(p.key)" />
            <ChevronDown v-else />
          </button>
          <label class="check" :title="p.permission">
            <input
              type="checkbox"
              :disabled="readonly"
              :checked="list.includes(p.permission)"
              @change="toggle(p.permission, !list.includes(p.permission))"
            />
            <span>
              {{ ui(p.name) }}
              <small v-if="showCodes" class="sys-code">{{ p.permission }}</small>
            </span>
          </label>
        </div>
        <div class="grant-children">
          <label v-if="p.actions?.length" class="check grant-all">
            <input
              type="checkbox"
              :disabled="readonly"
              :aria-label="ui(p.name) + ' ' + ui('全选')"
              :checked="checked(p) === keys(p).length"
              :indeterminate="checked(p) > 0 && checked(p) < keys(p).length"
              @change="togglePage(p)"
            />
            {{ ui('全选') }}
            <small>{{ checked(p) - Number(list.includes(p.permission)) }}/{{ p.actions.length }}</small>
          </label>
          <span v-else class="muted">{{ ui('仅页面访问') }}</span>
          <template v-if="!folded.includes(p.key)">
            <label v-for="a in p.actions" :key="a.code" class="check" :title="a.code">
              <input
                type="checkbox"
                :disabled="readonly"
                :checked="list.includes(a.code)"
                @change="toggle(a.code, !list.includes(a.code))"
              />
              <span>
                {{ ui(a.title) }}
                <small v-if="showCodes" class="sys-code">{{ a.code }}</small>
              </span>
            </label>
          </template>
        </div>
      </div>
      <p v-if="!visible.length" class="pad muted">{{ ui('没有找到匹配的权限。') }}</p>
    </div>
  </div>
</template>
