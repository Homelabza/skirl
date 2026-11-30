// SPDX-License-Identifier: AGPL-3.0-only

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import type { Preview, PreviewInput, Template, TemplateParts } from './templates.ts'

// "Listen for a real message" (docs/specs/T1b.md, section 2;
// internal/api/capture.go): a topic's managers only.

/** What the generic template made of a body, and where it found each part ("data.title"). */
export type Guess = {
  title: string
  message: string
  priority: string
  tags: string
  click: string
  sequence_id: string
  from: { title?: string; message?: string; priority?: string; link?: string; id?: string; state?: string }
}

export type Captured = { id: number; received_at: number; content_type: string; body: string; text: boolean; generic: Guess }

export type Capture = { listening_until: number; keep: number; max_body: number; bodies: Captured[] }

const enc = encodeURIComponent
export const captureKey = (topic: string) => ['capture', topic.toLowerCase()] as const

export function useCapture(topic: string, enabled = true) {
  return useQuery({ queryKey: captureKey(topic), queryFn: ({ signal }) => api<Capture>(`/topics/${enc(topic)}/capture`, { signal }), enabled })
}

export function useStartCapture(topic: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<Capture>(`/topics/${enc(topic)}/capture`, { method: 'POST' }),
    onSuccess: (c) => qc.setQueryData(captureKey(topic), c),
  })
}

export function useForgetCapture(topic: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<void>(`/topics/${enc(topic)}/capture`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: captureKey(topic) }),
  })
}

export function previewCaptured(topic: string, input: PreviewInput, signal?: AbortSignal) {
  return api<Preview>(`/topics/${enc(topic)}/capture/preview`, { method: 'POST', body: input, signal })
}

/** Saves a template built from what a topic caught, which is then forgotten (admins only). */
export function useSaveCapturedTemplate(topic: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ name, parts }: { name: string; parts: TemplateParts }) =>
      api<Template>(`/admin/templates/${enc(name)}`, { method: 'PUT', body: { ...parts, from_capture: topic } }),
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: ['admin', 'templates'] }),
        qc.invalidateQueries({ queryKey: ['templates'] }),
        qc.invalidateQueries({ queryKey: captureKey(topic) }),
      ]),
  })
}
