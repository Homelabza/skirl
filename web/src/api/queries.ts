// SPDX-License-Identifier: AGPL-3.0-only

// Server state lives in TanStack Query. These hooks are the only way the
// screens read or change it; the event stream (events.ts) updates the same
// caches.

import {
  infiniteQueryOptions,
  type QueryClient,
  type QueryKey,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { api } from './client.ts'
import { refetchSpaced } from './spacing.ts'
import {
  applyCountToTopics,
  applyReadToPages,
  type CountChange,
  filterParams,
  hasMessage,
  insertMessage,
  matchesFilter,
  type MessageFilter,
  newMessageCountChange,
  normalizeFilter,
  otherVersion,
  type Pages,
  readCountChange,
  removeSequence,
} from './cache.ts'
import type { Message, MessagePage, ReadEvent, SequenceEvent, SetupState, Token, Topic, User } from './types.ts'

export const keys = {
  setup: ['setup'] as const,
  me: ['me'] as const,
  topics: ['topics'] as const,
  topic: (name: string) => ['topic', name.toLowerCase()] as const,
  messages: (f: MessageFilter) => ['messages', normalizeFilter(f)] as const,
  message: (id: string) => ['message', id] as const,
}

// Each hook's query, also for the burst model (api/burst.test.ts), which
// mounts the queries a page mounts.

export const setupQuery = () => queryOptions({ queryKey: keys.setup, queryFn: ({ signal }) => api<SetupState>('/setup/state', { signal }), staleTime: 30_000 })

export function useSetupState() {
  return useQuery(setupQuery())
}

export const meQuery = () => queryOptions({ queryKey: keys.me, queryFn: ({ signal }) => api<User>('/auth/me', { signal }), staleTime: 60_000, retry: false })

/** The signed-in user. A 401 goes to /login through the client. */
export function useMe() {
  return useQuery(meQuery())
}

export const topicsQuery = () => queryOptions({ queryKey: keys.topics, queryFn: ({ signal }) => api<Topic[]>('/topics', { signal }) })

export function useTopics() {
  return useQuery(topicsQuery())
}

export const topicQuery = (name: string) =>
  queryOptions({
    queryKey: keys.topic(name),
    queryFn: ({ signal }) => api<Topic>(`/topics/${encodeURIComponent(name)}`, { signal }),
    retry: false,
  })

export function useTopic(name: string) {
  return useQuery(topicQuery(name))
}

export const messagesQuery = (f: MessageFilter, enabled = true) => {
  const filter = normalizeFilter(f)
  return infiniteQueryOptions({
    queryKey: keys.messages(filter),
    queryFn: ({ pageParam, signal }) => api<MessagePage>(`/messages?${filterParams(filter, pageParam)}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled,
  })
}

export function useMessages(f: MessageFilter, enabled = true) {
  return useInfiniteQuery(messagesQuery(f, enabled))
}

export function useMessage(id: string, enabled = true) {
  return useQuery({ queryKey: keys.message(id), queryFn: ({ signal }) => api<Message>(`/messages/${encodeURIComponent(id)}`, { signal }), retry: false, enabled })
}

// Cache updates shared by the event stream and the user's own actions.

function messageLists(qc: QueryClient): [QueryKey, Pages | undefined][] {
  return qc.getQueriesData<Pages>({ queryKey: ['messages'] })
}

function findCached(qc: QueryClient, id: string): Message | undefined {
  for (const [, data] of messageLists(qc)) {
    const m = hasMessage(data, id)
    if (m) return m
  }
  return qc.getQueryData<Message>(keys.message(id))
}

type Op = (d: Pages | undefined) => Pages | undefined

/**
 * Live changes made to a message list while a fetch of it was under way,
 * by query: that fetch was asked before them, and its answer would replace
 * the list without them. They are applied again to its answer, so a live
 * message is never asked for again (docs/specs/RC6.md: under a burst every
 * message did that, three requests each). Seen in CI before: a "topics"
 * event refetches while the next message arrives; a list's first load
 * answers after a message came live.
 */
const replays = new WeakMap<QueryClient, Map<string, Op[]>>()

function replaying(qc: QueryClient): Map<string, Op[]> {
  const known = replays.get(qc)
  if (known) return known
  const waiting = new Map<string, Op[]>()
  replays.set(qc, waiting)
  qc.getQueryCache().subscribe((e) => {
    if (e.type !== 'updated') return
    const ops = waiting.get(e.query.queryHash)
    if (!ops) return
    const a = e.action
    if (a.type === 'success' && !a.manual) {
      waiting.delete(e.query.queryHash)
      qc.setQueryData<Pages>(e.query.queryKey, (d) => ops.reduce((x, op) => op(x), d))
    } else if (a.type === 'error' || (a.type === 'setState' && e.query.state.fetchStatus === 'idle')) {
      waiting.delete(e.query.queryHash) // failed or cancelled: the list shown has them
    }
  })
  return waiting
}

/** A live change to every message list it concerns, now and to the answer of a fetch under way. */
function toLists(qc: QueryClient, opFor: (f: MessageFilter) => Op | null) {
  const waiting = replaying(qc)
  for (const q of qc.getQueryCache().findAll({ queryKey: ['messages'] })) {
    const op = opFor((q.queryKey[1] ?? {}) as MessageFilter)
    if (!op) continue
    qc.setQueryData<Pages>(q.queryKey, op)
    if (q.state.fetchStatus !== 'idle') waiting.set(q.queryHash, [...(waiting.get(q.queryHash) ?? []), op])
  }
}

function bumpCounts(qc: QueryClient, topic: string, c: CountChange) {
  qc.setQueryData<Topic[]>(keys.topics, (ts) => applyCountToTopics(ts, topic, c))
  qc.setQueryData<Topic>(keys.topic(topic), (t) => (t ? applyCountToTopics([t], topic, c)?.[0] : t))
}

// Messages already counted, so a message seen both in the compose answer
// and on the stream is counted once.
const counted = new Set<string>()

/** The counts, as the server has them (spaced). */
function refetchCounts(qc: QueryClient) {
  refetchSpaced(qc, { queryKey: ['topics'] })
  refetchSpaced(qc, { queryKey: ['topic'] })
}

/**
 * A new message: into every list it belongs to, and into the counts. An
 * update of a sequence replaces the version shown, and unread follows the
 * newest: the one it replaces no longer counts.
 */
export function ingestMessage(qc: QueryClient, m: Message) {
  const known = counted.has(m.id) || findCached(qc, m.id) !== undefined
  let prev: Message | undefined
  for (const [, data] of messageLists(qc)) prev ??= otherVersion(data, m)
  toLists(qc, (f) => (matchesFilter(m, f) ? (d) => insertMessage(d, m) : null))
  if (known) return
  counted.add(m.id)
  if (counted.size > 2000) counted.clear()
  const add = newMessageCountChange(m)
  if (prev && prev.seq < m.seq) {
    const gone = readCountChange(prev, true)
    bumpCounts(qc, m.topic, { unread: add.unread + gone.unread, urgent: add.urgent + gone.urgent, time: add.time })
  } else if (m.sequence_id !== m.id) {
    refetchCounts(qc) // an update of a version not loaded here: the server knows
  } else {
    bumpCounts(qc, m.topic, add)
  }
}

/** A sequence deleted: gone from every list, the counts asked again. */
export function ingestDelete(qc: QueryClient, ev: SequenceEvent) {
  toLists(qc, () => (d) => removeSequence(d, ev.topic, ev.sequence_id))
  // A message page open on one of them finds it gone.
  refetchSpaced(qc, {
    queryKey: ['message'],
    predicate: (q) => {
      const m = q.state.data as Message | undefined
      return !!m && m.sequence_id === ev.sequence_id && m.topic.toLowerCase() === ev.topic.toLowerCase()
    },
  })
  refetchSpaced(qc, { queryKey: ['scheduled', ev.topic.toLowerCase()] })
  refetchSpaced(qc, { queryKey: ['versions'] })
  refetchCounts(qc)
}

/** Every version of m's sequence, newest first. */
export function useVersions(m: Message, enabled: boolean) {
  return useQuery({
    queryKey: ['versions', m.id, m.updates ?? 0],
    queryFn: ({ signal }) => api<MessagePage>(`/messages/${encodeURIComponent(m.id)}/versions`, { signal }),
    enabled,
  })
}

/**
 * A read-state change. For one message the counts change here, once,
 * when the cached state differs; for a mark-all (or a message not in any
 * cache) the counts are refetched (spaced) unless counts is false (the
 * caller refetches once the server has applied it).
 */
export function ingestRead(qc: QueryClient, ev: ReadEvent, counts = true) {
  let refetch = ev.id === undefined
  if (ev.id !== undefined) {
    const m = findCached(qc, ev.id)
    if (m) bumpCounts(qc, m.topic, readCountChange(m, ev.read))
    else refetch = true
    qc.setQueryData<Message>(keys.message(ev.id), (old) => (old && old.read !== ev.read ? { ...old, read: ev.read } : old))
  }
  toLists(qc, () => (d) => applyReadToPages(d, ev))
  if (refetch && counts) refetchCounts(qc)
}

/**
 * A live change (a new message, a read state) that arrived while a fetch
 * of the counts is under way: that fetch was asked before the change, and
 * its answer would replace the counts without it. The counts are asked
 * again once it has landed (spaced: under a burst a fetch is nearly always
 * under way). The message lists need nothing: the change is applied again
 * to their answers (toLists).
 */
export function refetchIfStale(qc: QueryClient) {
  refetchSpaced(qc, { predicate: (q) => (q.queryKey[0] === 'topics' || q.queryKey[0] === 'topic') && q.state.fetchStatus !== 'idle' })
}

/**
 * The messages and the counts: when a stream first opens, for what the page
 * fetched before it was there (a message published in between reached
 * neither). Soon (spacing.ts), and asked after the hello: a fetch under
 * way, asked before it (a list's first load, seen in CI), lands, then the
 * list is asked again.
 */
export function refetchMessages(qc: QueryClient) {
  for (const k of [['topics'], ['topic'], ['messages']]) refetchSpaced(qc, { queryKey: k }, 'soon')
}

/** Everything that lists server data, soon (spacing.ts): after a reconnect, or a topics event. */
export function refetchLists(qc: QueryClient) {
  for (const k of [['topics'], ['topic'], ['messages'], ['message'], ['devices'], ['deliveries'], ['admin']]) refetchSpaced(qc, { queryKey: k }, 'soon')
}

// Mutations.

export function useMarkRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ message, read }: { message: Message; read: boolean }) =>
      api<void>(`/messages/${encodeURIComponent(message.id)}/${read ? 'read' : 'unread'}`, { method: 'POST' }),
    onMutate: ({ message, read }) => ingestRead(qc, { id: message.id, read }),
    onError: () => refetchLists(qc),
  })
}

/**
 * Deletes a message's sequence, every version, for everyone (ntfy's delete
 * by sequence id; the server tells every open tab). Who may: see
 * useCanDelete.
 */
export function useDeleteMessage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (m: Message) => api<void>(`/messages/${encodeURIComponent(m.id)}`, { method: 'DELETE' }),
    onSuccess: (_, m) => ingestDelete(qc, { topic: m.topic, sequence_id: m.sequence_id }),
  })
}

/**
 * Whether the signed-in person may delete m: they must be able to send to
 * the topic, and a message belongs to its sender (its token or person), so
 * only they, the topic's managers and admins may delete it
 * (internal/api/sequence_owner.go). The message itself says which, asked
 * for when it is opened.
 */
export function useCanDelete(m: Message): boolean {
  const topics = useTopics()
  const name = m.topic.toLowerCase()
  const sends = topics.data?.some((t) => t.name.toLowerCase() === name && t.can_publish) ?? false
  const one = useMessage(m.id, sends && m.can_delete === undefined)
  return sends && (m.can_delete ?? one.data?.can_delete) === true
}

export function useMarkAllRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { topic?: string; through: number }) => api<void>('/messages/read-all', { method: 'POST', body }),
    onMutate: (body) => ingestRead(qc, body, false),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ['topics'] })
      void qc.invalidateQueries({ queryKey: ['topic'] })
    },
  })
}

export function useSubscription(name: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (subscribe: boolean) =>
      api<Topic>(`/topics/${encodeURIComponent(name)}/subscription`, { method: subscribe ? 'PUT' : 'DELETE' }),
    onSuccess: (t) => {
      qc.setQueryData(keys.topic(name), t)
      refetchLists(qc)
    },
  })
}

export type Compose = {
  topic: string
  title?: string
  message: string
  priority?: number
  file?: File
  /** Send later: the Unix time it goes out. */
  delay?: number
}

/** A composed message as the server takes it: JSON, or a form with the file last. */
export function composeBody({ file, delay, ...rest }: Compose): Record<string, unknown> | FormData {
  const fields = { ...rest, ...(delay ? { delay: String(delay) } : {}) }
  if (!file) return fields
  const form = new FormData()
  for (const [k, v] of Object.entries(fields)) if (v !== undefined && v !== '') form.append(k, String(v))
  form.append('file', file, file.name)
  return form
}

export function useCompose() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Compose) => api<Message>('/messages', { method: 'POST', body: composeBody(body) }),
    onSuccess: (m, body) => {
      if (body.delay) {
        // Not a message yet: it waits in the topic's Scheduled list.
        void qc.invalidateQueries({ queryKey: ['scheduled', m.topic.toLowerCase()] })
        return
      }
      ingestMessage(qc, m)
      // A first message creates the topic.
      if (!qc.getQueryData<Topic[]>(keys.topics)?.some((t) => t.name.toLowerCase() === m.topic.toLowerCase())) {
        void qc.invalidateQueries({ queryKey: ['topics'] })
      }
    },
  })
}

export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    /** shared: "This is a shared computer" (docs/specs/SEC2.md). */
    mutationFn: (body: { username: string; password: string; shared: boolean }) =>
      api<User>('/auth/login', { method: 'POST', body, allow401: true }),
    onSuccess: (u) => {
      qc.clear()
      qc.setQueryData(keys.me, u)
    },
  })
}

/** The password again, for a locked session: everything it had comes back. */
export function useUnlock() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { password: string }) => api<User>('/auth/unlock', { method: 'POST', body, allow401: true }),
    onSuccess: (u) => {
      qc.clear()
      qc.setQueryData(keys.me, u)
    },
  })
}

export function useSetupAdmin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ token, ...body }: { username: string; password: string; display_name: string; token?: string }) =>
      api<User>('/setup/admin', { method: 'POST', body, allow401: true, headers: token ? { 'X-Setup-Token': token } : undefined }),
    onSuccess: (u) => {
      // Nothing else is cached before the first admin exists. Clearing the
      // cache would cut the wizard off from it; it goes on to step 2 and
      // needs the state as the admin sees it.
      qc.setQueryData(keys.me, u)
      qc.setQueryData<SetupState>(keys.setup, (s) => (s ? { ...s, needs_admin: false } : s))
      void qc.invalidateQueries({ queryKey: keys.setup })
    },
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<void>('/auth/logout', { method: 'POST', allow401: true }),
    onSettled: () => qc.clear(),
  })
}

/** The answer lists the tokens made before the change that still work (SEC3, AUTH7). */
export function useChangePassword() {
  return useMutation({
    mutationFn: (body: { current: string; new: string }) => api<{ tokens_before: Token[] }>('/auth/password', { method: 'POST', body, allow401: true }),
  })
}
