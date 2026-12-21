<script setup lang="ts">
import { ui } from '../i18n'

import { ref, onMounted, computed } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowRight, Database, Server, Check, Cpu, Shield } from '@lucide/vue'
import Modal from './Modal.vue'
import { api, confirmAction, message } from '../api'
import { useWorkspace } from '../stores/workspace'

type Status = {
  ready: boolean
  published: number
  registered: number
  enabled: number
  reachable: number
  profiles: number
}
const emit = defineEmits<{ close: [] }>()
const ws = useWorkspace(),
  router = useRouter()
const info = ref<Status>(),
  busy = ref(false),
  error = ref('')
const model = computed(() => {
  const s = info.value
  if (!s?.registered)
    return {
      title: ui('尚未登记内网模型'),
      detail: ui('仍可使用本地规则问数。请运维在受保护的服务配置中登记内网模型，加载后刷新检查。'),
      link: ui('查看接入设置'),
      path: '/models',
    }
  if (!s.enabled)
    return {
      title: ui('尚未启用模型服务'),
      detail: ui('已登记 ') + s.registered + ui(' 个服务。进入模型管理，选择已获准的服务并核对接入参数。'),
      link: ui('启用服务'),
      path: '/models',
    }
  if (!s.reachable)
    return {
      title: ui('等待连接确认'),
      detail: ui('当前没有探测通过的端点。请检查内网路由、证书和授权，或在运行监控中查看服务诊断。'),
      link: ui('查看诊断'),
      path: '/runtime',
    }
  return {
    title: s.reachable + ' / ' + s.enabled + ui(' 个模型端点可达'),
    detail:
      (s.profiles ? ui('已启用 ') + s.profiles + ui(' 个模型配置。') : ui('请添加模型配置。')) +
      ui('连接探测不执行推理，请在模型管理中单独测试模型。'),
    link: s.profiles ? ui('测试模型') : ui('添加模型'),
    path: '/models',
  }
})
function allowed(path: string) {
  return ws.access?.pages.some((p) => p.path === path && ws.can(p.permission))
}
async function open(path: string) {
  if (!allowed(path)) return
  await router.push(path)
  emit('close')
}
async function load(probe = false) {
  if (busy.value) return
  if (
    probe &&
    !(await confirmAction(ui('向已启用的内网模型端点发起连接探测，不发送业务内容。'), ui('确认探测')))
  )
    return
  busy.value = true
  error.value = ''
  try {
    info.value = probe ? await api<Status>('/setup/probe', { confirm: true }) : await api<Status>('/setup')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
async function finish() {
  if (busy.value) return
  busy.value = true
  try {
    await api('/setup/finish', {})
    ws.setup = ''
    emit('close')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
</script>
<template>
  <Modal :title="ui('配置引导')" wide @close="emit('close')">
    <div class="stack">
      <div class="alert bad" role="alert" v-if="error">{{ error }}</div>
      <template v-if="info">
        <div class="spread">
          <b>{{ ws.access?.site.title }}</b>
          <span class="tag" :class="{ positive: info.ready }">
            <Server />
            {{ info.ready ? ui('引擎已就绪') : ui('引擎启动中') }}
          </span>
        </div>
        <div class="step">
          <Shield />
          <div>
            <strong>{{ ui('管理员与授权') }}</strong>
            <p>{{ ui('建议创建备用管理员，按部门和岗位设置资源范围，再用普通账号验证访问权限。') }}</p>
          </div>
          <button v-if="allowed('/roles')" @click="open('/roles')">
            {{ ui('管理角色') }}
            <ArrowRight />
          </button>
        </div>
        <div class="step">
          <Database />
          <div>
            <strong>
              {{ info.published ? ui('已发布 ') + info.published + ui(' 个数据源') : ui('接入首个数据源') }}
            </strong>
            <p>
              {{
                info.published
                  ? ui('打开智能问数，核对指标结果和部门范围。')
                  : ui('上传 CSV 或选择已获准的 PostgreSQL 连接，再定义指标、部门字段并发布到 Rill。')
              }}
            </p>
          </div>
          <button v-if="info.published && allowed('/ask')" @click="open('/ask')">
            {{ ui('开始问数') }}
            <ArrowRight />
          </button>
          <button v-else-if="allowed('/sources')" @click="open('/sources')">
            {{ ui('配置数据源') }}
            <ArrowRight />
          </button>
        </div>
        <div class="step">
          <Cpu />
          <div>
            <strong>{{ model.title }}</strong>
            <p>{{ model.detail }}</p>
            <button
              class="flat"
              v-if="info.enabled && ws.can('ai:model:test')"
              :disabled="busy"
              @click="load(true)"
            >
              {{ ui('重新探测') }}
            </button>
          </div>
          <button v-if="allowed(model.path)" @click="open(model.path)">
            {{ model.link }}
            <ArrowRight />
          </button>
        </div>
        <small>{{ ui('随时可以从右上角账号菜单重新打开配置引导。') }}</small>
      </template>
      <p v-else-if="busy" role="status">{{ ui('正在读取配置…') }}</p>
    </div>
    <template #footer>
      <button @click="load()" :disabled="busy">{{ ui('刷新检查') }}</button>
      <button v-if="ws.setup === 'guide'" @click="finish" :disabled="busy || !info" class="primary">
        <Check />
        {{ ui('不再提醒') }}
      </button>
      <button v-else class="primary" @click="emit('close')">{{ ui('完成') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
.step {
  display: grid;
  grid-template-columns: 36px 1fr auto;
  gap: 12px;
  align-items: center;
  border: 1px solid var(--line);
  border-radius: 14px;
  padding: 18px;
}
.step > svg {
  width: 36px;
  height: 36px;
  background: var(--faint);
  color: var(--brand);
  padding: 8px;
  border-radius: 11px;
  align-self: start;
}
.step p {
  margin: 5px 0 0;
  line-height: 1.65;
}
.step button.flat {
  margin-top: 5px;
}
@media (max-width: 630px) {
  .step {
    grid-template-columns: 32px 1fr;
    padding: 13px;
  }
  .step > button {
    grid-column: 2;
    justify-self: start;
  }
}
</style>
