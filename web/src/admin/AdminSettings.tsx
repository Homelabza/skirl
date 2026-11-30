// SPDX-License-Identifier: AGPL-3.0-only

import type { ComponentType } from 'react'
import { Link, useParams } from 'react-router'
import { useConsoleSettings } from '../api/manage.ts'
import { useSetupState } from '../api/queries.ts'
import type { ConsoleSettings } from '../api/types.ts'
import { BackLink, SettingsList, SettingsRow } from '../components/SettingsList.tsx'
import { AdminPage } from './AdminPage.tsx'
import { AttachmentsForm, DelayForm, ImagesForm } from './MessagesForm.tsx'
import { DefaultsForm, LimitsForm } from './SettingsForms.tsx'
import { HttpsForm } from './HttpsForm.tsx'
import { SignInForm } from './SignInForm.tsx'
import { SETTINGS_SECTIONS } from './settingsSections.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { settingsHelp } from '../help/entries.ts'

const FORMS: Record<string, ComponentType<{ s: ConsoleSettings }>> = {
  'topics-and-people': DefaultsForm,
  attachments: AttachmentsForm,
  scheduled: DelayForm,
  pictures: ImagesForm,
  'sign-in': SignInForm,
  https: HttpsForm,
  'rate-limits': LimitsForm,
}

/**
 * Admin → Settings (docs/specs/T1a-ui.md, section 1): a list of the
 * sections, each with what it is set to now; each section is a page of
 * its own, /admin/settings/<section>.
 */
export function AdminSettings() {
  const settings = useConsoleSettings()
  const setup = useSetupState()
  return (
    <AdminPage title="Settings">
      <div className="diag-body settings-body">
        {settings.isError && <p className="form-error"><ErrorText error={settings.error} /></p>}
        <SettingsList label="Settings">
          {SETTINGS_SECTIONS.map((s) => (
            <SettingsRow key={s.id} to={`/admin/settings/${s.id}`} title={s.title} what={s.what} now={settings.data ? s.now(settings.data) : undefined} />
          ))}
          <SettingsRow
            to="/admin/diagnostics"
            title="The public address and the proxy"
            what="On Diagnostics, with the checks that show whether people can reach Skirl."
            now={setup.data ? setup.data.base_url || 'No public address yet' : undefined}
          />
        </SettingsList>
      </div>
    </AdminPage>
  )
}

/** One section of Admin → Settings: one column, one Save at the foot. */
export function AdminSettingsSection() {
  const { section = '' } = useParams()
  const found = SETTINGS_SECTIONS.find((s) => s.id === section)
  const settings = useConsoleSettings()
  const Form = FORMS[section]
  const back = <BackLink to="/admin/settings">Settings</BackLink>
  if (!found || !Form) {
    return (
      <AdminPage title="No such settings page" back={back}>
        <div className="diag-body settings-body">
          <p className="muted">
            <Link to="/admin/settings">All the settings</Link>
          </p>
        </div>
      </AdminPage>
    )
  }
  return (
    <AdminPage title={found.title} back={back} help={settingsHelp(`admin/${found.id}`)}>
      <div className="diag-body settings-body">
        {settings.isError && <p className="form-error"><ErrorText error={settings.error} /></p>}
        {settings.data && <Form s={settings.data} />}
      </div>
    </AdminPage>
  )
}
