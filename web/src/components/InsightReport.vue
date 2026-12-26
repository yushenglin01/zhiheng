<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Activity, ArrowUpRight, ChevronDown, Sparkles, Split, ShieldCheck } from '@lucide/vue'
import { ui } from '../i18n'
import {
  amount,
  changeUnit,
  deltaUnit,
  states,
  statusClass,
  policyLabel,
  reviewable,
  type Analysis,
  type Breakdown,
} from '../insights'
import type { Entry } from '../dashboards'
import { dateTime } from '../utils'
import ForecastBand from './ForecastBand.vue'
import GroupCheck from './GroupCheck.vue'
import '../styles/insight-groups.css'
const props = defineProps<{ report: Analysis; entry?: Entry }>()
const check = ref<{ by: Breakdown; index: number }>()
const options = computed(() => {
  const choices = new Map<string, { by: Breakdown; index: number }>()
  if (!props.entry || !props.report.reviewKey) return choices
  for (const by of props.report.insight.drivers) {
    if (!props.report.groupKeys?.includes(by.key)) continue
    by.rows.forEach((_, index) => {
      if (reviewable(by, index)) choices.set(by.key + '-' + (index + 1), { by, index })
    })
  }
  return choices
})
watch(
  () => props.report,
  () => {
    check.value = undefined
  },
)
const i = computed(() => props.report.insight)
const main = computed(() => i.value.main)
const unit = computed(() => deltaUnit(main.value))
const selected = ref('')
const breakdown = computed(() => i.value.drivers.find((b) => b.key === selected.value) || i.value.drivers[0])
const maximum = computed(
  () => Math.max(...(breakdown.value?.rows.map((v) => Math.abs(v.effect || 0)) || []), 0) || 1,
)
const evidence = (id: string) => i.value.evidence.find((f) => f.id === id)?.text
watch(
  () => i.value.main.key,
  () => {
    selected.value = ''
  },
)
</script>
<template>
  <div class="stack report" data-testid="insight-report">
    <section class="panel pad stack">
      <div class="spread wrap">
        <div class="row wrap">
          <span :class="['tag', statusClass(i.status)]">
            <span class="dot"></span>
            {{ states[i.status] }}
          </span>
          <b class="break">{{ main.name }}</b>
          <small>{{ i.from }} — {{ i.to }}</small>
        </div>
        <small class="row tight">
          <ShieldCheck />
          {{ i.scope }} · {{ ui('快照') }} {{ dateTime(report.asOf) }}
        </small>
      </div>
      <div class="lead">
        <div class="stack tight baseline">
          <strong class="headline num break">{{ amount(main.current, main.unit) }}</strong>
          <div class="row wrap">
            <span class="change num" v-if="main.change != null">
              {{ amount(main.change, changeUnit(main), true) }}
            </span>
            <small>{{ ui('前期') }} {{ amount(main.previous, main.unit) }}</small>
          </div>
          <small v-if="i.priorFrom">{{ i.priorFrom }} — {{ i.priorTo }}</small>
          <div class="signals">
            <p v-for="s in i.signals" :key="s.id" class="break">{{ s.text }}</p>
            <p v-if="!i.signals.length && i.status === 'normal'">{{ ui('本次未触发预警') }}</p>
          </div>
          <small>{{ ui('预警条件') }} · {{ policyLabel(i.policy, main) }}</small>
        </div>
        <ForecastBand :key="main.key" :outlook="i.outlook" :unit="main.unit" :target="i.policy.target" />
      </div>
      <div v-if="i.notes.length" class="alert">
        <p v-for="n in i.notes" :key="n">{{ ui(n) }}</p>
      </div>
      <details v-if="i.outlook.future.length" class="method">
        <summary class="row wrap">
          <ChevronDown />
          {{ ui('查看逐日预测与回测') }}
          <small>{{ ui('连续 {0} 天实际值', i.outlook.history.length) }}</small>
        </summary>
        <p>
          {{
            ui(
              '用此前 7 天分别试算最近值、上周同日、七日均值和趋势。按预测天数选择滚动回测平均绝对误差最小的方法。',
            )
          }}
        </p>
        <p>
          {{
            ui(
              '误差带取历史绝对误差的第 90 百分位，不代表置信区间。至少回测 3 次且整个区间越过日目标才会预警。',
            )
          }}
        </p>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>{{ ui('预测日') }}</th>
                <th>{{ ui('方法') }}</th>
                <th class="right">{{ ui('预测值') }}</th>
                <th class="right">{{ ui('历史误差带') }}</th>
                <th class="right">{{ ui('平均绝对误差') }}</th>
                <th class="right">{{ ui('回测次数') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="p in i.outlook.future" :key="p.day">
                <td>
                  {{ p.day }}
                  <span v-if="p.risk" class="tag warn">{{ ui('预测越线') }}</span>
                </td>
                <td>{{ ui(p.model) }}</td>
                <td class="right">{{ amount(p.value, main.unit) }}</td>
                <td class="right">{{ amount(p.low, main.unit) }} – {{ amount(p.high, main.unit) }}</td>
                <td class="right">{{ amount(p.mae, unit) }}</td>
                <td class="right">{{ p.tests }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
    </section>
    <slot />
    <section v-if="report.briefing" class="panel pad stack briefing">
      <div class="row wrap">
        <h2 class="row">
          <Sparkles />
          {{ ui('经营简报') }}
        </h2>
        <span class="tag blue">{{ report.model }}</span>
        <small>{{ ui('以下解释有待核实，引用数值由系统计算。') }}</small>
      </div>
      <p class="abstract break">{{ report.briefing.summary }}</p>
      <article v-for="(p, j) in report.briefing.probes" :key="p.evidence" class="probe">
        <b class="num">{{ String(j + 1).padStart(2, '0') }}</b>
        <div class="stack tight">
          <b class="break">{{ p.hypothesis }}</b>
          <small class="break">{{ ui('依据') }} · {{ evidence(p.evidence) }}</small>
          <p class="break">{{ ui('建议核查') }} · {{ p.check }}</p>
          <div v-if="options.has(p.evidence)">
            <button class="link check-group" @click="check = options.get(p.evidence)">
              {{ ui('核对引用的分组') }}
              <ArrowUpRight />
            </button>
          </div>
        </div>
      </article>
    </section>
    <section v-if="breakdown" class="panel pad stack drivers">
      <div class="spread wrap">
        <h2 class="row">
          <Split />
          {{ ui('变化归因') }}
        </h2>
        <div class="pillset wrap" :aria-label="ui('归因维度')">
          <button
            v-for="v in i.drivers"
            :key="v.key"
            :class="{ selected: breakdown.key === v.key }"
            :aria-pressed="breakdown.key === v.key"
            @click="selected = v.key"
          >
            {{ v.name }}
          </button>
        </div>
      </div>
      <div v-if="breakdown.mode === 'rate'" class="equation num" aria-live="polite">
        <div>
          <small>{{ ui('{0}占比变化', breakdown.weightName) }}</small>
          <strong>{{ amount(breakdown.mix, unit, true) }}</strong>
        </div>
        <span>+</span>
        <div>
          <small>{{ ui('组内表现变化') }}</small>
          <strong>{{ amount(breakdown.within, unit, true) }}</strong>
        </div>
        <span>=</span>
        <div>
          <small>{{ ui('整体变化') }}</small>
          <strong>{{ amount(main.delta, unit, true) }}</strong>
        </div>
      </div>
      <p v-if="breakdown.fixed != null && breakdown.count > 1" class="comparison">
        {{ ui('保持前期的{0}占比，用本期各组表现重算，{1}为', breakdown.weightName, main.name) }}
        <b>{{ amount(breakdown.fixed, main.unit) }}</b>
        {{ ui('，本期实际为') }}
        <b>{{ amount(main.current, main.unit) }}</b>
      </p>
      <p v-if="breakdown.reason" class="alert">{{ ui(breakdown.reason) }}</p>
      <div class="scroll">
        <table class="impact insight-groups">
          <thead>
            <tr>
              <th>{{ breakdown.name }}</th>
              <th class="right">{{ ui('前期') }}</th>
              <th class="right">{{ ui('本期') }}</th>
              <template v-if="breakdown.mode === 'rate'">
                <th class="right">{{ ui('占比变化') }}</th>
                <th class="right">{{ ui('结构影响') }}</th>
                <th class="right">{{ ui('组内影响') }}</th>
              </template>
              <th class="right">
                {{ breakdown.mode === 'compare' ? ui('组内差额') : ui('对整体变化的贡献') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, j) in breakdown.rows" :key="j">
              <td class="break">
                <button
                  v-if="options.has(breakdown.key + '-' + (j + 1))"
                  class="link check-group"
                  :aria-label="ui('核对分组 {0}', r.label)"
                  @click="check = { by: breakdown, index: j }"
                >
                  {{ r.label }}
                  <ArrowUpRight />
                </button>
                <template v-else>{{ r.presence === 'rest' ? ui('其他分组合计') : r.label }}</template>
                <span v-if="r.presence === 'new' || r.presence === 'lost'" class="tag">
                  {{ r.presence === 'new' ? ui('新增') : ui('退出') }}
                </span>
              </td>
              <td class="right" :data-field="ui('前期')">{{ amount(r.previous, main.unit) }}</td>
              <td class="right" :data-field="ui('本期')">{{ amount(r.current, main.unit) }}</td>
              <template v-if="breakdown.mode === 'rate'">
                <td class="right" :data-field="ui('占比变化')">
                  {{ amount(r.previousWeight, '%') }} → {{ amount(r.currentWeight, '%') }}
                </td>
                <td class="right" :data-field="ui('结构影响')">{{ amount(r.mix, unit, true) }}</td>
                <td class="right" :data-field="ui('组内影响')">{{ amount(r.within, unit, true) }}</td>
              </template>
              <td
                class="right"
                :data-field="breakdown.mode === 'compare' ? ui('组内差额') : ui('对整体变化的贡献')"
              >
                <b>{{ amount(breakdown.mode === 'compare' ? r.delta : r.effect, unit, true) }}</b>
                <div v-if="r.effect != null" class="bar" aria-hidden="true">
                  <i
                    :class="{ loss: r.effect < 0 }"
                    :style="{ width: (50 * Math.abs(r.effect)) / maximum + '%' }"
                  ></i>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <small v-if="breakdown.mode === 'rate'">
        {{ ui('按两期平均权重和平均比率拆分。新增或退出分组计入结构影响。') }}
      </small>
      <small>
        {{ ui('同一变化按各维度独立拆分，不能跨维度相加。分解只解释数值构成，业务原因仍需核查。') }}
        {{ breakdown.count > 8 ? ui('共 {0} 组，按变化幅度展示前 8 组。', breakdown.count) : '' }}
      </small>
    </section>
    <div class="alert" v-else-if="i.priorFrom && main.previous != null && i.evidence.length">
      {{ ui('添加展示维度后可查看分组贡献。') }}
    </div>
    <GroupCheck
      v-if="check && entry"
      :entry="entry"
      :report="report"
      :by="check.by"
      :index="check.index"
      @close="check = undefined"
    />
    <section class="panel pad stack">
      <div class="spread wrap">
        <h2 class="row">
          <Activity />
          {{ ui('关联指标') }}
        </h2>
        <small>
          {{ ui('发布版本') }} · {{ report.sources.map((s) => '#' + s.id + ' v' + s.version).join(' / ') }}
        </small>
      </div>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('指标') }}</th>
              <th class="right">{{ ui('前期') }}</th>
              <th class="right">{{ ui('本期') }}</th>
              <th class="right">{{ ui('差额') }}</th>
              <th class="right">{{ ui('变化幅度') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="m in i.metrics" :key="m.key" :class="{ chosen: m.key === main.key }">
              <td class="break">{{ m.name }}</td>
              <td class="right">{{ amount(m.previous, m.unit) }}</td>
              <td class="right">{{ amount(m.current, m.unit) }}</td>
              <td class="right">{{ amount(m.delta, deltaUnit(m), true) }}</td>
              <td class="right">{{ amount(m.change, changeUnit(m), true) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
<style scoped>
.report {
  min-width: 0;
  container-type: inline-size;
}
.lead {
  display: grid;
  grid-template-columns: minmax(210px, 0.84fr) minmax(0, 1.65fr);
  gap: 28px;
  align-items: center;
}
.baseline {
  min-width: 0;
}
.headline {
  font: 650 clamp(30px, 4.4cqw, 44px)/1.18 var(--number);
  letter-spacing: -1px;
}
.change {
  color: var(--brand);
  font-weight: 650;
}
.signals {
  font-size: 13px;
  display: grid;
  gap: 5px;
  margin: 6px 0;
}
.signals p {
  border-left: 3px solid var(--coral);
  padding-left: 9px;
}
.method {
  border-top: 1px solid var(--line);
  padding-top: 13px;
  font-size: 13px;
  color: var(--muted);
}
.method summary {
  cursor: pointer;
  color: var(--ink);
  width: fit-content;
}
.method p {
  margin: 10px 0;
}
.method[open] summary svg {
  transform: rotate(180deg);
}
.report h2 svg,
.probe > b {
  color: var(--brand);
}
.briefing {
  border-top: 3px solid var(--brand);
}
.abstract {
  font-size: 16px;
  line-height: 1.75;
  max-width: 80ch;
}
.probe {
  display: grid;
  grid-template-columns: 26px 1fr;
  gap: 10px;
  border-top: 1px solid var(--line);
  padding-top: 13px;
}
.probe p {
  font-size: 13px;
}
.check-group {
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: left;
}
.comparison {
  font-size: 13px;
  overflow-wrap: anywhere;
}
.equation {
  display: flex;
  align-items: center;
  justify-content: space-around;
  padding: 17px;
  background: var(--faint);
  border-radius: 10px;
  gap: 12px;
}
.equation div {
  display: grid;
  gap: 5px;
}
.equation strong {
  font-size: clamp(16px, 2cqw, 21px);
  overflow-wrap: anywhere;
}
.equation div:last-child strong {
  color: var(--brand);
}
.equation span {
  color: var(--muted);
}
.report .scroll {
  max-width: 100%;
}
.report td,
.report th {
  padding: 12px;
}
.report td.break {
  min-width: 105px;
  max-width: 260px;
  white-space: normal;
}
.bar {
  height: 4px;
  background: var(--line);
  position: relative;
  min-width: 108px;
  margin-top: 5px;
}
.bar i {
  display: block;
  position: absolute;
  top: 0;
  bottom: 0;
  left: 50%;
  background: var(--mint);
}
.bar i.loss {
  left: auto;
  right: 50%;
  background: var(--coral);
}
.chosen td {
  background: var(--tint);
  font-weight: 600;
}
.pillset {
  max-width: 100%;
}
.pillset button {
  white-space: normal;
  overflow-wrap: anywhere;
}
@container (max-width:690px) {
  .lead {
    grid-template-columns: minmax(0, 1fr);
    gap: 18px;
  }
  .equation {
    align-items: stretch;
    flex-direction: column;
    gap: 7px;
  }
  .equation div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .equation span {
    display: none;
  }
  .report .panel {
    padding: 15px;
  }
  .report td,
  .report th {
    padding: 10px;
  }
}
</style>
