// SPDX-License-Identifier: AGPL-3.0-only

// Shapes of /api/v1 (internal/api/native*.go). Times are Unix seconds.

/** by: where a locked value was given, "--base-url" or "SKIRL_BASE_URL". */
export type Locked<T> = { value: T; locked: boolean; by?: string }

/** The settings the wizard and Diagnostics edit; locked ones were given at start (a flag or the environment). */
export type SetupSettings = {
  base_url: Locked<string>
  proxy_enabled: Locked<boolean>
  proxy_trusted: Locked<string[]>
  skipped: string[]
  completed_at: number
}

export type SetupState = {
  needs_admin: boolean
  token_required: boolean
  completed: boolean
  /** For a signed-in admin: the first step not done. */
  step?: number
  settings?: SetupSettings
  /** The stored public address, for anyone signed in. */
  base_url?: string
}

export type CheckStatus = 'pass' | 'warn' | 'fail' | 'skipped'

/** A server-side check (internal/diagnostics). */
export type ServerCheck = {
  id: 'database' | 'trusted-proxies' | 'push-keys' | 'push-reach' | 'devices' | 'device-sign-ins' | 'deliveries' | 'admin-sends' | 'requests'
  status: CheckStatus
  found: string
  means?: string
  fix?: string
  detail?: Record<string, string>
  // not_checked: a run nobody asked for left the service out (no device uses it).
  services?: { host: string; name: string; ok: boolean; problem?: string; not_checked?: boolean }[]
  counts?: Record<string, number>
  /** The app's page that shows what was found (the deliveries check: the failed deliveries). */
  link?: { label: string; to: string }
}

export type DiagnosticsRun = { at: number; checks: ServerCheck[] }

/** GET /admin/diagnostics: the last run, and whether a new one is under way. */
export type DiagnosticsState = { last: DiagnosticsRun | null; running: boolean }

export type DeviceRowState = 'receiving' | 'waiting' | 'failing' | 'not_installed' | 'blocked' | 'off' | 'unsupported' | 'insecure' | 'never'

/** A line of the admin's device list: a device, or a browser's last report. */
export type AdminDeviceRow = {
  user_id: number
  user: string
  display_name: string
  device_id?: number
  label: string
  state: DeviceRowState
  reason: string
  last_received_at: number
  seen_at?: number
  /** The device's service worker: its build, and whether it is older than the server's (docs/specs/T5.md). */
  worker_build?: string
  needs_update?: boolean
  last_error?: HandlerReport
  /** SEC3 A2: why it asks for a fresh test, and its history; notifications sent and not confirmed yet. */
  attention?: Attention
  failed_reason?: string
  history?: DeviceEvent[]
  waiting?: number
  /** Tied to no sign-in yet: set up before devices were (SEC3 B6). */
  untied?: boolean
  /** On the push key that was replaced: it moves with its next notification (SEC3 DEV3). */
  moving?: boolean
}

/**
 * Why a device asks for a fresh confirmation (SEC3 A2): a notification
 * failed since it last confirmed one, Skirl's code on it changed since, or
 * nothing confirmed for 30 days.
 */
export type Attention = 'failed' | 'build' | 'stale'

/** A line of a device's history. */
export type DeviceEvent = { at: number; kind: 'confirmed' | 'failed' | 'build' | 'returned' | 'new_subscription'; detail?: string }

export type AdminDevices ={ rows: AdminDeviceRow[]; devices: number; people: number; not_receiving: number; by_state: Record<string, number> }

export type RecentDelivery = {
  id: string
  topic: string
  time: number
  counts: Record<string, number>
  total: number
  not_received: { user: string; device: string; platform: string; status: string; reason: string }[]
  /** RC7 (builder P): a repeats group of two or more, summed up by device; counts, total and not_received are then per device. */
  group?: { seq: number; count: number; first: number; last: number }
  /** A group's deliveries by status, as the Deliveries check counts them ("stopped": for lost access); the repeats grouped left out. */
  deliveries?: Record<string, number>
  /** Repeats grouped with a device's notification (not pushed), and quiet updates pushed. */
  grouped?: number
  updates?: number
}

