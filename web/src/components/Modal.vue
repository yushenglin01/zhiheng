<script setup lang="ts">
import { ui } from '../i18n'

import { onMounted, ref, onBeforeUnmount } from 'vue'
import { X } from '@lucide/vue'
defineProps<{ title: string; wide?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const el = ref<HTMLDialogElement>()
onMounted(() => el.value?.showModal())
onBeforeUnmount(() => el.value?.close())
function closeByEscape() {
  if (!el.value?.querySelector('.el-message-box')) emit('close')
}
</script>
<template>
  <Teleport to="body">
    <dialog ref="el" :aria-label="title" :class="['modal', { wide }]" @cancel.prevent="closeByEscape">
      <div class="modal-header">
        <h2>{{ title }}</h2>
        <button class="icon" :aria-label="ui('关闭')" @click="emit('close')"><X /></button>
      </div>
      <div class="modal-body"><slot /></div>
      <div v-if="$slots.footer" class="modal-footer"><slot name="footer" /></div>
    </dialog>
  </Teleport>
</template>
