import { api } from './api'
export interface GrowthOptions {
  revision: number
  recall: boolean
  teamRecall: boolean
  learn: boolean
  learnSince?: string
}
export type NoteScope = 'personal' | 'global' | 'team'
export interface LongNote {
  id: number
  revision: number
  scope: NoteScope
  teamId?: number
  teamRevision?: number
  keyword: string
  body: string
  editable: boolean
  expiresAt?: string
  recalls: number
}
export interface Learned {
  id: number
  revision: number
  agentId: number
  agentName: string
  name: string
  prompt: string
  firstRun: number
  secondRun: number
  studyRun: number
  pattern: string
  state: 'generating' | 'active' | 'disabled' | 'failed'
  uses: number
}
export interface Growth {
  options: GrowthOptions
  notes: LongNote[]
  skills: Learned[]
  teams: { id: number; name: string; revision: number; write: boolean }[]
  evolve: boolean
  memory: boolean
  publish: boolean
}
export const growth = {
  hub: () => api<Growth>('/ai/growth'),
  options: ({ revision, recall, teamRecall, learn }: GrowthOptions) =>
    api('/ai/growth/options', { revision, recall, teamRecall, learn }),
  note: (
    { id, revision, scope, teamId, teamRevision, keyword, body }: LongNote,
    days: number,
    remove = false,
  ) => api('/ai/growth/notes', { id, revision, scope, teamId, teamRevision, keyword, body, days, remove }),
  action: ({ id, revision }: Learned, action: 'active' | 'disabled' | 'removed') =>
    api('/ai/growth/skills/' + id, { revision, action }),
}