export type User = {
  /** The server lets pages load images from other sites (section 8). */
  load_external_images?: boolean
  id: number
  username: string
  display_name: string
  role: 'admin' | 'member'
  can_create_topics: boolean
  created_at: number
  disabled: boolean
  /** This browser's session (docs/specs/SEC2.md, lock after inactivity). */
  session?: SessionInfo
}

/** Where a session was made: legacy is one made before sessions recorded it (SEC2). */
export type SessionKind = 'browser' | 'shared' | 'installed' | 'legacy'

/** The signed-in session's lock: times in seconds, from now. */
export type SessionInfo = {
  kind: SessionKind
  /** How long without use locks it; 0: never. */
  lock_after: number
  locks_in?: number
  ends_in?: number
  /** The admin's "Lock after" (the longest a person may choose), and the person's own (0: the server's). */
  server_lock_after: number
  own_lock_after: number
}

/** One session in a list of someone's sessions (Settings, Admin → People). */
export type SessionRow = {
  id: string
  kind: SessionKind
  current: boolean
  locked: boolean
  created_at: number
  last_active_at: number
  last_seen_at: number
  /** 0 or absent: never. */
  ends_at?: number
  user_agent: string
  ip: string
  devices: string[]
}

export type Visibility = 'private' | 'public_read' | 'public_write' | 'public'

export type Topic = {
  name: string
  display_name: string
  visibility: Visibility
  retention_days: number
  created_at: number
  created_by?: string
  /** For an admin: the member who made and runs it (their tokens send here only once chosen). */
  run_by?: string
  can_read: boolean
  can_publish: boolean
  subscribed: boolean
  unread: number
  unread_urgent: number
  last_message_time: number
  /** 0: not muted; a Unix time; MUTED_FOREVER: until switched back on. */
  muted_until: number
  /** No push below this priority (a message without one counts as 3). */
  min_priority: number
  /** The caller runs this topic: an admin, or its creator. */
  can_manage: boolean
  /**
   * The devices subscribed: every device of everyone who has it in their
   * inbox and may read it (one topic's answer only; absent when push is off).
   */
  devices?: number
  /** How many of them a message sent now would be pushed to, at priority 1 to 5 (notified[0] is 1 Min). */
  notified?: [number, number, number, number, number]
  /** For those who run the topic: how many messages it holds. */
  messages?: number
  /** The templates that post to it, the most recent first; for people signed in who may send to it. */
  senders?: TopicSender[]
  /** How it groups repeats (RC7); absent from a server before 1.0.0-rc.7. */
  grouping?: Grouping
  /** What grouping did in the last 24 hours (one topic's answer only): for those who run it every device, for anyone else their own. */
  grouping_24h?: GroupingDay
}

/** A topic's grouping of repeats (RC7): on or off, and the quiet time that ends a group, 5 to 60 minutes. */
export type Grouping = { repeats: boolean; quiet_minutes: number }

/** The quiet time's bounds and default (store.MinGroupQuiet, MaxGroupQuiet, DefaultGroupQuiet). */
export const GROUP_QUIET = { min: 5, max: 60, default: 15 } as const

/** What grouping did in the last 24 hours: messages that joined a group, and alerts a device did not make for them. */
export type GroupingDay = { repeats: number; saved: number }

/** A template that posts to a topic: when first and last, and the revision its sender's files say they are (upgrades.ts). */
export type TopicSender = { template: string; files_revision?: number; first_at: number; last_at: number }

export const MUTED_FOREVER = 253402300799

export type DeviceState = 'receiving' | 'waiting' | 'failing'

/** A browser that receives pushes. The endpoint itself is never sent. */
export type Device = {
  id: number
  label: string
  platform: string
  installed: boolean
  origin: string
  state: DeviceState
  state_reason?: string
  created_at: number
  last_seen_at: number
  last_sent_at?: number
  last_received_at?: number
  /** SHA-256 of the push endpoint, hex: how a browser finds its own row. */
  endpoint_hash: string
  /** The build its service worker last reported, "" if it never did (docs/specs/T5.md). */
  worker_build?: string
  /** It reported a build and the server runs another: it updates when Skirl is opened on it. */
  needs_update?: boolean
  /** The newest failure its service worker reported. */
  last_error?: HandlerReport
  /** Which sign-in set it up, seen from this one: it goes when that session ends (none: set up before devices were tied to one). */
  session?: 'this' | 'other' | 'none'
  /** SEC3 A2: why it asks for a fresh test, the failure's reason, and its history, newest first. */
  attention?: Attention
  failed_reason?: string
  history?: DeviceEvent[]
  /** On the push key that was replaced (SEC3 DEV3). */
  moving?: boolean
}

