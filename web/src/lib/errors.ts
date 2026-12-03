// SPDX-License-Identifier: AGPL-3.0-only

import { error as ERROR_HELP } from '../../../docs/help/map.json'
import { ApiError } from '../api/client.ts'
import { helpTarget } from '../help/pages.ts'
import { formatDuration, MINUTE_MS, SECOND_MS } from './duration.ts'

/**
 * Where Help explains an error (docs/specs/T2.md, section 3): its code's
 * entry in docs/help/map.json, or "network" when the server could not be
 * reached. Undefined when Help has nothing on it. components/ErrorText.tsx
 * shows it as "Learn more" after the error.
 */
export function errorHelp(err: unknown): string | undefined {
  const help: Record<string, string> = ERROR_HELP
  if (!(err instanceof ApiError)) return helpTarget(help.network)
  return helpTarget(help[String(err.code)])
}

/** No answer at all: the device is offline, Skirl is stopped or restarting, or the proxy or tunnel in front of it is down. */
export const NO_ANSWER = 'The server did not answer. Check the connection and try again.'

/**
 * Plain-language text for the errors a person can act on. No 429 reaches a
 * person as the server words it (docs/specs/RC6.md, section 2): the request
 * allowance's is waited out (api/client.ts), and the others say what is
 * limited and for how long.
 */
export function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) return NO_ANSWER
  switch (err.code) {
    case 40101:
      return 'Wrong username or password.'
    case 40140:
      return 'Skirl locked after a while without use. Enter your password to go on.'
    case 40385:
      return 'Notifications cannot be turned on on a shared computer.'
    case 42909:
      return `Too many failed attempts from this address. Try again in ${waitText(err.retryAfter)}.`
    case 42980:
      return `Too many wrong passwords for this account, from many places. Try again in ${waitText(err.retryAfter)}, or sign in where you signed in before.`
    case 42901:
      return `The server is limiting requests for a moment. Try again in ${waitText(err.retryAfter)}.`
    case 42911:
      return `Too many new topics. Try again in ${waitText(err.retryAfter)}.`
    case 42970:
      return `The checks ran a moment ago. Check again in ${waitText(err.retryAfter)}.`
    case 42990:
      return `Too many test notifications in a minute. Try again in ${waitText(err.retryAfter)}.`
    case 42991:
      return `The server is busy with other searches. Search again in ${waitText(err.retryAfter)}.`
    case 50001:
      return 'Something failed inside Skirl. Try again; if it happens again, the server’s log says why.'
    case 40301:
      return 'You are not allowed to do that here.'
    case 40371:
      return "Only whoever sent this message, the topic's managers and admins can delete it."
    case 40372:
      return 'A token that can read needs your current password.'
    case 40009:
      return 'A topic name is 1 to 64 letters, digits, - and _.'
    case 40010:
      return 'That topic name is reserved. Pick another.'
    case 40046:
      return 'Usernames are 1 to 64 of a-z, 0-9, _, . and -, starting with a letter or digit.'
    case 40091:
      return 'A password is 8 to 1024 bytes long.'
    case 40057:
      return 'The title is too long (at most 1024 bytes).'
    case 41390:
      return 'The message is too long (at most 4096 bytes).'
    case 40990:
      return 'Setup is already complete. Sign in instead.'
    case 40005:
      return 'That is too soon: send at least 10 seconds from now.'
    case 40006:
      return 'That is too far ahead for this server.'
    case 40004:
      return 'That time could not be read.'
    case 41301:
      return 'The file is too large, or the server has no room for it now.'
    case 42905:
      return `You have downloaded as much as a day allows. Try again tomorrow.`
    case 40013:
      return 'A linked file needs an http or https address.'
    case 40014:
      return 'This server takes no files.'
    case 40901:
      return 'Someone already has that user name.'
    case 40991:
      return 'The only active admin cannot be demoted, disabled or deleted. Make someone else an admin first.'
    case 40992:
      return 'You hold 100 tokens, the most there can be. Revoke one first.'
    case 40975:
      return 'A topic of that name exists already.'
    case 40976:
      return 'Rate limits were turned off when Skirl was started (--no-rate-limit or SKIRL_NO_RATE_LIMIT).'
    case 40977:
      return 'Only an active token can be rotated.'
    case 40093:
      return 'A name is one line of at most 128 bytes, without control characters.'
    case 40094:
      return 'Pick send, read or both.'
    case 40096:
      return 'Pick who may read and send without signing in.'
    case 40097:
      return 'Messages are kept 1 to 3650 days.'
    case 40098:
      return 'Search for up to 8 words and 200 bytes of text.'
    case 40075:
      return 'The default retention must be 1 to 3650 days.'
    case 40078: {
      // The server says which field: "invalid request: quiet hours; <what>".
      const detail = err.message.split('; ').slice(1).join('; ')
      return detail ? `${detail[0].toUpperCase()}${detail.slice(1)}.` : 'Check the quiet hours.'
    }
  }
  if (err.status === 429) return `The server is limiting this for a moment. Try again in ${waitText(err.retryAfter)}.`
  // A proxy or tunnel answered for Skirl: it did not reach it.
  if (err.code === 0 && (err.status === 502 || err.status === 503 || err.status === 504)) return `The server did not answer: the proxy in front of it says ${err.message}. Try again in a moment.`
  return err.message
}

/** A Retry-After as people say it: "5 seconds", "1 minute 15 seconds", from 90 seconds on in whole minutes ("10 minutes"). */
export function waitText(seconds: number | null): string {
  if (!seconds) return 'a moment'
  if (seconds < 90) return formatDuration(seconds * SECOND_MS)
  return formatDuration(Math.ceil(seconds / 60) * MINUTE_MS)
}
