// SPDX-License-Identifier: AGPL-3.0-only

import { fixedAt } from './fixedAt.ts'
import { useId, useState } from 'react'
import { ApiError } from '../api/client.ts'
import { useSaveProxy } from '../api/setup.ts'
import type { SetupSettings } from '../api/types.ts'
import type { Probe } from './checks.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { defaultChoice, narrowed, networkOf } from './trustList.ts'

/**
 * "Trust this proxy": proxy mode on, trusting the proxy this page came
 * through, as its one address or as its network (docs/specs/SEC2.md,
 * AUTH2), and nothing wider: a list that trusts every private network is
 * narrowed to it. narrow is Diagnostics' "Trust only this proxy" for such a
 * list. A public address is shown and needs a confirmation.
 */
export function TrustProxy({ probe, settings, onDone, narrow = false }: { probe: Probe; settings: SetupSettings; onDone: () => void; narrow?: boolean }) {
  const save = useSaveProxy()
  const id = useId()
  const [confirming, setConfirming] = useState(false)
  const network = probe.remote ? networkOf(probe.remote) : null
  const [choice, setChoice] = useState<'address' | 'network'>(() => (probe.remote ? defaultChoice(probe.remote) : 'address'))
  const entry = choice === 'network' && network ? network : probe.remote
  // A list fixed at start stays as it is: proxy mode alone may still be
  // turned on, when that list covers the proxy.
  const locked = settings.proxy_trusted.locked
  const list = locked ? settings.proxy_trusted.value : narrowed(settings.proxy_trusted.value, entry)
  const canEnable = !settings.proxy_enabled.locked || settings.proxy_enabled.value
  const canList = !locked || (probe.proxy_trusts_remote && !narrow)
  const needsConfirm = confirming || (probe.remote_kind === 'public' && !probe.proxy_trusts_remote)
  const local = probe.remote_kind === 'loopback'
  const trust = (confirmPublic: boolean) =>
    save.mutate(
      { enabled: true, trusted: list, confirm_public: confirmPublic },
      {
        onSuccess: onDone,
        onError: (e) => {
          if (e instanceof ApiError && e.code === 40971) setConfirming(true)
        },
      },
    )

  if (!canEnable || !canList) {
    return (
      <div className="trust">
        <p className="fix-note">
          {narrow
            ? `Skirl trusts every private network as a proxy, and the trusted list was fixed when Skirl was started. Trust only the proxy at ${probe.remote} there. `
            : `The proxy at ${probe.remote} sends the visitor's address and scheme, but Skirl does not trust it, and the proxy settings were fixed when Skirl was started. `}
          {fixedAt(settings.proxy_enabled, settings.proxy_trusted)}
        </p>
      </div>
    )
  }
  const label = local ? 'this machine' : probe.remote
  return (
    <div className="trust">
      {narrow ? (
        <p className="fix-note">
          Skirl trusts every private network as a proxy, so anything on your network, or on the proxy's Docker network, can claim to be any visitor. This page came
          through the proxy at <span className="mono">{probe.remote}</span>: trust only that.
        </p>
      ) : (
        <p className="fix-note">
          The proxy at <span className="mono">{probe.remote}</span> sends the visitor's address and scheme, but Skirl does not trust it yet. Trusting it makes rate
          limits and sign-in count each visitor on their own.
        </p>
      )}
      {network && !needsConfirm && !locked && (
        <fieldset className="trust-choice">
          <legend className="visually-hidden">What to trust</legend>
          <div className="trust-option">
            <input type="radio" id={`${id}-address`} name={`${id}-choice`} checked={choice === 'address'} onChange={() => setChoice('address')} aria-describedby={`${id}-address-means`} />
            <span>
              <label className="trust-option-name" htmlFor={`${id}-address`}>
                Only <span className="mono">{probe.remote}</span>
              </label>
              <span className="muted small" id={`${id}-address-means`}>
                For a proxy whose address stays the same: a machine of its own, or a container with a fixed address. If the address changes, Skirl stops
                believing it until you trust it again.
              </span>
            </span>
          </div>
          <div className="trust-option">
            <input type="radio" id={`${id}-network`} name={`${id}-choice`} checked={choice === 'network'} onChange={() => setChoice('network')} aria-describedby={`${id}-network-means`} />
            <span>
              <label className="trust-option-name" htmlFor={`${id}-network`}>
                Its network, <span className="mono">{network}</span>
              </label>
              <span className="muted small" id={`${id}-network-means`}>
                For a proxy in a container: its address can change when it restarts, its network does not. Anything else on that network can then claim to be any
                visitor, so keep only the proxy there.
              </span>
            </span>
          </div>
        </fieldset>
      )}
      {narrow && (
        <p className="fix-note">Anything else in the private networks is no longer believed: whoever comes over HTTPS through another proxy there signs in again.</p>
      )}
      {needsConfirm && (
        <p className="warning" role="note">
          {probe.remote} is a public address. Trust it only if it is your own proxy, such as Cloudflare: anything at a trusted address can claim to be any visitor.
        </p>
      )}
      <div className="fix-actions">
        <button type="button" className="btn btn-primary" disabled={save.isPending} onClick={() => trust(needsConfirm)}>
          {save.isPending ? 'Saving…' : needsConfirm ? `Trust ${probe.remote}` : narrow ? `Trust only ${local ? label : 'this proxy'}` : 'Trust this proxy'}
        </button>
      </div>
      {save.isError && !(save.error instanceof ApiError && save.error.code === 40971) && (
        <p className="form-error" role="alert">
          <ErrorText error={save.error} />
        </p>
      )}
    </div>
  )
}
