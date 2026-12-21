<script setup lang="ts">
import { ui } from '../../i18n'

import { activities, boardLink, useActivity } from '../../cooperation'
import { labels, tone } from '../../boards'
import { dateTime } from '../../utils'
import Modal from '../../components/Modal.vue'
const props = defineProps<{ agentId: number }>()
const emit = defineEmits<{ close: [] }>()
const { rows, error, reload } = useActivity(() => '/ai/agents/' + props.agentId + '/activity')
</script>
<template>
  <Modal :title="ui('员工协作记录')" wide @close="emit('close')">
    <div class="stack">
      <div class="spread">
        <small>{{ ui('仅显示我发起且该员工参与的任务，运行时自动刷新') }}</small>
        <button @click="reload">{{ ui('刷新') }}</button>
      </div>
      <p v-if="error" class="alert bad">{{ error }}</p>
      <p v-else-if="!rows.length">{{ ui('暂无协作任务') }}</p>
      <div class="panel pad stack tight" v-for="x in rows" :key="x.id">
        <div class="spread wrap">
          <RouterLink :to="boardLink(x)">
            <b>#{{ x.id }} · {{ x.title }}</b>
          </RouterLink>
          <span class="tag" :class="tone(x.state)">{{ labels[x.state] }}</span>
        </div>
        <small>
          {{ ui('{0} · 已完成 {1} / {2} · {3}', activities[x.kind], x.done, x.total, dateTime(x.updatedAt)) }}
        </small>
        <div class="row wrap" v-if="x.pending.length">
          <span class="tag" v-for="s in x.pending" :key="s.step">{{ s.agent }} · {{ labels[s.state] }}</span>
        </div>
      </div>
    </div>
  </Modal>
</template>
