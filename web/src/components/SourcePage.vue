<script setup lang="ts">
import { ui } from '../i18n'

import { computed, ref, watch } from 'vue'
import { api, message } from '../api'
import Modal from './Modal.vue'
const props = defineProps<{
  id: number | string
  revision: number
  page: number
  max?: number
  paragraph?: number
  title: string
}>()
defineEmits<{ close: [] }>()
interface Page {
  body: string
  page: number
  raster?: string
  mime?: string
  source?: string
}
const current = ref(props.page),
  data = ref<Page>(),
  error = ref('')
const src = computed(() =>
  data.value?.raster && ['image/png', 'image/jpeg'].includes(data.value.mime || '')
    ? 'data:' + data.value.mime + ';base64,' + data.value.raster
    : '',
)
let seq = 0
watch(
  current,
  async (num) => {
    const request = ++seq
    data.value = undefined
    error.value = ''
    try {
      const d = await api<Page>(
        '/documents/' + props.id + '/page?page=' + num + '&revision=' + props.revision,
      )
      if (request === seq) data.value = d
    } catch (e) {
      if (request === seq) error.value = message(e)
    }
  },
  { immediate: true },
)
</script>
<template>
  <Modal :title="ui('核对原文')" wide @close="$emit('close')">
    <div class="stack">
      <div class="spread wrap">
        <h3 class="break">{{ title }}</h3>
        <span class="tag">
          {{
            ui(
              'v{0} · 第 {1} 页{2}',
              revision,
              current,
              current === page && paragraph ? ui(' · 第 ') + paragraph + ui(' 段起') : '',
            )
          }}
        </span>
      </div>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
      <template v-else-if="data">
        <img v-if="src" :src="src" :alt="title + ui(' 第 ') + current + ui(' 页原图')" />
        <div class="break text">
          <template v-for="(line, n) in data.body.split('\n')" :key="n">
            <mark v-if="current === page && paragraph === n + 1">{{ line }}</mark>
            <template v-else>{{ line }}</template>
            {{ '\n' }}
          </template>
        </div>
      </template>
      <p role="status" v-else>{{ ui('正在读取原文…') }}</p>
    </div>
    <template #footer>
      <template v-if="max && max > 1">
        <button :disabled="current === 1" @click="current--">{{ ui('上一页') }}</button>
        <button :disabled="current >= max" @click="current++">{{ ui('下一页') }}</button>
      </template>
      <button @click="$emit('close')">{{ ui('关闭原文') }}</button>
    </template>
  </Modal>
</template>
<style scoped>
img {
  max-width: 100%;
  margin: auto;
  display: block;
  border: 1px solid var(--line);
}
.text {
  line-height: 1.85;
  white-space: pre-wrap;
}
mark {
  color: inherit;
  background: var(--amber-wash, #fef0b7);
}
</style>
