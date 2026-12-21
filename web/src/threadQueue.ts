import { computed, ref, watch, onScopeDispose, type Ref } from 'vue'
import { api, message } from './api'
import { key, waiting, type RunDetail, type ThreadPage } from './ai'
interface Followup {
  id: number
  state: 'waiting' | 'blocked'
  question: string
}
export function useThreadQueue(
  turns: Ref<RunDetail[]>,
  draft: Ref<string>,
  issue: Ref<string>,
  follow: (id: number) => void,
) {
  const last = computed(() => turns.value.at(-1)?.run)
  const rows = ref<Followup[]>([]),
    busy = ref(false)
  const active = computed(() => rows.value.some((v) => v.state === 'waiting'))
  const path = computed(() => '/ai/threads/' + last.value?.threadId)
  let timer = 0,
    token = 0,
    request: { key: string; question: string; anchorId: number } | undefined
  function reset() {
    token++
    clearTimeout(timer)
    rows.value = []
    busy.value = false
    request = undefined
  }
  async function load() {
    const id = last.value?.id,
      src = path.value,
      t = ++token
    clearTimeout(timer)
    if (!id || !last.value?.threadId || !['chat', 'data'].includes(last.value.kind)) return
    try {
      const q = await api<{ latest: number; items: Followup[] }>(src + '/queue')
      if (t !== token || id !== last.value?.id) return
      rows.value = q.items
      if (q.latest > id) {
        const v = await api<ThreadPage>(src)
        if (t !== token || id !== last.value?.id) return
        const newer = v.items.filter((x) => x.run.id > id)
        if (newer.length) {
          const previous = v.items.find((x) => x.run.id === id)
          if (previous) turns.value.splice(-1, 1, previous)
          turns.value.push(...newer)
          const end = newer.at(-1)!
          if (waiting(end.run)) follow(end.run.id)
          return
        }
      }
      if (active.value && !waiting(last.value)) timer = window.setTimeout(load, 900)
    } catch (e) {
      if (t === token) issue.value = message(e)
    }
  }
  watch(
    () => [last.value?.threadId, last.value?.id, last.value && waiting(last.value)] as const,
    (n, p) => {
      if (n[0] !== p?.[0]) reset()
      if (n[0] && (n[1] !== p?.[1] || n[2] !== p?.[2])) void load()
    },
  )
  onScopeDispose(reset)
  async function enqueue() {
    const anchorId = last.value?.id,
      question = draft.value.trim(),
      src = path.value
    if (!anchorId || !question || busy.value || !last.value?.threadId) return
    if (request?.anchorId !== anchorId || request.question !== question)
      request = { key: key(), question, anchorId }
    busy.value = true
    try {
      await api(src + '/queue', request)
      if (src !== path.value) return
      request = undefined
      if (draft.value.trim() === question) draft.value = ''
      issue.value = ''
      await load()
    } catch (e) {
      if (src === path.value) issue.value = message(e)
    } finally {
      if (src === path.value) busy.value = false
    }
  }
  async function cancel(id: number) {
    if (busy.value) return
    busy.value = true
    try {
      await api(path.value + '/queue', { id }, 'DELETE')
      await load()
    } catch (e) {
      issue.value = message(e)
    } finally {
      busy.value = false
    }
  }
  return { rows, active, busy, enqueue, cancel }
}
