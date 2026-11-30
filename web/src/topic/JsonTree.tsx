// SPDX-License-Identifier: AGPL-3.0-only

import { shorten } from '../lib/shorten.ts'
import { type Path, pathText, samePath } from './captureTemplate.ts'

// A webhook body as a tree whose values can be picked (CaptureBuilder.tsx).

const MAX_ITEMS = 20
const MAX_DEPTH = 10

function shown(v: unknown): string {
  if (typeof v === 'string') return JSON.stringify(shorten(v, 80))
  return String(v)
}

export function JsonTree({ value, selected, onPick, mark }: { value: unknown; selected: Path | null; onPick: (p: Path) => void; mark: (p: Path) => string[] }) {
  return (
    <ul className="tree" aria-label="The message as the tool sent it">
      <Node value={value} path={[]} selected={selected} onPick={onPick} mark={mark} />
    </ul>
  )
}

function Node({ value, path, selected, onPick, mark }: { value: unknown; path: Path; selected: Path | null; onPick: (p: Path) => void; mark: (p: Path) => string[] }) {
  if (value !== null && typeof value === 'object') {
    const entries: [string | number, unknown][] = Array.isArray(value) ? value.map((v, i) => [i, v]) : Object.entries(value as Record<string, unknown>)
    if (path.length >= MAX_DEPTH) return <li className="muted small">…</li>
    return (
      <>
        {entries.slice(0, MAX_ITEMS).map(([k, v]) => {
          const p = [...path, k]
          const nested = v !== null && typeof v === 'object'
          return (
            <li key={String(k)}>
              <span className="tree-key mono">{typeof k === 'number' ? `[${k}]` : k}</span>
              {nested ? (
                <ul className="tree">
                  <Node value={v} path={p} selected={selected} onPick={onPick} mark={mark} />
                </ul>
              ) : (
                <Leaf value={v} path={p} selected={selected} onPick={onPick} marks={mark(p)} />
              )}
            </li>
          )
        })}
        {entries.length > MAX_ITEMS && <li className="muted small">…and {entries.length - MAX_ITEMS} more</li>}
      </>
    )
  }
  return (
    <li>
      <Leaf value={value} path={path} selected={selected} onPick={onPick} marks={mark(path)} />
    </li>
  )
}

function Leaf({ value, path, selected, onPick, marks }: { value: unknown; path: Path; selected: Path | null; onPick: (p: Path) => void; marks: string[] }) {
  return (
    <>
      <button type="button" className="tree-val mono" aria-pressed={samePath(selected ?? undefined, path)} aria-label={`${pathText(path) || 'the body'}: ${shown(value)}`} onClick={() => onPick(path)}>
        {shown(value)}
      </button>
      {marks.map((m) => (
        <span key={m} className="tree-mark">
          {m}
        </span>
      ))}
    </>
  )
}
