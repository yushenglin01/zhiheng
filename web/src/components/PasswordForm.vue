<script setup lang="ts">
import { ui } from '../i18n'

import { ref } from 'vue'
import { useWorkspace } from '../stores/workspace'
import { api, message, success } from '../api'
const props = defineProps<{ initial?: boolean }>()
const ws = useWorkspace()
const title = ref('知衡'),
  displayName = ref(ws.user?.name || '平台管理员')
const old = ref(''),
  next = ref(''),
  again = ref(''),
  error = ref(''),
  busy = ref(false)
const emit = defineEmits<{ done: [] }>()
async function save() {
  error.value = ''
  if (next.value !== again.value) {
    error.value = ui('两次输入的新密码不一致')
    return
  }
  busy.value = true
  try {
    const credentials = { old: old.value, new: next.value }
    if (props.initial) await api('/setup', { ...credentials, title: title.value, name: displayName.value })
    else await api('/password', credentials)
    old.value = next.value = again.value = ''
    sessionStorage.setItem('zh-out', '1')
    ws.clear()
    emit('done')
    success(ui('密码已更新，请重新登录'))
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <form class="stack" @submit.prevent="save">
    <template v-if="initial">
      <small>{{ ui('使用部署时生成的初始口令完成设置。保存后所有旧会话将失效。') }}</small>
      <label>
        {{ ui('站点名称') }}
        <input required maxlength="12" v-model.trim="title" autocomplete="off" />
      </label>
      <label>
        {{ ui('管理员显示名') }}
        <input required maxlength="48" v-model.trim="displayName" autocomplete="off" />
      </label>
    </template>
    <label>
      {{ initial ? ui('初始口令') : ui('当前密码') }}
      <input v-model="old" type="password" autocomplete="current-password" required />
    </label>
    <label>
      {{ ui('新密码') }}
      <input
        v-model="next"
        type="password"
        minlength="12"
        maxlength="72"
        :placeholder="ui('12 至 72 字节')"
        autocomplete="new-password"
        required
      />
    </label>
    <label>
      {{ ui('再次输入新密码') }}
      <input v-model="again" type="password" autocomplete="new-password" required />
    </label>
    <p v-if="error" role="alert" class="danger-text">{{ error }}</p>
    <button class="primary" :disabled="busy">{{ ui('保存并重新登录') }}</button>
  </form>
</template>