/**
 * A failure the service worker reported while handling a push or a click
 * (docs/specs/T5.md, section 2): the step, the error's name and message
 * (never the message's content), and when.
 */
export type HandlerReport = { step: string; error: string; message: string; at: number }

/** GET /push/key: the server's push key, and the worker build it serves ("" when not known). */
export type PushKey = { public_key: string; worker_build?: string }

export type DeliveryStatus = 'queued' | 'sent' | 'received' | 'skipped' | 'failed'

export type Delivery = {
  id: number
  device_id: number
  device_label?: string
  device_platform?: string
  status: DeliveryStatus
  reason?: string
  /** What the push service said when it refused the push, plain text (T6). */
  answer?: string
  attempts: number
  created_at: number
  sent_at?: number
  received_at?: number
  /** The service worker's report of a step that failed. */
  handler?: HandlerReport
  /** RC7 (builder P): a repeat on a device already alerted for its group: skipped as grouped, or pushed as a quiet update. */
  grouped?: boolean
  /** When the device said the person closed this notification (Unix seconds). */
  closed_at?: number
}

/** An ntfy action button (docs.ntfy.sh/publish/#action-buttons). */
export type Action = {
  id?: string
  action: 'view' | 'http' | 'broadcast' | 'copy' | string
  label: string
  url?: string
  value?: string
  clear?: boolean
}

/**
 * A message's file: one on this server (url starts /file/; type, size and
 * expires known) or a link to one elsewhere (name and url only).
 */
export type Attachment = {
  name: string
  type?: string
  size?: number
  expires?: number
  url: string
}

/** ntfy's message object plus the inbox's seq and read state. */
export type Message = {
  id: string
  time: number
  expires?: number
  event: string
  topic: string
  title?: string
  message?: string
  priority?: number
  tags?: string[]
  click?: string
  icon?: string
  actions?: Action[]
  content_type?: string
  attachment?: Attachment
  /** Its sequence: the sequence id it was published with, else its id. */
  sequence_id: string
  seq: number
  read: boolean
  /** How many earlier versions of its sequence there are (0 on the stream). */
  updates?: number
  /** Its tags that are emoji short codes, with their emoji (the server decides). */
  emoji?: { tag: string; char: string }[]
  /**
   * Whether the signed-in person may delete it (GET /messages/{id}) or
   * cancel it (the scheduled list): its sender, the topic's managers and
   * admins. Absent in lists and on the stream.
   */
  can_delete?: boolean
  /** The repeats group it is in (RC7); absent: in none. In a list a group is one row, its newest message. */
  group?: Group
}

/**
 * A repeats group (RC7): seq names it (its first message's seq, kept after
 * that one is gone); count is how many of its messages are stored, this one
 * included; first and last are the oldest and newest of their times.
 */
export type Group = { seq: number; count: number; first: number; last: number }

/** The data of a message_delete or message_clear event. */
export type SequenceEvent = { topic: string; sequence_id: string }

export type MessagePage = {
  messages: Message[]
  next: string
  /** A search stopped at its bounds before it had looked at every match; `next`, if set, looks further back. */
  cut_short?: boolean
}

/** The data of a "read" event: one message, a mark-all, or every message of a group (RC7). */
export type ReadEvent =
  | { id: string; read: boolean; topic?: undefined; through?: undefined; group?: undefined }
  | { id?: undefined; topic?: string; through: number; group?: undefined }
  | { group: number; read: boolean; id?: undefined; topic?: undefined; through?: undefined }

// The admin console and topic management (docs/specs/M6a.md, section 2).

