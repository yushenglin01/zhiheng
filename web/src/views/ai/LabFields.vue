<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { FolderOpen, RefreshCw } from '@lucide/vue'
import { message, confirmAction } from '../../api'
import { ui } from '../../i18n'
import { lab, type Lab, type WorkspacePolicy } from '../../lab'
import Projects from './Projects.vue'
const props = defineProps<{
  sandbox?: WorkspacePolicy
  browser?: WorkspacePolicy
  crew?: boolean
  upload?: boolean
}>()
const fields = defineModel<Record<string, string>>({ required: true })
const data = ref<Lab>(),
  issue = ref(''),
  info = ref(''),
  editing = ref(false),
  busy = ref(false)
const project = computed(() => data.value?.projects.find((x) => x.key === fields.value.project))
const script = computed(() => data.value?.scripts.find((x) => x.key === fields.value.script))
const chosen = computed(() => fields.value.packages?.split(',').filter(Boolean) ?? [])
function update(values: Record<string, string>) {
  fields.value = { ...fields.value, ...values }
  info.value = ''
}
function changeProject(key: string) {
  update({ project: key, upload: '', destination: '' })
}
function changeScript(key: string) {
  update(props.crew ? { script: key } : { script: key, language: '', code: '', argv: '' })
}
function addWheel(k: string) {
  const others = chosen.value.filter((v) => v.split('==')[0] !== k.split('==')[0])
  if (!chosen.value.includes(k)) others.push(k)
  update({ packages: others.join(',') })
}
async function refresh(key?: string) {
  busy.value = true
  issue.value = ''
  try {
    data.value = await lab.list()
    if (key !== undefined) changeProject(key)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
async function forget() {
  if (!(await confirmAction(ui('清除本人这个会话在各站点保存的登录状态？'), ui('清除会话')))) return
  busy.value = true
  issue.value = ''
  try {
    await lab.forget(fields.value.profile)
    update({ profile: '' })
    info.value = ui('会话已清除。')
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => refresh())
</script>
<template>
  <div class="resources stack tight">
    <div v-if="issue" role="alert" class="alert bad">{{ issue }}</div>
    <small v-if="info" role="status">{{ info }}</small>
    <template
      v-if="data?.project && (sandbox || upload || (crew && browser?.uploadTargets?.length && data.upload))"
    >
      <div class="row wrap">
        <label class="grow">
          {{ ui('项目与版本') }}
          <select
            name="project"
            :value="fields.project || ''"
            :disabled="busy"
            @change="changeProject(($event.target as HTMLSelectElement).value)"
          >
            <option value="">{{ sandbox ? ui('临时运行，不保存文件') : ui('不使用项目') }}</option>
            <option v-for="p in data.projects" :key="p.id" :value="p.key">{{ p.name }} · {{ p.key }}</option>
          </select>
        </label>
        <button type="button" :disabled="busy" @click="editing = true">
          <FolderOpen />
          {{ ui('我的项目') }}
        </button>
        <button
          type="button"
          class="icon flat"
          :aria-label="ui('刷新项目版本')"
          :disabled="busy"
          @click="refresh()"
        >
          <RefreshCw />
        </button>
      </div>
      <small v-if="project" class="break">
        {{ ui('{0} 个文件', project.files.length) }} ·
        {{ project.files.slice(0, 8).join(' · ') || ui('空项目') }}
        {{ Object.keys(project.packages).join(' · ') }}
      </small>
      <small v-else-if="fields.project" class="bad">{{ ui('版本已变化，请重新选择。') }}</small>
      <small v-if="project && sandbox">
        {{ ui('脚本可读写本版所有文件。只有成功运行才会保存新版本。') }}
      </small>
    </template>
    <template v-if="sandbox && data">
      <div v-if="data.project && Object.keys(sandbox.wheels || {}).length">
        <b>{{ ui('安装离线依赖') }}</b>
        <div class="row wrap">
          <label class="row" v-for="(sha, k) in sandbox.wheels" :key="k" :title="sha">
            <input
              type="checkbox"
              :checked="chosen.includes(String(k))"
              :disabled="
                chosen.length >= 6 && !chosen.some((v) => v.split('==')[0] === String(k).split('==')[0])
              "
              @change="addWheel(String(k))"
            />
            {{ k }}
          </label>
        </div>
      </div>
      <template v-if="data.scripts.length">
        <label>
          {{ ui('技能包脚本') }}
          <select
            name="script"
            :value="fields.script || ''"
            @change="changeScript(($event.target as HTMLSelectElement).value)"
          >
            <option value="">{{ crew ? ui('不提供技能包脚本') : ui('自行填写代码') }}</option>
            <option v-for="s in data.scripts" :value="s.key" :key="s.key">{{ s.name }} · {{ s.file }}</option>
          </select>
        </label>
        <details v-if="script">
          <summary>{{ ui('核对脚本源码') }}</summary>
          <small>SHA-256 · {{ script.sha256 }}</small>
          <pre>{{ script.source }}</pre>
        </details>
        <label v-if="fields.script && !crew">
          {{ ui('脚本参数（JSON 字符串数组，选填）') }}
          <input
            name="argv"
            :value="fields.argv"
            placeholder='["--help"]'
            @input="update({ argv: ($event.target as HTMLInputElement).value })"
          />
        </label>
      </template>
    </template>
    <div v-if="data?.session && browser?.sessionHosts?.length" class="stack tight">
      <div class="row wrap">
        <label class="grow">
          {{ ui('登录会话名（选填）') }}
          <input
            name="profile"
            autocomplete="off"
            :value="fields.profile"
            pattern="[a-z][a-z0-9_\-]{1,31}"
            maxlength="32"
            placeholder="daily_review"
            @input="update({ profile: ($event.target as HTMLInputElement).value })"
          />
        </label>
        <button v-if="fields.profile" type="button" :disabled="busy" @click="forget">
          {{ ui('清除会话') }}
        </button>
      </div>
      <small>
        {{ ui('从以下站点开始，可复用本人最长 12 小时的会话。不要输入密码。') }}
        {{ browser.sessionHosts.join(' · ') }}
      </small>
    </div>
    <template v-if="crew && browser?.uploadTargets?.length && data?.upload && project">
      <label>
        {{ ui('允许上传的项目文件（选填）') }}
        <input
          name="upload"
          list="project-upload"
          :value="fields.upload"
          placeholder="report.txt"
          @input="update({ upload: ($event.target as HTMLInputElement).value, destination: '' })"
        />
      </label>
      <datalist id="project-upload">
        <option v-for="file in project.files" :key="file">{{ file }}</option>
      </datalist>
      <label v-if="fields.upload">
        {{ ui('允许提交到') }}
        <select
          required
          name="destination"
          :value="fields.destination || ''"
          @change="update({ destination: ($event.target as HTMLSelectElement).value })"
        >
          <option value="">{{ ui('请选择') }}</option>
          <option v-for="url in browser.uploadTargets" :key="url">{{ url }}</option>
        </select>
      </label>
      <small v-if="fields.upload">
        {{ ui('可指定本次任务新生成的文件。上传前需另行审批，文件将发送至所选站点。') }}
      </small>
    </template>
    <Projects v-if="editing" @saved="refresh" @close="editing = false" />
  </div>
</template>
<style scoped>
.resources {
  min-width: 0;
  overflow-wrap: anywhere;
}
.resources .row.wrap {
  align-items: flex-end;
}
.resources label,
.resources select,
.resources input:not([type='checkbox']) {
  min-width: 0;
  max-width: 100%;
}
.resources label.grow {
  flex: 1 1 200px;
}
pre {
  white-space: pre-wrap;
  max-height: 210px;
  overflow: auto;
  overflow-wrap: anywhere;
}
</style>
