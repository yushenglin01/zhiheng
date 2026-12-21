import { uiLabels } from './i18n'
import { onBeforeUnmount, ref, watch } from 'vue'
import { api, message } from './api'
import { boards, type Board } from './boards'
import { plansPath } from './plans'
import { goalsPath } from './goals'

export type Mode = Board['kind']
export const activities = uiLabels({ team: '团队任务', plan: '临时委派', goal: '持续目标' })
export interface Activity extends Pick<
  Board,
  'id' | 'updatedAt' | 'createdAt' | 'revision' | 'kind' | 'state' | 'parentRunId'
> {
  title?: string
  done: number
  total: number
  mine?: boolean
  pending: { agent: string; agentId: number; step: number; state: string }[]
}
export function boardLink(x: Pick<Activity, 'kind' | 'id'>) {
  return x.kind === 'team' ? '/teams?run=' + x.id : '/' + x.kind + 's?id=' + x.id
}
export function boardClient(kind: Mode) {
  return boards(kind === 'goal' ? goalsPath : kind === 'plan' ? plansPath : undefined)
}
export function finished(state: string) {
  return ['completed', 'expired', 'cancelled', 'denied'].includes(state)
}
export function useActivity(source: () => string) {
  const rows = ref<Activity[]>([]),
    error = ref('')
  let timer = 0,
    version = 0
  function stop() {
    window.clearTimeout(timer)
    version++
  }
  async function reload() {
    stop()
    const path = source(),
      v = version
    if (!path) return
    try {
      const res = await api<Activity[]>(path)
      if (v !== version) return
      rows.value = res
      error.value = ''
      if (res.some((x) => !finished(x.state))) timer = window.setTimeout(reload, 3300)
    } catch (e) {
      if (v !== version) return
      rows.value = []
      error.value = message(e)
    }
  }
  watch(
    source,
    () => {
      rows.value = []
      error.value = ''
      void reload()
    },
    { immediate: true },
  )
  onBeforeUnmount(stop)
  return { rows, error, reload }
}
