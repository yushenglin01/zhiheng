<script setup lang="ts">
import { ui } from '../../i18n'

import { computed } from 'vue'
import { ChevronLeft, ChevronRight, CalendarDays } from '@lucide/vue'
import { dayISO, dateTime } from '../../utils'
import { calendar, day, at, moveMonth, type Summary, states } from '../../content'
const props = defineProps<{ month: string; items: Summary[] }>()
const emit = defineEmits<{ change: [month: string]; read: [id: number] }>()
const days = computed(() => calendar(props.month)),
  date = (n: number) => props.month + '-' + String(n).padStart(2, '0')
const buckets = computed(() => {
  const map = new Map<string, Summary[]>()
  for (const v of [...props.items].sort((a, b) => +new Date(at(a.post)) - +new Date(at(b.post)))) {
    const k = day(at(v.post))
    if (!map.has(k)) map.set(k, [])
    map.get(k)!.push(v)
  }
  return map
})
</script>
<template>
  <div class="stack">
    <div class="spread wrap">
      <div class="actions">
        <button :aria-label="ui('上月')" class="icon" @click="emit('change', moveMonth(month, -1))">
          <ChevronLeft />
        </button>
        <h2>{{ ui('{0} 月', month.replace('-', ' 年 ')) }}</h2>
        <button class="icon" :aria-label="ui('下月')" @click="emit('change', moveMonth(month, 1))">
          <ChevronRight />
        </button>
        <button @click="emit('change', dayISO().slice(0, 7))">{{ ui('本月') }}</button>
      </div>
      <small class="row">
        <CalendarDays />
        {{ ui('北京时间 · 未设排期的送审稿按提交日显示') }}
      </small>
    </div>
    <div class="month">
      <small v-for="w in '一二三四五六日'" :key="w" class="weekday">{{ ui('周{0}', ui(w)) }}</small>
      <div
        v-for="(n, i) in days"
        :key="i"
        class="cell"
        :class="{ blank: !n, today: n && date(n) === dayISO(), free: !buckets.get(date(n)) }"
      >
        <b v-if="n">{{ n }}</b>
        <button
          v-for="v in buckets.get(date(n))"
          class="item"
          :class="v.post.state"
          :key="v.post.id"
          @click="emit('read', v.post.id)"
        >
          <span>{{ dateTime(at(v.post)).slice(11) }} · {{ states[v.post.state] }}</span>
          <strong>{{ v.post.title }}</strong>
        </button>
      </div>
    </div>
    <p v-if="!items.length" class="empty">{{ ui('本月还没有待审、已排期或已发布的稿件') }}</p>
  </div>
</template>
<style scoped>
.month {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 1px;
  border: 1px solid var(--line);
  background: var(--line);
  overflow: hidden;
  border-radius: 12px;
}
.weekday {
  text-align: center;
  padding: 12px 0;
  background: var(--blue-wash, #f6f8fd);
}
.cell {
  min-height: 115px;
  background: var(--surface, white);
  padding: 9px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.cell b {
  font-size: 12px;
  line-height: 24px;
  width: 24px;
  text-align: center;
}
.today b {
  border-radius: 50%;
  background: var(--accent-solid, var(--brand));
  color: white;
}
.blank {
  background: var(--lavender, #fafbfe);
}
.item {
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: left;
  font-size: 12px;
  display: flex;
  align-items: start;
  gap: 4px;
  flex-direction: column;
  border: 0;
  padding: 7px;
  background: var(--amber-wash, #fff6e5);
  color: var(--amber-ink, #875314);
}
.scheduled {
  background: var(--lavender, #eeeeff);
  color: var(--violet-ink, #4447b7);
}
.published {
  background: var(--soft, #e9f7f4);
  color: var(--green-ink, #106c5b);
}
.item span {
  font-size: 11px;
}
@media (max-width: 1050px) {
  .month {
    grid-template-columns: minmax(0, 1fr);
    border: 0;
  }
  .weekday,
  .free {
    display: none;
  }
  .cell {
    min-height: 0;
    padding: 14px 0;
  }
  .cell b:after {
    content: ' 日';
  }
  .cell b {
    width: auto;
    text-align: left;
  }
  .today b {
    border-radius: 6px;
    align-self: start;
    padding: 0 7px;
  }
}
</style>
