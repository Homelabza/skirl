// SPDX-License-Identifier: AGPL-3.0-only

import { useId } from 'react'
import { GROUP_QUIET } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { LearnMore } from '../components/LearnMore.tsx'
import { type GroupingValues, quietOk } from './topicLib.ts'

// A topic's grouping of repeats (RC7): on the topic's Settings tab, and as
// the default for new topics on Admin → Settings → New topics and people.
// The server's rule: internal/store/groups.go; Help: topics.md, "Grouping
// repeats".

type Props = {
  value: GroupingValues
  onChange: (v: GroupingValues) => void
  /** What the fields apply to, said after the quiet time's range ("For topics made from now on."). */
  applies?: string
}

/** Group repeats, and the quiet time that ends a group. */
export function GroupingFields({ value, onChange, applies }: Props) {
  const hint = useId()
  const ok = quietOk(value.quiet)
  return (
    <fieldset className="settings-group grouping-fields">
      <legend className="settings-group-title">Repeats</legend>
      <div className="field">
        <label className="check-row">
          <input type="checkbox" checked={value.repeats} aria-describedby={hint} onChange={(e) => onChange({ ...value, repeats: e.target.checked })} />
          <span>Group repeats</span>
        </label>
        <span className="field-hint" id={hint}>
          A message with the title (or, without one, the text) and priority of one just sent here by the same sender joins its notification, which counts it,
          instead of alerting again. Every message stays in the list. <LearnMore page="topics" heading="grouping-repeats" />
        </span>
      </div>
      <Field label="Quiet time" hint={`${GROUP_QUIET.min} to ${GROUP_QUIET.max}. A repeat after this long without one alerts again.${applies ? ` ${applies}` : ''}`}>
        {(p) => (
          <span className="input-unit">
            <input
              {...p}
              className="input"
              type="number"
              min={GROUP_QUIET.min}
              max={GROUP_QUIET.max}
              step={1}
              value={value.quiet}
              disabled={!value.repeats}
              onChange={(e) => onChange({ ...value, quiet: e.target.value })}
              required
              aria-invalid={!ok}
            />
            <span className="muted small">minutes</span>
          </span>
        )}
      </Field>
    </fieldset>
  )
}
