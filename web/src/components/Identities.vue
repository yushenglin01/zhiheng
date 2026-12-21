<script setup lang="ts">
import { ui } from '../i18n'

import { computed, onMounted, ref } from 'vue'
import { api, message, success } from '../api'
import Modal from './Modal.vue'
import { useWorkspace } from '../stores/workspace'
defineEmits<{ close: [] }>()
type Linked = { id: number; code: string; createdAt: string }
type Pending = { code: string; subject: string; ticket: string; until: string }
const ws = useWorkspace()
const items = ref<Linked[]>([]),
  pending = ref<Pending>(),
  remove = ref<Linked>(),
  password = ref(''),
  agree = ref(false),
  busy = ref(false),
  issue = ref('')
const available = computed(
  () => ws.info?.providers?.filter((p) => p.selfLink && !items.value.some((t) => t.code === p.code)) || [],
)
const label = (code: string) => ws.info?.providers?.find((x) => x.code === code)?.name || '已停用的身份源'
async function load() {
  busy.value = true
  try {
    const v = await api<{ items: Linked[]; pending?: Pending }>('/sso/links')
    items.value = v.items
    pending.value = v.pending
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
async function authorize(provider: string) {
  issue.value = ''
  busy.value = true
  try {
    const result = await api<{ url: string }>('/sso/link/start', { provider })
    window.location.assign(result.url)
  } catch (e) {
    issue.value = message(e)
    busy.value = false
  }
}
function reset() {
  password.value = ''
  agree.value = false
  remove.value = undefined
  pending.value = undefined
  issue.value = ''
}
async function confirm() {
  if (busy.value || !agree.value || !password.value || (!remove.value && !pending.value)) return
  busy.value = true
  issue.value = ''
  try {
    const data = remove.value ? { id: remove.value.id } : { ticket: pending.value!.ticket }
    await api(remove.value ? '/sso/unlink' : '/sso/link/confirm', {
      ...data,
      confirm: true,
      password: password.value,
    })
    success(remove.value ? ui('已解除企业身份绑定') : ui('已绑定企业身份'))
    reset()
    await load()
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
    password.value = ''
    agree.value = false
  }
}
</script>
<template>
  <Modal :title="ui('企业身份绑定')" @close="$emit('close')">
    <div class="stack">
      <strong>{{ ui('本地账号 · {0}', ws.user?.login) }}</strong>
      <small>{{ ui('绑定后可用两种方式登录同一账号。角色和数据权限仍由管理员分配。') }}</small>
      <template v-if="pending || remove">
        <div v-if="pending" class="stack tight">
          <b>{{ label(pending.code) }}</b>
          <span>
            {{ ui('身份标识') }}
            <bdi>{{ pending.subject }}</bdi>
          </span>
          <small>{{ ui('核对身份后请在 3 分钟内确认。若不是本人操作，请直接取消。') }}</small>
        </div>
        <div v-else-if="remove">
          {{
            ui('解除「{0}」绑定，同时撤销来自该身份的会话和令牌。仍可用本地密码登录。', label(remove.code))
          }}
        </div>
        <label>
          {{ ui('本地账号密码') }}
          <input type="password" autocomplete="current-password" v-model="password" :disabled="busy" />
        </label>
        <label class="tick">
          <input type="checkbox" v-model="agree" :disabled="busy" />
          {{ ui('确认这是我的身份，且由我发起本次操作') }}
        </label>
        <div class="row wrap">
          <button @click="reset" :disabled="busy">{{ ui('取消') }}</button>
          <button class="primary" @click="confirm" :disabled="!agree || !password || busy">
            {{ remove ? ui('确认解除') : ui('确认绑定') }}
          </button>
        </div>
      </template>
      <template v-else>
        <div class="spread" v-for="t in items" :key="t.id">
          <span>{{ label(t.code) }} · {{ t.createdAt.slice(0, 10) }}</span>
          <button :disabled="busy" @click="remove = t">{{ ui('解除绑定') }}</button>
        </div>
        <button v-for="p in available" :key="p.code" :disabled="busy" @click="authorize(p.code)">
          {{ ui('前往{0}验证', p.name) }}
        </button>
        <small v-if="!available.length && !items.length && !busy">
          {{ ui('没有可自助绑定的身份源，请联系管理员。') }}
        </small>
      </template>
      <div role="alert" class="alert bad" v-if="issue">{{ issue }}</div>
    </div>
  </Modal>
</template>
<style scoped>
bdi {
  overflow-wrap: anywhere;
}
</style>
