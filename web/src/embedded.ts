export interface Site {
  alias: string
  name: string
  origin: string
  spaceId: number
}
export interface Grant {
  id: number
  alias: string
  active: boolean
  agentId: number
  skillId: number
  sourceId?: number
  createdAt: string
  expiresAt: string
  revokedAt?: string
}
export interface Registry {
  sites: Site[]
  grants: Grant[]
}
export interface Permission {
  token: string
  agent: string
  skill: string
  kind: 'data' | 'chat' | 'knowledge' | 'tool'
  id: number
  attachments?: boolean
  reviews?: boolean
  params?: Record<string, import('./ai').ToolParam>
  expiresAt: string
}
export const siteId = /^[a-z][a-z0-9_]{1,40}$/
export const widgetPath = '/embedded-chat/'
export const approvalPath = '/authorize-chat'
export const endpoint = '/ai/embeds'
export function snippet(origin: string, alias: string) {
  return '<script defer src="' + origin + '/zh-chat.js" data-site="' + alias + '"><' + '/script>'
}
export function sender(
  event: MessageEvent,
  source: Window | null,
  origin: string,
  type: string,
  site: string,
  nonce: string,
) {
  return (
    !!source &&
    event.origin === origin &&
    event.source === source &&
    event.data?.type === type &&
    event.data.site === site &&
    event.data.nonce === nonce
  )
}
