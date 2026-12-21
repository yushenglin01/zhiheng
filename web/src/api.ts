import { ui } from './i18n'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
const client = axios.create({ baseURL: '/api', timeout: 75000 })
const spaceKey = 'zh-workspace'
function selectedSpace() {
  try {
    const value = sessionStorage.getItem(spaceKey)
    return value && /^[1-8]$/.test(value) ? Number(value) : 0
  } catch {
    return 0
  }
}
let spaceId = selectedSpace()
// Authorization popups select a space for this page only, without mutating the caller's tab.
export function selectPortalSpace(id: number) {
  if (!Number.isInteger(id) || id < 0 || id > 8) throw new Error(ui('无效的工作空间'))
  spaceId = id
}
export function workspacePath() {
  return spaceId ? '/api/w/' + spaceId : '/api'
}
export function inWorkspace() {
  return spaceId > 0
}
export function forgetSpace() {
  spaceId = 0
  try {
    sessionStorage.removeItem(spaceKey)
  } catch {
    /* storage disabled */
  }
}
export function enterSpace(id: number) {
  if (!Number.isInteger(id) || id < 0 || id > 8) throw new Error(ui('空间编号无效'))
  if (id) sessionStorage.setItem(spaceKey, String(id))
  else forgetSpace()
  setSession('')
  location.replace('/')
}
export function scopeRequest(path: string) {
  if (!spaceId || /^\/(?:workspaces|sso|login|logout|password)(?:\/|\?|$)/.test(path)) return path
  return '/w/' + spaceId + path
}
let csrf = ''
let generation = 0
export function setSession(token: string) {
  csrf = token
  generation++
}
export class ApiError extends Error {
  constructor(
    message: string,
    public status = 0,
    public requestId = '',
  ) {
    super(message)
  }
}
export async function api<T>(
  path: string,
  data?: unknown,
  method = data === undefined ? 'GET' : 'POST',
  download = false,
): Promise<T> {
  const current = generation
  try {
    const resp = await client.request({
      url: scopeRequest(path),
      method,
      data,
      headers: { 'X-CSRF-Token': csrf, 'Content-Type': 'application/json' },
      responseType: download ? 'blob' : 'json',
    })
    if (current !== generation) throw new ApiError(ui('已切换账号，忽略旧请求'), 409)
    if (path === '/login' || path === '/logout') forgetSpace()
    return resp.data as T
  } catch (err) {
    if (err instanceof ApiError) throw err
    if (axios.isAxiosError(err)) {
      if (current === generation && err.response?.status === 401 && path != '/login')
        window.dispatchEvent(new Event('zh:signedout'))
      let detail = err.response?.data
      if (detail instanceof Blob) {
        try {
          detail = JSON.parse(await detail.text())
        } catch {
          detail = {}
        }
      }
      throw new ApiError(
        detail?.error ||
          (err.code === 'ECONNABORTED' ? ui('请求超时，请检查服务状态') : ui('无法连接平台，请稍后重试')),
        err.response?.status,
        detail?.requestId,
      )
    }
    throw err
  }
}
export const message = (e: unknown) => ui(e instanceof Error ? e.message : '请求失败')
export function notifyError(e: unknown) {
  ElMessage.error(
    message(e) + (e instanceof ApiError && e.status >= 500 && e.requestId ? ' · ' + e.requestId : ''),
  )
}
export const success = (msg: string) => ElMessage.success(msg)
export async function confirmAction(text: string, action = ui('确认')) {
  try {
    // All elements outside a native modal are inert, including overlays.
    const modal =
      document.activeElement?.closest('dialog[open]') ??
      Array.from(document.querySelectorAll('dialog[open]')).at(-1)
    await ElMessageBox.confirm(text, action, {
      appendTo: modal instanceof HTMLElement ? modal : document.body,
      confirmButtonText: action,
      cancelButtonText: ui('取消'),
      type: 'warning',
      closeOnClickModal: false,
    })
    return true
  } catch {
    return false
  }
}
export async function downloadCSV(data: unknown, pivot = false) {
  const blob = await api<Blob>(pivot ? '/pivot' : '/query', data, 'POST', true)
  saveDownload(blob, pivot ? '知衡-透视表.csv' : '知衡-分析结果.csv')
}
export function saveDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
