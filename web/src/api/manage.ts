// SPDX-License-Identifier: AGPL-3.0-only

// Topic management, access tokens and the admin console
// (internal/api/native_topic_manage.go, native_tokens.go, native_users.go,
// native_console.go).

import { queryOptions, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import { keys, refetchLists } from './queries.ts'
import { BACKGROUND } from './spacing.ts'
import type {
  AccessEntry,
  AdminTopic,
  ConsoleSettings,
  Defaults,
  Grouping,
  LogFilter,
  LogPage,
  MessageSettings,
  NewToken,
  Overview,
  Person,
  Token,
  Topic,
  User,
  Visibility,
} from './types.ts'

export const manageKeys = {
  tokens: (topic?: string) => ['tokens', topic?.toLowerCase() ?? ''] as const,
  access: (topic: string) => ['access', topic.toLowerCase()] as const,
  people: ['admin', 'people'] as const,
  adminTopics: ['admin', 'topics'] as const,
  adminTokens: ['admin', 'tokens'] as const,
  overview: ['admin', 'overview'] as const,
  log: (f: LogFilter) => ['admin', 'log', f] as const,
  settings: ['admin', 'settings'] as const,
}

const enc = encodeURIComponent

// Tokens: the caller's own (Settings → Access tokens, Send to this topic).

export function useTokens(topic?: string) {
  return useQuery({
    queryKey: manageKeys.tokens(topic),
    queryFn: ({ signal }) => api<Token[]>(`/tokens${topic ? `?topic=${enc(topic)}` : ''}`, { signal }),
  })
}

/** After any token change: every token list, the console's and the user's own. */
function useTokensChanged() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: ['tokens'] })
    void qc.invalidateQueries({ queryKey: manageKeys.adminTokens })
    void qc.invalidateQueries({ queryKey: manageKeys.people })
  }
}

// A wrong current password answers 401 (a failed sign-in): shown in the
// form, never taken for the session's end.
export function useCreateToken() {
  const changed = useTokensChanged()
  return useMutation({ mutationFn: (t: NewToken) => api<Token>('/tokens', { method: 'POST', body: t, allow401: true }), onSuccess: changed })
}

export function useRenameToken() {
  const changed = useTokensChanged()
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) => api<Token>(`/tokens/${id}`, { method: 'PATCH', body: { name } }),
    onSuccess: changed,
  })
}

/** A token that can read needs the current password: { id, password }. */
export function useRotateToken() {
  const changed = useTokensChanged()
  return useMutation({
    mutationFn: (arg: number | { id: number; password: string }) =>
      typeof arg === 'number'
        ? api<Token>(`/tokens/${arg}/rotate`, { method: 'POST' })
        : api<Token>(`/tokens/${arg.id}/rotate`, { method: 'POST', body: { password: arg.password }, allow401: true }),
    onSuccess: changed,
  })
}

/** Revokes a token: the caller's own, or anyone's from the console. */
export function useRevokeToken(admin = false) {
  const changed = useTokensChanged()
  return useMutation({
    mutationFn: (id: number) => api<void>(admin ? `/admin/tokens/${id}` : `/tokens/${id}`, { method: 'DELETE' }),
    onSuccess: changed,
  })
}

// Topics: admins, and a topic's creator.

/** Keeps the topic's caches in step after a change. */
function useTopicChanged() {
  const qc = useQueryClient()
  return (t?: Topic) => {
    if (t) qc.setQueryData(keys.topic(t.name), t)
    void qc.invalidateQueries({ queryKey: ['topics'] })
    void qc.invalidateQueries({ queryKey: manageKeys.adminTopics })
  }
}

export type NewTopic = { name: string; display_name?: string; visibility?: Visibility; retention_days?: number }

export function useCreateTopic() {
  const changed = useTopicChanged()
  return useMutation({ mutationFn: (t: NewTopic) => api<Topic>('/topics', { method: 'POST', body: t }), onSuccess: changed })
}

/** grouping: RC7; sent only to a server that shows it (it refuses a field it does not know). */
export type TopicChange = { display_name?: string; visibility?: Visibility; retention_days?: number; grouping?: Grouping }

export function useUpdateTopic(name: string) {
  const changed = useTopicChanged()
  return useMutation({
    mutationFn: (c: TopicChange) => api<Topic>(`/topics/${enc(name)}`, { method: 'PATCH', body: c }),
    onSuccess: changed,
  })
}