/** An access token. The secret is in `token`, in the answer to its creation or rotation only. */
export type Token = {
  id: number
  user: string
  name: string
  /** Masked: tk_••••••••4f2a. */
  prefix: string
  /** The one topic it is limited to, if any. */
  topic?: string
  can_read: boolean
  can_publish: boolean
  expires_at?: number
  last_used_at?: number
  created_at: number
  revoked_at?: number
  /** Where it was made: in the app, signed in; with a password (ntfy's account API); with the skirl command. Absent: made before this was recorded. */
  made_by?: 'session' | 'password' | 'command'
  token?: string
}

/** password: the current one, which a token that can read needs (SEC3, AUTH7). */
export type NewToken = { name: string; topic?: string; can_read: boolean; can_publish: boolean; expires_in?: string; password?: string }

/** A line of the People table. */
export type Person = User & { last_login_at: number; devices: Record<string, number>; tokens: number }

export type AccessEntry = {
  username: string
  display_name: string
  can_read: boolean
  can_publish: boolean
  /** This person made the topic and runs it; an admin who removes them takes it from them. */
  runs?: boolean
}

export type AdminTopic = {
  name: string
  display_name: string
  visibility: Visibility
  retention_days: number
  created_by?: string
  messages: number
  subscribers: number
  last_message_time: number
}

export type Overview = {
  version: string
  commit: string
  built_at: string
  started_at: number
  uptime_seconds: number
  database_bytes: number
  users: number
  topics: number
  devices: Record<string, number>
  messages_24h: number
  messages_7d: number
  deliveries_24h: Record<string, number>
  deliveries_7d: Record<string, number>
  busiest: { name: string; messages: number }[]
  /** Active people with a browser session, and those sessions. */
  signed_in: { people: number; sessions: number }
  /** What grouping did in the last 24 hours, every topic (RC7). */
  grouping_24h?: GroupingDay
}

export type LogRow = {
  id: number
  /** A test notification: no message, no topic. */
  test?: boolean
  message_id: string
  message_title: string
  message_text: string
  topic: string
  user: string
  device_id: number
  device: string
  status: DeliveryStatus
  reason: string
  /** What the push service said when it refused the push, plain text (T6). */
  answer?: string
  attempts: number
  created_at: number
  sent_at: number
  received_at: number
  /** The service worker's report of a step that failed. */
  handler?: HandlerReport
  /** RC7 (builder P): as Delivery's. */
  grouped?: boolean
  closed_at?: number
}

export type LogPage = { rows: LogRow[]; next: string }

export type LogFilter = { status?: string; user?: string; topic?: string; device?: string }

/** grouping: the grouping new topics get (RC7); absent from a server before 1.0.0-rc.7. */
export type Defaults = { retention_days: number; visibility: Visibility; can_create_topics: boolean; grouping?: Grouping }

/** Message features (M6b): sizes in bytes, times in hours. */
export type MessageSettings = {
  file_size_limit: number
  total_size_limit: number
  visitor_size_limit: number
  visitor_daily_download: number
  attachment_expiry_hours: number
  max_delay_hours: number
  load_external_images: boolean
}

export type ConsoleSettings = {
  defaults: Defaults
  /** Locked: --no-rate-limit or SKIRL_NO_RATE_LIMIT turned them off at start (by says which). */
  rate_limits: { locked: boolean; by?: string; values: Record<string, string> }
  messages: MessageSettings
  sign_in: SignInSettings
  https: HttpsSettings
}

/**
 * Admin → Settings → HTTPS only (SEC3, DEPLOY3): Skirl's
 * Strict-Transport-Security. host is the name it is on for, or was;
 * forgetting, after it was turned off, is when Skirl stops telling
 * browsers to forget it (Unix seconds). here is this page's name, and
 * here_problem why it cannot be turned on from this page.
 */
export type HttpsSettings = {
  on: boolean
  host: string
  max_age: number
  forgetting?: number
  here: string
  here_problem?: 'not_https' | 'address' | 'local_name'
}

/** Admin → Settings → Sign-in, in seconds: only lock_after can be changed. */
export type SignInSettings = {
  lock_after: number
  lock_choices: number[]
  browser_lifetime: number
  shared_lock_after: number
  shared_lifetime: number
  shared_away: number
}
