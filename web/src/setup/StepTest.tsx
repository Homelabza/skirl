// SPDX-License-Identifier: AGPL-3.0-only

import { useNavigate } from 'react-router'
import { useComplete } from '../api/setup.ts'
import type { SetupSettings } from '../api/types.ts'
import { CopyButton } from '../components/CopyButton.tsx'
import { DevicesList } from '../components/DevicesList.tsx'
import { NotificationsCard } from '../components/NotificationsCard.tsx'
import { ErrorText } from '../components/ErrorText.tsx'

/**
 * Step 5: turn notifications on here and send a test; then the QR code and
 * link for a phone, and this admin's devices as they register. Once setup is
 * finished it finishes nothing again: it offers Connect a system, beside the
 * header's Close. onAddress goes back to step 2, the public address.
 */
export function StepTest({ settings, finished = false, onAddress }: { settings: SetupSettings; finished?: boolean; onAddress: () => void }) {
  const complete = useComplete()
  const navigate = useNavigate()
  return (
    <section className="panel auth-panel" aria-labelledby="test-h">
      <div className="panel-head">
        <h2 className="panel-title" id="test-h">
          Test notification
        </h2>
      </div>
      <div className="panel-body wizard-test">
        <NotificationsCard />
        <PhoneLink base={settings.base_url.value} onAddress={onAddress} />
        <div className="wizard-devices">
          <h3 className="section-title">Your devices</h3>
          <DevicesList />
        </div>
        {complete.isError && (
          <p className="form-error" role="alert">
            <ErrorText error={complete.error} />
          </p>
        )}
        {finished ? (
          <div className="fix-actions">
            <button type="button" className="btn btn-primary btn-large" onClick={() => navigate('/connect')}>
              Connect a system
            </button>
          </div>
        ) : (
          <>
            <div className="fix-actions">
              <button type="button" className="btn btn-primary btn-large" disabled={complete.isPending} onClick={() => complete.mutate(undefined, { onSuccess: () => navigate('/connect') })}>
                Connect your first system
              </button>
              <button type="button" className="btn btn-outline btn-large" disabled={complete.isPending} onClick={() => complete.mutate(undefined, { onSuccess: () => navigate('/inbox') })}>
                Finish setup
              </button>
            </div>
            <p className="muted small">Both finish setup. Connect your first system then walks you from the tool that should notify you to its first message here.</p>
          </>
        )}
      </div>
    </section>
  )
}

/**
 * The link for a phone, and its QR code, which the server makes from the
 * public address (/api/v1/setup/qr.svg). With none saved it answers 404,
 * so there is no code to show: the step says so and goes back to step 2,
 * where the address is set. The link is then this browser's address.
 */
export function PhoneLink({ base, onAddress }: { base: string; onAddress: () => void }) {
  const link = `${base || window.location.origin}/install`
  return (
    <div className="phone-link">
      {base && <img className="qr" src="/api/v1/setup/qr.svg" alt={`QR code for ${link}`} width="168" height="168" />}
      <div className="phone-link-text">
        <h3 className="section-title">On your phone</h3>
        <p className="muted">
          {base ? 'Scan the code, or open this link on the phone.' : 'Open this link on the phone.'} It shows the steps for that phone and turns notifications
          on.
        </p>
        <div className="phone-link-row">
          <span className="mono small">{link}</span>
          <CopyButton text={link} label="Copy link" />
        </div>
        {!base && (
          <div className="phone-link-none" role="note">
            <p className="muted">No QR code yet: it is made from the public address, which is not saved.</p>
            <button type="button" className="btn btn-outline btn-small" onClick={onAddress}>
              Go to step 2, Public address
            </button>
          </div>
        )}
      </div>
    </div>
  )
}
