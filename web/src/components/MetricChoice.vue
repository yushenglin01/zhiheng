<script setup lang="ts">
import type { Clarification } from '../bi'
defineProps<{ question: Clarification }>()
defineEmits<{ choose: [key: string] }>()
</script>
<template>
  <div class="choose-term stack tight" aria-live="polite">
    <h3>{{ question.prompt }}</h3>
    <div class="actions">
      <button type="button" v-for="o in question.options" :key="o.key" @click="$emit('choose', o.key)">
        <span>
          {{ o.name }}
          <template v-if="o.unit">（{{ o.unit }}）</template>
          <small v-if="o.note">{{ o.note }}</small>
        </span>
      </button>
    </div>
  </div>
</template>
<style scoped>
.choose-term {
  background: var(--tint);
  padding: 15px;
  border-radius: 10px;
  color: var(--ink);
}
.choose-term button {
  height: auto;
  white-space: normal;
  text-align: left;
  min-width: 0;
  overflow-wrap: anywhere;
}
.choose-term small {
  display: block;
  font-weight: 400;
  margin-top: 3px;
}
</style>
