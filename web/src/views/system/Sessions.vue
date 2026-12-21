<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import { LogOut, RefreshCw } from '@lucide/vue'
import { system, type TimeSession } from '../../access'
import { confirmAction, notifyError, success, message } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import { dateTime } from '../../utils'
import Empty from '../../components/Empty.vue'
const ws = useWorkspace()
const sessions = ref<TimeSession[]>([]),
  busy = ref(false),
  error = ref('')
async function load() {
  busy.value = true
  error.value = ''
  try {
    sessions.value = await system.sessions()
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function revoke(item: TimeSession) {
  if (!(await confirmAction('「' + item.name + ui('」的所有设备将需要重新登录。'), ui('强制下线')))) return
  try {
    await system.revoke(item.id)
    success(ui('会话已失效'))
    await load()
  } catch (e) {
    notifyError(e)
  }
}
onMounted(load)
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('在线会话') }}</h1>
        <p>{{ ui('按账号汇总有效登录会话，时间均为北京时间。') }}</p>
      </div>
      <button :disabled="busy" @click="load">
        <RefreshCw :class="{ spin: busy }" />
        {{ ui('刷新') }}
      </button>
    </div>
    <section class="panel">
      <div class="panel-head">
        <h2>
          {{ ui('已登录账号') }}
          <small>{{ ui('{0} 人', sessions.length) }}</small>
        </h2>
      </div>
      <Empty v-if="busy || error || !sessions.length" :error="error" :busy="busy" :text="ui('暂无会话')" />
      <div v-else class="scroll">
        <table>
          <thead>
            <tr>
              <th>{{ ui('用户') }}</th>
              <th>{{ ui('部门') }}</th>
              <th>{{ ui('会话数') }}</th>
              <th>{{ ui('最近登录') }}</th>
              <th>{{ ui('最晚失效') }}</th>
              <th>{{ ui('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in sessions" :key="s.id">
              <td>
                <b>{{ s.name }}</b>
                <small class="sys-code">{{ s.login }}</small>
              </td>
              <td>{{ s.department }}</td>
              <td>{{ s.count }}</td>
              <td>{{ dateTime(s.last) }}</td>
              <td>{{ dateTime(s.expires) }}</td>
              <td>
                <span v-if="ws.user?.id === s.id" class="tag">{{ ui('当前账号') }}</span>
                <button v-else-if="ws.can('system:session:revoke')" class="flat" @click="revoke(s)">
                  <LogOut />
                  {{ ui('强制下线') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
