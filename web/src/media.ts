import { ui, uiLabels } from './i18n'
import { api } from './api'
import type { Upload } from './ai'

export type Creation = { provider: string; voice?: string; confirm: boolean }
export const mediaStatus = (id: number) => api<Asset>('/ai/media/' + id)
export const kinds = uiLabels({
  image: '文生图',
  edit: '图像编辑',
  tts: '语音合成',
  stt: '语音转写',
  video: '视频',
  music: '音乐',
  model3d: '三维模型',
})
export const labels = uiLabels({
  queued: '排队中',
  submitting: '正在提交',
  polling: '生成中',
  failed: '未完成',
  uncertain: '待核对',
  denied: '权限已变更',
  cancelled: '已取消',
  succeeded: '已生成',
})
export type Kind = keyof typeof kinds
export interface Provider {
  alias: string
  name: string
  kind: Kind
  voices?: string[]
  daily: number
}
export interface Asset {
  id: number
  runId?: number
  provider: string
  prompt: string
  kind: Kind
  state: keyof typeof labels
  mime?: string
  detail?: string
  filename?: string
  size?: number
  revision: number
  createdAt: string
  expiredAt: string
  voice?: string
}
export const active = (x: Asset) => ['queued', 'submitting', 'polling'].includes(x.state)
const path = '/ai/media'
export function mediaList(before?: number, runId?: number) {
  const q = new URLSearchParams()
  if (before) q.set('before', String(before))
  if (runId) q.set('runId', String(runId))
  return api<{ providers: Provider[]; items: Asset[]; before: number }>(path + (q.size ? '?' + q : ''))
}
export function generate(req: {
  key: string
  prompt: string
  provider: string
  voice?: string
  runId?: number
  file?: Upload
  consent: boolean
}) {
  return api<Asset>(path, req)
}
export function removeMedia(item: Asset, remove: boolean) {
  return api(
    path + '/' + item.id + (remove ? '' : '/cancel'),
    { revision: item.revision },
    remove ? 'DELETE' : 'POST',
  )
}
export const getAsset = (item: Asset) => api<Blob>(path + '/' + item.id + '/file', undefined, 'GET', true)

export async function uploadData(file: Blob) {
  if (!file.size || file.size > 3 * 1024 * 1024) throw new Error(ui('文件大小应在 1 字节到 3 MiB 之间'))
  const bytes = new Uint8Array(await file.arrayBuffer())
  let raw = ''
  for (let i = 0; i < bytes.length; i += 8192) raw += String.fromCharCode(...bytes.subarray(i, i + 8192))
  return btoa(raw)
}
