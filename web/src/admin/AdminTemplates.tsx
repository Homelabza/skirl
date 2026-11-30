// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { EMPTY_PARTS, type Template, useDismissRenames, useTemplateRenames, useTemplates } from '../api/templates.ts'
import { Field } from '../components/Field.tsx'
import { BackLink } from '../components/SettingsList.tsx'
import { WEBHOOKS } from '../topic/webhookSnippets.ts'
import { AdminPage } from './AdminPage.tsx'
import { type Draft, TemplateEditor } from './TemplateEditor.tsx'
import { SAMPLES } from './templateSamples.ts'
import { ErrorText } from '../components/ErrorText.tsx'

const EMPTY_SAMPLE = { body: { status: 'firing', title: 'Example' }, headers: {} }
const SUB = 'Turn a tool’s own webhook JSON into a readable message: ?template=<name> on the topic’s URL.'

const href = (name: string) => `/admin/templates/${encodeURIComponent(name)}`

function draftOf(t: Template, isNew: boolean): Draft {
  return { name: t.name, parts: t, sample: SAMPLES[t.name] ?? EMPTY_SAMPLE, isNew, builtin: t.builtin || !!t.replaces }
}

/**
 * The templates the upgrade renamed (docs/specs/T4.md, item 4), on the
 * server until an admin dismisses the note, which takes it away for all.
 */
export function RenamedNote() {
  const renamed = useTemplateRenames()
  const dismiss = useDismissRenames()
  const list = renamed.data ?? []
  if (list.length === 0) return null
  return (
    <section className="tpl-renamed" aria-label="Renamed when Skirl was upgraded">
      <p>{list.length === 1 ? 'A template saved here was renamed when Skirl was upgraded:' : 'Templates saved here were renamed when Skirl was upgraded:'}</p>
      <ul>
        {list.map((r) => (
          <li key={r.from}>
            <span className="mono">{r.from}</span> is now{' '}
            <Link className="mono" to={href(r.to)}>
              {r.to}
            </Link>
          </li>
        ))}
      </ul>
      <p className="muted small">
        The names auto and forgejo always mean the built-in templates generic and gitea now, so a template saved under one of them could no longer be used.
        Nothing in it changed. A sender meant to use it needs its new name in its address, such as ?template={list[0].to}.
      </p>
      <button type="button" className="btn btn-outline btn-small" disabled={dismiss.isPending} onClick={() => dismiss.mutate()}>
        Dismiss for every admin
      </button>
      {dismiss.isError && (
        <p className="form-error">
          <ErrorText error={dismiss.error} />
        </p>
      )}
    </section>
  )
}

/**
 * Admin → Templates (docs/specs/M6c.md, section 4; docs/specs/T1a-ui.md,
 * section 2): the intro, this server's templates and the built-in ones,
 * in one column. Each opens on its own page. A custom template named like
 * a built-in replaces it; deleting the custom one brings the built-in back.
 */
