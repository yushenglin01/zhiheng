import { api } from './api'
export interface WorkspacePolicy {
  sessionHosts?: string[]
  uploadTargets?: string[]
  wheels?: Record<string, string>
}
export interface Project {
  id: number
  name: string
  code: string
  revision: number
  lastRun: number
  files: Record<string, string>
  packages: Record<string, string>
}
export interface Lab {
  projects: (Omit<Project, 'files'> & { key: string; files: string[] })[]
  scripts: { name: string; key: string; file: string; source: string; sha256: string }[]
  session: boolean
  project: boolean
  upload: boolean
}
export const lab = {
  list: () => api<Lab>('/ai/lab'),
  project: (id: number) => api<Project>('/ai/lab/projects/' + id),
  save: ({ code, name, revision, files }: Project, reset: boolean, remove: boolean) =>
    api<Project>('/ai/lab/projects', { code, name, revision, files, reset, remove }),
  forget: (profile: string) => api('/ai/lab/forget', { profile }),
}
export function binaryString(bytes: Uint8Array) {
  let text = ''
  for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i + 8192))
  return btoa(text)
}
export function fromBase64(body: string) {
  return Uint8Array.from(atob(body), (c) => c.charCodeAt(0))
}
