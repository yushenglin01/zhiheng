<script setup lang="ts">
import { ui } from '../i18n'

import { Database, LoaderCircle, TriangleAlert } from '@lucide/vue'
import { useWorkspace } from '../stores/workspace'
const ws = useWorkspace()
defineProps<{ error?: string; busy?: boolean; text?: string }>()
</script>
<template>
  <div class="empty" :role="error ? 'alert' : 'status'">
    <LoaderCircle v-if="busy || (!text && !error && ws.publishing)" class="spin" />
    <TriangleAlert v-else-if="error" />
    <Database v-else />
    <span>
      {{
        error ||
        (busy
          ? ui('正在加载…')
          : text ||
            (ws.publishing
              ? ui('指标发布中，完成后将自动显示')
              : ui('还没有可用的指标，请先接入数据并发布指标。')))
      }}
    </span>
    <slot>
      <RouterLink
        v-if="!busy && !text && !error && !ws.publishing && ws.can('data:source:view')"
        to="/sources"
        class="btn primary"
      >
        {{ ui('管理数据源') }}
      </RouterLink>
    </slot>
  </div>
</template>
