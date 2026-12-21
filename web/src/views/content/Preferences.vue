<script setup lang="ts">
import { ui } from '../../i18n'

import { ref, onMounted } from 'vue'
import { articles, words, type Preferences } from '../../content'
import Modal from '../../components/Modal.vue'
import { message, success } from '../../api'
const props = defineProps<{ policy: boolean }>()
const emit = defineEmits<{ close: [changed?: boolean] }>()
const v = ref<Preferences>(),
  avoid = ref(''),
  topics = ref(''),
  busy = ref(false),
  issue = ref('')
onMounted(async () => {
  try {
    const data = await articles.prefs(props.policy)
    v.value = data
    avoid.value = data.style.avoid.join('、')
    topics.value = data.style.topics.join('、')
  } catch (e) {
    issue.value = message(e)
  }
})
async function save() {
  if (!v.value) return
  busy.value = true
  try {
    v.value.style.avoid = words(avoid.value)
    v.value.style.topics = words(topics.value)
    await articles.savePrefs(props.policy, v.value)
    success(ui('已保存'))
    emit('close', true)
  } catch (e) {
    issue.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :title="policy ? ui('组织用词规则') : ui('写作偏好')" @close="emit('close')">
    <div class="stack" v-if="v">
      <template v-if="!policy">
        <label>
          {{ ui('目标读者') }}
          <input v-model.trim="v.style.reader" maxlength="72" :placeholder="ui('例如一线运营同事')" />
        </label>
        <label>
          {{ ui('文风要求') }}
          <input
            v-model.trim="v.style.voice"
            maxlength="120"
            :placeholder="ui('例如先说结论，保留口径和单位')"
          />
        </label>
        <label>
          {{ ui('常用选题方向') }}
          <input v-model="topics" :placeholder="ui('用顿号分隔，最多 12 个')" />
        </label>
      </template>
      <label>
        {{ policy ? ui('组织禁用词') : ui('个人避用词') }}
        <textarea v-model="avoid" rows="4" :placeholder="ui('用顿号或换行分隔，最多 40 个')" />
      </label>
      <small>
        {{
          policy
            ? ui('适用于当前工作空间，提交、审核与排期发布都会重新检查。')
            : ui('偏好由本人管理，内网员工辅助写作时会使用读者、文风与避用词。')
        }}
      </small>
    </div>
    <div class="alert bad" v-if="issue" role="alert">{{ issue }}</div>
    <template #footer>
      <button @click="emit('close')">{{ ui('取消') }}</button>
      <button :disabled="busy || !v" class="primary" @click="save">{{ ui('保存') }}</button>
    </template>
  </Modal>
</template>