export function AdminTemplates() {
  const list = useTemplates()
  const navigate = useNavigate()
  const [start, setStart] = useState('')
  const builtins = (list.data ?? []).filter((t) => t.builtin)
  const custom = (list.data ?? []).filter((t) => t.custom)
  return (
    <AdminPage title="Templates" sub={SUB}>
      <div className="diag-body tpl-page">
        <RenamedNote />
        <p className="tpl-intro">
          The built-in templates turn what Grafana, Alertmanager, Wazuh, the Docker companion, GitHub, Gitea and Forgejo, GitLab, and Slack- and Discord-style tools post into
          readable messages, so those need nothing written here. Each has ready-made steps under Connect a system:{' '}
          {builtins.map((t, i) => {
            const sender = WEBHOOKS.find((w) => w.template === t.name)
            return (
              <span key={t.name}>
                {i > 0 && ', '}
                {sender ? (
                  <Link className="mono" to={`/connect?sender=${sender.id}`}>
                    {t.name}
                  </Link>
                ) : (
                  <span className="mono">{t.name}</span>
                )}
              </span>
            )
          })}
          {/* The header's Learn more is the page's one (e2e/layoutChecks.ts); Help's section on this page leads to its worked example. */}
          . Write your own for a tool that is not listed.
        </p>
        {list.isError && <p className="form-error"><ErrorText error={list.error} /></p>}
        <section className="tpl-group" aria-labelledby="tpl-custom-h">
          <h2 className="section-title" id="tpl-custom-h">
            This server’s templates
          </h2>
          {custom.length === 0 && <p className="muted small">None yet.</p>}
          {custom.length > 0 && (
            <ul className="tpl-names">
              {custom.map((t) => (
                <li key={t.name}>
                  <Link className="tpl-name" to={href(t.name)}>
                    <span className="mono">{t.name}</span>
                    {t.replaces && <span className="tpl-badge">replaces the built-in</span>}
                  </Link>
                </li>
              ))}
            </ul>
          )}
          <form
            className="tpl-new"
            onSubmit={(e) => {
              e.preventDefault()
              navigate(start ? `/admin/templates/new?from=${encodeURIComponent(start)}` : '/admin/templates/new')
            }}
          >
            <Field label="Start from">
              {(p) => (
                <select {...p} className="input select" value={start} onChange={(e) => setStart(e.target.value)}>
                  <option value="">An empty template</option>
                  {builtins.map((t) => (
                    <option key={t.name} value={t.name}>
                      The {t.name} template
                    </option>
                  ))}
                </select>
              )}
            </Field>
            <button type="submit" className="btn btn-primary">
              New template
            </button>
          </form>
        </section>
        <section className="tpl-group" aria-labelledby="tpl-builtin-h">
          <h2 className="section-title" id="tpl-builtin-h">
            Built-in templates
          </h2>
          <ul className="tpl-names">
            {builtins.map((t) => (
              <li key={t.name}>
                <Link className="tpl-name" to={href(t.name)}>
                  <span className="mono">{t.name}</span>
                  {t.aliases && t.aliases.length > 0 && <span className="muted small">also {t.aliases.join(', ')}</span>}
                  {t.replaced && <span className="tpl-badge">replaced by this server’s own</span>}
                </Link>
              </li>
            ))}
          </ul>
        </section>
      </div>
    </AdminPage>
  )
}

/**
 * One template on its own page: /admin/templates/<name>, or a new one at
 * /admin/templates/new (?from=<built-in> starts from that one). This
 * server's own opens to edit; a built-in opens read only, with Customise.
 */
export function AdminTemplate() {
  const { name = '' } = useParams()
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const location = useLocation()
  const list = useTemplates()
  const [customising, setCustomising] = useState(false)
  const back = <BackLink to="/admin/templates">Templates</BackLink>
  const isNew = name === ''
  const custom = list.data?.find((t) => t.custom && t.name === name)
  const builtin = list.data?.find((t) => t.builtin && t.name === name)
  if (list.isPending || list.isError) {
    return (
      <AdminPage title={isNew ? 'New template' : name} mono={!isNew} back={back}>
        <div className="diag-body">{list.isError ? <p className="form-error"><ErrorText error={list.error} /></p> : <p className="muted">Loading…</p>}</div>
      </AdminPage>
    )
  }
  let draft: Draft
  if (isNew) {
    const from = list.data.find((t) => t.builtin && t.name === params.get('from'))
    draft = from ? { ...draftOf(from, true), name: '' } : { name: '', parts: EMPTY_PARTS, sample: EMPTY_SAMPLE, isNew: true, builtin: false }
  } else if (custom) {
    draft = draftOf(custom, false)
  } else if (builtin) {
    draft = customising ? draftOf(builtin, true) : draftOf(builtin, false)
  } else {
    return (
      <AdminPage title={name} mono back={back}>
        <div className="diag-body">
          <p className="muted">
            No template by that name. <Link to="/admin/templates">All the templates</Link>
          </p>
        </div>
      </AdminPage>
    )
  }
  const readOnly = !draft.isNew && !custom
  return (
    <AdminPage
      title={isNew ? 'New template' : name}
      mono={!isNew}
      back={back}
      sub={readOnly ? 'Built in: read only. Customise makes this server’s own copy under the same name, which replaces it.' : undefined}
      actions={
        readOnly ? (
          <button type="button" className="btn btn-outline" onClick={() => setCustomising(true)}>
            Customise
          </button>
        ) : undefined
      }
    >
      <div className="diag-body tpl-one">
        <TemplateEditor
          // The same editor while a built-in becomes this server's own copy.
          key={name || 'new'}
          draft={draft}
          readOnly={readOnly}
          savedBefore={(location.state as { saved?: boolean } | null)?.saved === true}
          onSaved={(saved) => {
            setCustomising(false)
            if (saved !== name) navigate(href(saved), { replace: true, state: { saved: true } })
          }}
          onDeleted={() => navigate('/admin/templates')}
        />
      </div>
    </AdminPage>
  )
}
