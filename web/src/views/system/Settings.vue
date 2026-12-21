<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import { Save } from '@lucide/vue'
import { system, type Site } from '../../access'
import { message, success } from '../../api'
import { useWorkspace } from '../../stores/workspace'
import Empty from '../../components/Empty.vue'
const ws = useWorkspace(),
  form = ref<Site>(),
  error = ref(''),
  saving = ref(false)
onMounted(async () => {
  try {
    form.value = await system.site()
  } catch (e) {
    error.value = message(e)
  }
})
async function save() {
  if (!form.value || saving.value) return
  saving.value = true
  error.value = ''
  try {
    form.value = await system.updateSite(form.value)
    await ws.loadAccess()
    success(ui('系统配置已保存'))
  } catch (e) {
    error.value = message(e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="page sys-page">
    <div class="title-row">
      <div>
        <h1>{{ ui('系统配置') }}</h1>
        <p>{{ ui('统一设置站点名称、登录后的公告和支持信息。') }}</p>
      </div>
    </div>
    <Empty v-if="!form" :error="error" :busy="!error" :text="ui('无法加载配置')" />
    <div v-else class="sys-settings">
      <form class="panel pad stack" @submit.prevent="save">
        <h2>{{ ui('站点信息') }}</h2>
        <fieldset class="sys-form stack" :disabled="!ws.can('system:setting:update') || saving">
          <label>
            {{ ui('站点名称') }}
            <input v-model.trim="form.title" maxlength="12" required />
          </label>
          <label>
            {{ ui('工作区公告') }}
            <input v-model.trim="form.notice" maxlength="160" :placeholder="ui('留空则不显示')" />
          </label>
          <label>
            {{ ui('使用指南中的帮助信息') }}
            <input v-model.trim="form.help" maxlength="100" :placeholder="ui('如，内网服务台分机')" />
          </label>
        </fieldset>
        <p v-if="error" role="alert" class="alert bad">{{ error }}</p>
        <div v-if="ws.can('system:setting:update')" class="actions">
          <button class="primary" :disabled="saving">
            <Save />
            {{ ui('保存配置') }}
          </button>
        </div>
      </form>
      <section class="panel pad stack">
        <h2>{{ ui('服务信息') }}</h2>
        <div class="row spread">
          {{ ui('当前版本') }}
          <b>v{{ ws.info?.version }}</b>
        </div>
        <div class="row spread">
          {{ ui('部署模式') }}
          <span class="tag">{{ ws.info?.demo ? ui('演示空间') : ui('内网生产') }}</span>
        </div>
        <div class="row spread">
          {{ ui('企业登录') }}
          <span>{{ ws.info?.oidc ? ui('已配置') : ui('未配置') }}</span>
        </div>
        <div class="row spread">
          WeKnora
          <span>{{ ws.info?.weknora ? ui('已配置') : ui('未配置') }}</span>
        </div>
        <div class="row spread">
          {{ ui('内网模型') }}
          <span>{{ ws.info?.model ? ui('已配置') : ui('未配置') }}</span>
        </div>
        <hr />
        <small>{{ ui('连接凭据和身份服务配置由部署端管理。') }}</small>
      </section>
    </div>
  </div>
</template>
