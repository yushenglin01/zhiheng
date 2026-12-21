<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, onBeforeUnmount, watch } from 'vue'
import { LoaderCircle, Paperclip } from '@lucide/vue'
import { active, kinds, labels, mediaStatus, removeMedia, getAsset, type Asset } from '../../media'
import { message, confirmAction } from '../../api'
import type { Run } from '../../ai'
import { useWorkspace } from '../../stores/workspace'
import MediaPreview from './MediaPreview.vue'
const props = defineProps<{ run: Run }>()
const ws = useWorkspace()
const asset = ref<Asset>(),
  error = ref(''),
  image = ref(''),
  preview = ref(false)
const status = computed(
  () =>
    error.value ||
    props.run.artifactError ||
    (asset.value
      ? labels[asset.value.state]
      : ['failed', 'cancelled', 'denied', 'rejected'].includes(props.run.state)
        ? '本轮未生成作品'
        : props.run.state === 'pending'
          ? '等待审批'
          : '正在拟定创作内容'),
)
const pending = computed(
  () =>
    !error.value &&
    !props.run.artifactError &&
    (asset.value
      ? active(asset.value)
      : !['failed', 'cancelled', 'denied', 'rejected'].includes(props.run.state)),
)
let timer = 0,
  version = 0
function clear() {
  window.clearTimeout(timer)
  version++
  if (image.value) URL.revokeObjectURL(image.value)
  image.value = ''
  preview.value = false
}
async function reload() {
  const id = props.run.artifactId,
    token = ++version
  window.clearTimeout(timer)
  if (!id) return
  error.value = ''
  try {
    const item = await mediaStatus(id)
    if (token !== version) return
    if (item.runId !== props.run.id || item.kind !== props.run.artifactKind)
      throw Error(ui('作品与本轮不匹配。'))
    asset.value = item
    if (active(item)) timer = window.setTimeout(reload, 1800)
    else if (item.state === 'succeeded' && item.mime?.startsWith('image/') && ws.can('ai:media:export')) {
      const raw = await getAsset(item)
      if (token === version) {
        if (image.value) URL.revokeObjectURL(image.value)
        image.value = URL.createObjectURL(raw)
      }
    }
  } catch (e) {
    if (token === version) error.value = message(e)
  }
}
watch(
  () => props.run.artifactId,
  () => {
    clear()
    asset.value = undefined
    void reload()
  },
  { immediate: true },
)
onBeforeUnmount(clear)
async function cancel() {
  const v = asset.value
  if (!v || !(await confirmAction(ui('将停止等待这份作品，已提交的服务可能仍会计费。'), ui('取消创作'))))
    return
  try {
    await removeMedia(v, false)
    await reload()
  } catch (e) {
    error.value = message(e)
  }
}
</script>
<template>
  <section class="chat-artifact stack tight" :aria-label="ui('本轮作品')" aria-live="polite">
    <div class="row wrap">
      <LoaderCircle v-if="pending" class="spin" />
      <Paperclip v-else />
      <strong>{{ run.artifactKind ? kinds[run.artifactKind] : ui('作品') }}</strong>
      <span class="tag" :class="{ positive: asset?.state === 'succeeded' && !error }">{{ status }}</span>
      <small v-if="asset">#{{ asset.id }}</small>
      <button class="flat" @click="reload" v-if="error">{{ ui('刷新作品') }}</button>
      <button class="flat" v-if="asset && active(asset) && ws.can('ai:media:generate')" @click="cancel">
        {{ ui('取消创作') }}
      </button>
    </div>
    <small v-if="asset?.detail">{{ asset.detail }}</small>
    <template v-if="asset?.state === 'succeeded' && ws.can('ai:media:export')">
      <img v-if="image" :src="image" :alt="ui('本轮生成的图片')" />
      <button class="flat" @click="preview = true">{{ ui('预览及下载 · {0}', asset.filename) }}</button>
      <MediaPreview v-if="preview" :item="asset" @close="preview = false" />
    </template>
  </section>
</template>
<style scoped>
.chat-artifact {
  padding: 14px 16px;
  border-radius: 14px;
  border: 1px solid var(--line);
  background: var(--faint);
  max-width: 580px;
  align-items: flex-start;
  overflow-wrap: anywhere;
}
.chat-artifact img {
  max-width: 100%;
  max-height: 300px;
  border-radius: 9px;
  object-fit: contain;
}
.chat-artifact svg {
  width: 18px;
  color: var(--brand);
}
.chat-artifact button {
  white-space: normal;
  overflow-wrap: anywhere;
  max-width: 100%;
}
</style>
