<script setup lang="ts">
import { ui } from '../../i18n'

import { computed, ref, watch } from 'vue'
import { Palette, X } from '@lucide/vue'
import { kinds, type Creation, type Provider } from '../../media'
const props = defineProps<{ providers: Provider[]; disabled: boolean }>()
const choice = defineModel<Creation>()
const options = computed(() => props.providers.filter((t) => t.kind !== 'stt'))
const alias = ref('')
const selected = computed(() => options.value.find((t) => t.alias === alias.value))
function choose() {
  const target = selected.value
  choice.value = target ? { provider: target.alias, voice: target.voices?.[0], confirm: false } : undefined
}
function toggle() {
  alias.value = choice.value ? '' : options.value[0]?.alias || ''
  choose()
}
watch(choice, (v) => {
  if (!v) alias.value = ''
})
</script>
<template>
  <div v-if="options.length" class="row wrap tight creation">
    <button class="flat" :class="{ on: choice }" :disabled="disabled" @click="toggle">
      <Palette />
      {{ ui('本轮创作') }}
      <X v-if="choice" />
    </button>
    <template v-if="choice">
      <select :aria-label="ui('本轮创作服务')" v-model="alias" :disabled="disabled" @change="choose">
        <option v-for="v in options" :key="v.alias" :value="v.alias">
          {{ kinds[v.kind] }} · {{ v.name }}
        </option>
      </select>
      <select
        v-if="selected?.kind === 'tts'"
        v-model="choice.voice"
        :aria-label="ui('创作音色')"
        :disabled="disabled"
      >
        <option v-for="v in selected.voices" :key="v">{{ v }}</option>
      </select>
      <small>
        {{
          ui('{0}员工先拟稿，作品随后出现在同一轮。', selected?.kind === 'edit' ? ui('另附一张原图。') : '')
        }}
      </small>
    </template>
  </div>
</template>
<style scoped>
.on {
  color: var(--brand);
  background: var(--tint);
}
.creation select {
  max-width: 100%;
  width: auto;
  font-size: 13px;
  padding-block: 4px;
}
</style>