export function useDeleteTopic(name: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<void>(`/topics/${enc(name)}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: keys.topic(name) })
      refetchLists(qc)
    },
  })
}

export function useTopicAccess(name: string, enabled: boolean) {
  return useQuery({
    queryKey: manageKeys.access(name),
    queryFn: ({ signal }) => api<AccessEntry[]>(`/topics/${enc(name)}/access`, { signal }),
    enabled,
  })
}

export function useSetGrant(topic: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ username, can_read, can_publish }: { username: string; can_read: boolean; can_publish: boolean }) =>
      can_read || can_publish
        ? api<unknown>(`/topics/${enc(topic)}/access/${enc(username)}`, { method: 'PUT', body: { can_read, can_publish } })
        : api<void>(`/topics/${enc(topic)}/access/${enc(username)}`, { method: 'DELETE' }),
    // Pending until the list is fresh, so a box does not flick back.
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: manageKeys.access(topic) }), qc.invalidateQueries({ queryKey: keys.topic(topic) })]),
  })
}

// People (admins only).

export function usePeople(enabled = true) {
  return useQuery({ queryKey: manageKeys.people, queryFn: ({ signal }) => api<Person[]>('/users', { signal }), enabled })
}

export type NewPerson = { username: string; display_name: string; role: 'admin' | 'member'; can_create_topics: boolean; password: string }

export function useCreatePerson() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (p: NewPerson) => api<User>('/users', { method: 'POST', body: p }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: manageKeys.people }),
  })
}

export type PersonChange = { display_name?: string; role?: 'admin' | 'member'; can_create_topics?: boolean; disabled?: boolean; password?: string }

export function useUpdatePerson() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, change }: { id: number; change: PersonChange }) => api<User>(`/users/${id}`, { method: 'PATCH', body: change }),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: manageKeys.people })
      void qc.invalidateQueries({ queryKey: keys.me })
    },
  })
}

export function useDeletePerson() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => api<void>(`/users/${id}`, { method: 'DELETE' }),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: manageKeys.people })
      void qc.invalidateQueries({ queryKey: manageKeys.adminTokens })
    },
  })
}

export function useSignOutEverywhere() {
  return useMutation({ mutationFn: (id: number) => api<void>(`/users/${id}/sessions/revoke`, { method: 'POST' }) })
}

// The console's other sections.

export const overviewQuery = (enabled = true, background = false) =>
  queryOptions({ queryKey: manageKeys.overview, queryFn: ({ signal }) => api<Overview>('/admin/overview', { signal }), enabled, meta: background ? BACKGROUND : undefined })

/** Admin → Overview; enabled false asks nothing (a page that only some admins' views need); background: only a part of it is shown (Help's version). */
export function useOverview(enabled = true, background = false) {
  return useQuery(overviewQuery(enabled, background))
}

export function useAdminTopics() {
  return useQuery({ queryKey: manageKeys.adminTopics, queryFn: ({ signal }) => api<AdminTopic[]>('/admin/topics', { signal }) })
}

export function useAdminTokens() {
  return useQuery({ queryKey: manageKeys.adminTokens, queryFn: ({ signal }) => api<Token[]>('/admin/tokens', { signal }) })
}

export function logParams(f: LogFilter, before: string): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(f)) if (v) p.set(k, v)
  if (before) p.set('before', before)
  return p.toString()
}

export function useDeliveryLog(f: LogFilter) {
  return useInfiniteQuery({
    queryKey: manageKeys.log(f),
    queryFn: ({ pageParam, signal }) => api<LogPage>(`/admin/deliveries?${logParams(f, pageParam)}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
}

export function useConsoleSettings() {
  return useQuery({ queryKey: manageKeys.settings, queryFn: ({ signal }) => api<ConsoleSettings>('/admin/settings', { signal }) })
}

export function useSaveConsoleSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (b: {
      defaults?: Defaults
      rate_limits?: Record<string, string>
      messages?: MessageSettings
      sign_in?: { lock_after: number }
      https?: { on: boolean }
    }) =>
      api<ConsoleSettings>('/admin/settings', { method: 'PATCH', body: b }),
    onSuccess: (s) => qc.setQueryData(manageKeys.settings, s),
  })
}
