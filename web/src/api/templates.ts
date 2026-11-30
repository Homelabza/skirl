// SPDX-License-Identifier: AGPL-3.0-only

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'

// Message templates (docs/specs/M6c.md, sections 3 and 4).

export type TemplateEvent = { id: string; label: string; default: boolean }
export type TemplateAction = { label: string; url: string }
export type Reply = '' | 'json' | 'ok' | 'empty'

/** A template's parts; null is a part not set. */
export type TemplateParts = {
  title: string | null
  message: string | null
  priority: string | null
  tags: string | null
  click: string | null
  sequence_id: string | null
  event: string | null
  actions: TemplateAction[]
  events: TemplateEvent[]
  reply: Reply
}

export type Template = TemplateParts & {
  name: string
  builtin: boolean
  replaced?: boolean
  custom: boolean
  replaces?: boolean
  aliases?: string[]
  source?: string
  updated_at?: number
  updated_by?: string
}

/** What "Send to this topic" needs: names and events, no text. */
export type TemplateName = { name: string; builtin: boolean; aliases?: string[]; events: TemplateEvent[] }

export type Preview = {
  dropped: boolean
  event?: string
  title: string
  message: string
  priority: number
  tags: string[]
  emoji: { tag: string; char: string }[]
  click?: string
  sequence_id?: string
  actions: TemplateAction[]
  error?: { code: number; message: string; line?: number; column?: number }
}

export type PreviewInput = TemplateParts & { body: unknown; headers: Record<string, string>; events_param: string }

/** A template the upgrade renamed: auto and forgejo always mean generic and gitea (docs/specs/T4.md, item 4). */
export type TemplateRename = { from: string; to: string }

/** GET /admin/templates: every template, and the renames noted until an admin dismisses them. */
export type TemplateList = { templates: Template[]; renamed?: TemplateRename[] }

const keys = { all: ['admin', 'templates'] as const, names: ['templates'] as const }

const listTemplates = ({ signal }: { signal: AbortSignal }) => api<TemplateList>('/admin/templates', { signal })

export function useTemplates(enabled = true) {
  return useQuery({ queryKey: keys.all, queryFn: listTemplates, select: (r) => r.templates, enabled })
}

export function useTemplateRenames() {
  return useQuery({ queryKey: keys.all, queryFn: listTemplates, select: (r) => r.renamed ?? [] })
}

/** Takes the note of the renames away, for every admin. */
export function useDismissRenames() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<void>('/admin/templates/renamed/dismiss', { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.all }),
  })
}

export function useTemplateNames(enabled = true) {
  return useQuery({
    queryKey: keys.names,
    queryFn: ({ signal }) => api<{ templates: TemplateName[] }>('/templates', { signal }).then((r) => r.templates),
    enabled,
    staleTime: 60_000,
  })
}

export function useSaveTemplate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ name, parts }: { name: string; parts: TemplateParts }) => api<Template>(`/admin/templates/${encodeURIComponent(name)}`, { method: 'PUT', body: parts }),
    onSuccess: () => Promise.all([qc.invalidateQueries({ queryKey: keys.all }), qc.invalidateQueries({ queryKey: keys.names })]),
  })
}

export function useDeleteTemplate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => api<void>(`/admin/templates/${encodeURIComponent(name)}`, { method: 'DELETE' }),
    onSuccess: () => Promise.all([qc.invalidateQueries({ queryKey: keys.all }), qc.invalidateQueries({ queryKey: keys.names })]),
  })
}

export function previewTemplate(input: PreviewInput, signal?: AbortSignal) {
  return api<Preview>('/admin/templates/preview', { method: 'POST', body: input, signal })
}

export const EMPTY_PARTS: TemplateParts = {
  title: null,
  message: '',
  priority: null,
  tags: null,
  click: null,
  sequence_id: null,
  event: null,
  actions: [],
  events: [],
  reply: '',
}

/** A template's own parts, without its listing fields. */
export function partsOf(t: TemplateParts): TemplateParts {
  return {
    title: t.title,
    message: t.message,
    priority: t.priority,
    tags: t.tags,
    click: t.click,
    sequence_id: t.sequence_id,
    event: t.event,
    actions: t.actions.map((a) => ({ ...a })),
    events: t.events.map((e) => ({ ...e })),
    reply: t.reply,
  }
}
