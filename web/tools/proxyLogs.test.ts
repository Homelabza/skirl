// SPDX-License-Identifier: AGPL-3.0-only

// AUTH6 (docs/security/review-2026-11.md) and RC1 1.1: tools that cannot
// send a header carry the token in the address (?auth=), the service
// worker's receipts carry theirs in the path, and a file's link is all a
// download needs, so no configuration Skirl ships may make a proxy write a
// query, a secret part of a path or a request's headers to a log. Every file
// in deploy/ is named below with what is read in it; a new file fails until
// it is added. The checks are run on the old configurations too, which they
// must refuse. The same is seen in the real proxies' logs by
// e2e/proxies.spec.ts.

import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'

const repo = join(process.cwd(), '..')
const deploy = join(repo, 'deploy')

type Kind = 'nginx' | 'caddy' | 'traefik' | 'compose' | 'none'

/** Every file in deploy/, and how it could make something log a request's address. */
const KINDS: Record<string, Kind> = {
  'nginx/skirl.conf': 'nginx',
  'caddy/Caddyfile': 'caddy',
  'traefik/skirl.yml': 'traefik',
  'traefik/compose.yml': 'compose',
  'cloudflare-tunnel/compose.yml': 'compose',
  'docker-compose.yml': 'compose',
  'docker-companion/compose.yml': 'compose',
  'docker-companion/compose.safer.yml': 'compose',
  // Skirl itself, which never logs a query; and the Wazuh integration, which
  // posts to Skirl and writes only the address without its query.
  'skirl.service': 'none',
  'wazuh/custom-skirl': 'none',
  'wazuh/custom-skirl.py': 'none',
}

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? files(join(dir, e.name)) : [relative(deploy, join(dir, e.name))]))
}

/**
 * The paths whose next segment is a secret, as Skirl's own log shortens them
 * (internal/api/logpath.go: every string there that begins and ends with
 * "/"), so a secret-bearing route added there is tried here too.
 */
export const SECRET_PREFIXES: string[] = [...new Set([...readFileSync(join(repo, 'internal', 'api', 'logpath.go'), 'utf8').matchAll(/"(\/[a-z0-9/]+\/)"/g)].map((m) => m[1]))]

// --- nginx ------------------------------------------------------------------

type Directive = { name: string; args: string[]; block?: Directive[] }

/** nginx's configuration as directives and blocks: words, quoted strings, ; { } and # comments. */
export function parseNginx(text: string): Directive[] {
  const tokens: string[] = []
  for (let i = 0; i < text.length; ) {
    const c = text[i]
    if (/\s/.test(c)) i++
    else if (c === '#') while (i < text.length && text[i] !== '\n') i++
    else if (c === ';' || c === '{' || c === '}') tokens.push(text[i++])
    else if (c === '"' || c === "'") {
      let j = i + 1
      while (j < text.length && text[j] !== c) j += text[j] === '\\' ? 2 : 1
      tokens.push(text.slice(i + 1, j))
      i = j + 1
    } else {
      let j = i
      while (j < text.length && !/[\s;{}]/.test(text[j])) j++
      tokens.push(text.slice(i, j))
      i = j
    }
  }
  let at = 0
  const block = (): Directive[] => {
    const out: Directive[] = []
    while (at < tokens.length && tokens[at] !== '}') {
      const words: string[] = []
      while (at < tokens.length && !';{}'.includes(tokens[at])) words.push(tokens[at++])
      const d: Directive = { name: words[0] ?? '', args: words.slice(1) }
      if (tokens[at] === '{') {
        at++
        d.block = block()
      }
      at++ // ; or }
      out.push(d)
    }
    return out
  }
  return block()
}

/**
 * nginx variables that hold the request's address (path or query), its
 * request line, its body or a header that carries a credential or a page's
 * address.
 */
const SECRET_VARS =
  /\$(request|request_uri|uri|document_uri|args|query_string|is_args|request_body|request_filename|arg_\w+|upstream_uri|http_referer|http_authorization|http_cookie|cookie_\w+|http_x_setup_token|http_x_token|http_token)(?![a-z_0-9])/

/**
 * What would make nginx write a request's address to a log, or null. The
 * file is included in http {}, so its log_format lines are in http context.
 * Each server block must turn the access log off (or use a format without
 * the address) and send its error log to /dev/null, in the server block
 * itself: nginx adds the request line, query and all, to every error about
 * a request, at every level (crit too), and a request that fails before
 * nginx picks its location (a bad request, a TLS error) is logged by the
 * server's own settings. A location may not turn either back on.
 */
export function nginxProblem(text: string): string | null {
  const top = parseNginx(text)
  const formats = new Map<string, string>([['combined', '$remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent"']])
  for (const d of top) if (d.name === 'log_format') formats.set(d.args[0], d.args.slice(1).filter((a) => !a.startsWith('escape=')).join(''))
  for (const [name, format] of formats) if (name !== 'combined' && SECRET_VARS.test(format)) return `log_format ${name} writes ${SECRET_VARS.exec(format)?.[0]}`
  const servers = top.filter((d) => d.name === 'server')
  if (servers.length === 0) return 'no server block'
  const access = (ds: Directive[]): string | null => {
    for (const a of ds.filter((d) => d.name === 'access_log' && d.args[0] !== 'off')) {
      const format = a.args[1] && !a.args[1].includes('=') ? a.args[1] : 'combined'
      if (!formats.has(format)) return `access_log uses the format ${format}, which this file does not define`
      if (SECRET_VARS.test(formats.get(format) ?? '')) return `access_log ${a.args[0]} uses the format ${format}, which writes ${SECRET_VARS.exec(formats.get(format) ?? '')?.[0]}`
    }
    return null
  }
  const error = (ds: Directive[]): string | null => {
    for (const e of ds.filter((d) => d.name === 'error_log' && d.args[0] !== '/dev/null')) {
      return `error_log ${e.args.join(' ')} writes the request line, query and all, with each error about a request, at every level (crit too): only /dev/null does not`
    }
    return null
  }
  const check = (ds: Directive[]): string | null => {
    const p = access(ds) ?? error(ds)
    if (p) return p
    for (const l of ds.filter((d) => d.name === 'location' && d.block)) {
      const q = check(l.block ?? [])
      if (q) return `location ${l.args.join(' ')}: ${q}`
    }
    return null
  }
  for (const s of servers) {
    const ds = s.block ?? []
    const name = ds.find((d) => d.name === 'server_name')?.args.join(' ') ?? ''
    if (!ds.some((d) => d.name === 'access_log')) return `server ${name}: no access_log in the server block, so nginx logs each request line whole (combined format)`
    if (!ds.some((d) => d.name === 'error_log')) {
      return `server ${name}: no error_log in the server block, so an error about a request goes to nginx's main error log with the request line, query and all`
    }
    const p = check(ds)
    if (p) return `server ${name}: ${p}`
  }
  return null
}

// --- Caddy ------------------------------------------------------------------

/** The blocks of a Caddyfile at the top level: [the words before {, the block's text]. */
function caddyBlocks(text: string): [string, string][] {
  const out: [string, string][] = []
  const clean = text.replace(/(^|\s)#.*$/gm, '$1')
  let depth = 0
  let head = ''
  let start = 0
  for (let i = 0; i < clean.length; i++) {
    if (clean[i] === '{') {
      if (depth === 0) {
        head = clean.slice(start, i).trim()
        start = i + 1
      }
      depth++
    } else if (clean[i] === '}') {
      depth--
      if (depth === 0) {
        out.push([head, clean.slice(start, i)])
        start = i + 1
      }
    }
  }
  return out
}

/** A Caddyfile quoted string's text: only \" is an escape (caddyfile/lexer.go). */
const unquote = (s: string) => s.replace(/\\"/g, '"')

/** Go's Regexp.Expand: $1, ${1}, $name and ${name} are the group, $$ is a $. */
function expand(template: string, m: RegExpExecArray): string {
  return template.replace(/\$(\$|\{(\w+)\}|(\w+))/g, (_, all: string, braced?: string, bare?: string) => {
    if (all === '$') return '$'
    const name = braced ?? bare ?? ''
    return (/^\d+$/.test(name) ? m[Number(name)] : m.groups?.[name]) ?? ''
  })
}

/**
 * A log block's filter of request>uri as Caddy's regexp filter applies it
 * (Go's ReplaceAllString), or null without one. The patterns used here
 * read the same in Go's RE2 and in JavaScript.
 */
export function caddyURIFilter(block: string): ((uri: string) => string) | null {
  const m = /format\s+filter\s*\{[\s\S]*?\brequest>uri\s+regexp\s+"((?:[^"\\]|\\.)*)"\s+"((?:[^"\\]|\\.)*)"/.exec(block)
  if (!m) return null
  const re = new RegExp(unquote(m[1]), 'g')
  const template = unquote(m[2])
  return (uri) => {
    let out = ''
    let last = 0
    re.lastIndex = 0
    for (let x = re.exec(uri); x; x = re.exec(uri)) {
      out += uri.slice(last, x.index) + expand(template, x)
      last = x.index + x[0].length
      if (x[0] === '') re.lastIndex++
    }
    return out + uri.slice(last)
  }
}

const SECRET = 'S3cr3tS3cr3tS3cr3tS3cr3t'
const QUERY_SECRET = 'Q3cr3tQ3cr3tQ3cr3tQ3cr3t'

/**
 * The addresses a filter must clean: every secret-bearing path Skirl's log
 * shortens, with what may follow it, and a query on each.
 */
export function secretAddresses(): string[] {
  const out: string[] = []
  for (const p of SECRET_PREFIXES) {
    for (const rest of ['', '.png', '/key', '/move', '/failure']) {
      out.push(
        `${p}abcdef${SECRET}${rest}`,
        `${p}abcdef${SECRET}${rest}?auth=${QUERY_SECRET}`,
        `/${p}abcdef${SECRET}${rest}`,
        `${p.replace(/\/$/, '//')}abcdef${SECRET}${rest}`,
        `https://notify.example.com${p}abcdef${SECRET}${rest}?auth=${QUERY_SECRET}`,
      )
    }
  }
  out.push(`/alerts?auth=${QUERY_SECRET}`, `/alerts?template=slack&auth=${QUERY_SECRET}`, `/v1/health?x=1&auth=${QUERY_SECRET}`, `/alerts/json?poll=1&auth=${QUERY_SECRET}`)
  return out
}

/** What in a log block's filter lets a secret through, or null. */
function caddyFilterProblem(block: string): string | null {
  let filter: ((uri: string) => string) | null
  try {
    filter = caddyURIFilter(block)
  } catch (e) {
    return `the request>uri regexp does not compile: ${String(e)}`
  }
  if (!filter) return 'no request>uri regexp filter, so the error log names each failed address whole'
  for (const a of secretAddresses()) {
    const got = filter(a)
    if (got.includes(SECRET)) return `the filter keeps the path's secret: ${a} is logged as ${got}`
    if (got.includes(QUERY_SECRET)) return `the filter keeps the query: ${a} is logged as ${got}`
  }
  if (!/\brequest>headers\s+delete\b/.test(block)) return 'the headers are not deleted, and Caddy hides only Authorization and Cookie: X-Setup-Token and X-Token are logged'
  return null
}

/**
 * What would make Caddy write a secret to a log, or null. Its default logger
 * gets the error log, whose request field has the address and the headers
 * whole: the global options must filter them out of it. A site's own log
 * directive (an access log) needs the same filter.
 */
export function caddyProblem(text: string): string | null {
  const blocks = caddyBlocks(text)
  const global = blocks[0]?.[0] === '' ? blocks[0][1] : null
  if (global === null) return 'no global options block, so the error log names each failed address whole'
  const def = /\blog\s+default\s*\{([\s\S]*)/.exec(global)
  if (!def) return 'the global options do not filter the default log (log default)'
  const p = caddyFilterProblem(def[1])
  if (p) return `the default log: ${p}`
  if (/\blog_credentials\b/.test(text)) return 'log_credentials writes Authorization headers'
  for (const [head, body] of blocks.slice(1)) {
    if (/(^|\n)\s*log(\s|$)/.test(body)) {
      const q = caddyFilterProblem(body)
      if (q) return `${head}: a log directive: ${q}`
    }
  }
  return null
}

// --- Traefik and compose files ----------------------------------------------

/**
 * What in a Traefik dynamic file or a compose file would log a query, or
 * null: Traefik's access log (on in a static option, a command flag or a
 * router's observability) or its debug level (which names an aborted
 * request's address), cloudflared's debug level (which logs each request's
 * address and headers), or a proxy this test does not read.
 */
export function textProblem(text: string): string | null {
  for (const line of text.split('\n').filter((l) => !/^\s*#/.test(l))) {
    if (/access_?logs?/i.test(line) && !/accesslogs[=:]\s*false/i.test(line)) return `turns an access log on: ${line.trim()}`
    if (/(loglevel|log-level|log\.level|TUNNEL_LOGLEVEL|TUNNEL_TRANSPORT_LOGLEVEL)\b["']?[=:\s]+["']?(debug|trace)/i.test(line)) return `a debug log names each request's address: ${line.trim()}`
    if (/^\s*image:\s*\S*\b(nginx|caddy|traefik|haproxy|httpd|envoy)\b/i.test(line)) return `starts a proxy whose configuration is not read here: ${line.trim()}`
  }
  return null
}

const CHECK: Record<Kind, (text: string) => string | null> = {
  nginx: nginxProblem,
  caddy: caddyProblem,
  traefik: textProblem,
  compose: textProblem,
  none: () => null,
}

describe('no configuration in deploy/ logs a query or a secret part of a path (AUTH6, RC1 1.1)', () => {
  it('every file in deploy/ is read', () => {
    expect(files(deploy).sort()).toEqual(Object.keys(KINDS).sort())
  })

  it("the secret-bearing paths are Skirl's own log's", () => {
    expect(SECRET_PREFIXES.sort()).toEqual(['/api/v1/files/', '/api/v1/receipts/', '/file/'])
  })

  for (const [path, kind] of Object.entries(KINDS)) {
    it(`deploy/${path}`, () => {
      expect(CHECK[kind](readFileSync(join(deploy, path), 'utf8')), `deploy/${path}`).toBeNull()
    })
  }

  it("Caddy's filter cuts each address as Skirl's log does", () => {
    const filter = caddyURIFilter(readFileSync(join(deploy, 'caddy/Caddyfile'), 'utf8'))
    expect(filter).not.toBeNull()
    const cut = filter ?? ((u: string) => u)
    expect(cut(`/api/v1/receipts/${SECRET}`)).toBe('/api/v1/receipts/…')
    expect(cut(`/api/v1/receipts/${SECRET}/failure?auth=${QUERY_SECRET}`)).toBe('/api/v1/receipts/…/failure?…')
    expect(cut(`/api/v1/receipts/${SECRET}/key`)).toBe('/api/v1/receipts/…/key')
    expect(cut(`/file/abcdef${SECRET}.png`)).toBe('/file/abcdef…')
    expect(cut(`/api/v1/files/abcdef${SECRET}`)).toBe('/api/v1/files/abcdef…')
    expect(cut(`//file/abcdef${SECRET}`)).toBe('//file/abcdef…')
    expect(cut(`/alerts?template=slack&auth=${QUERY_SECRET}`)).toBe('/alerts?…')
    // What holds no secret stays as it is.
    expect(cut('/alerts/json')).toBe('/alerts/json')
    expect(cut('/api/v1/topics/alerts')).toBe('/api/v1/topics/alerts')
    expect(cut('/v1/health')).toBe('/v1/health')
  })
})

// The configurations as 1.0.0-test.11 and 1.0.0-test.14 shipped them, and
// the ways round the checks tried while writing them: each must be refused.
const OLD_NGINX = `server {
    listen 443 ssl;
    server_name notify.example.com;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_buffering off;
    }
}
`
const TEST14_NGINX = `server {
    listen 443 ssl;
    server_name notify.example.com;
    location / {
        proxy_pass http://127.0.0.1:8080;
        access_log off;
        error_log /var/log/nginx/error.log crit;
    }
}
`
/** A server block with these lines in it, and these in its location /. */
const nginxWith = (server: string, location = '', top = '') =>
  `${top}server {\n    server_name n;\n${server}\n    location / {\n        proxy_pass http://127.0.0.1:8080;\n${location}\n    }\n}\n`
const OFF = 'access_log off;\nerror_log /dev/null;'

const caddyGlobal = (fields: string) => `{\n\tlog default {\n\t\tformat filter {\n\t\t\twrap json\n\t\t\tfields {\n${fields}\n\t\t\t}\n\t\t}\n\t}\n}\n`
const TEST14_CADDY = caddyGlobal('\t\t\t\trequest>uri regexp "\\?.*" ""')
const RC1_FIELDS = '\t\t\t\trequest>uri regexp "(/receipts/+)[^/?]+|(/files?/+[^/?]{6})[^/?]+|(\\?).*" "${1}${2}${3}…"\n\t\t\t\trequest>headers delete'

describe('the checks refuse what logs a query or a secret', () => {
  it('nginx', () => {
    expect(nginxProblem(OLD_NGINX)).toContain('no access_log')
    // test.14: both lines in location / only, and crit, which still writes
    // the request line (a full disk, a failed TLS write).
    expect(nginxProblem(TEST14_NGINX)).toContain('no access_log in the server block')
    expect(nginxProblem(nginxWith('access_log off;\nerror_log /var/log/nginx/error.log crit;'))).toContain('only /dev/null')
    expect(nginxProblem(nginxWith('access_log off;\nerror_log /var/log/nginx/error.log emerg;'))).toContain('only /dev/null')
    expect(nginxProblem(nginxWith('access_log off;\nerror_log stderr;'))).toContain('only /dev/null')
    expect(nginxProblem(nginxWith('access_log off;'))).toContain('no error_log in the server block')
    expect(nginxProblem(nginxWith('error_log /dev/null;', 'access_log off;'))).toContain('no access_log in the server block')
    expect(nginxProblem(nginxWith('access_log /var/log/nginx/access.log;\nerror_log /dev/null;'))).toContain('combined')
    expect(nginxProblem(nginxWith('access_log /var/log/nginx/access.log main;\nerror_log /dev/null;'))).toContain('does not define')
    expect(nginxProblem(nginxWith('access_log /a q;\nerror_log /dev/null;', '', "log_format q '$remote_addr \"$request\"';\n"))).toContain('$request')
    expect(nginxProblem(nginxWith('access_log /a q;\nerror_log /dev/null;', '', "log_format q escape=json '{\"u\":\"$request_uri\"}';\n"))).toContain('$request_uri')
    expect(nginxProblem(nginxWith('access_log /a q;\nerror_log /dev/null;', '', "log_format q '$uri$is_args$args';\n"))).toContain('$uri')
    expect(nginxProblem(nginxWith('access_log /a q;\nerror_log /dev/null;', '', "log_format q '$arg_auth';\n"))).toContain('$arg_auth')
    expect(nginxProblem(nginxWith('access_log /a q;\nerror_log /dev/null;', '', "log_format q '$http_x_setup_token';\n"))).toContain('$http_x_setup_token')
    // A location may not turn either back on.
    expect(nginxProblem(nginxWith(OFF, 'error_log /var/log/nginx/error.log crit;'))).toContain('location /: error_log')
    expect(nginxProblem(nginxWith(OFF, 'access_log /var/log/nginx/access.log;'))).toContain('location /: access_log')
    expect(nginxProblem(nginxWith(OFF, '    }\n    location /x {\n        error_log /e;'))).toContain('location /x')
    // A second server block without the lines.
    expect(nginxProblem(`${nginxWith(OFF)}server {\n    listen 80;\n    return 301 https://$host$request_uri;\n}\n`)).toContain('no access_log')
    // A comment does not count as the line.
    expect(nginxProblem(nginxWith('# access_log off;\nerror_log /dev/null;'))).toContain('no access_log')
    // What passes: off, or a format without the address, and errors to /dev/null, in the server block.
    expect(nginxProblem(nginxWith(OFF))).toBeNull()
    expect(nginxProblem(nginxWith('access_log /a q;\nerror_log /dev/null crit;', '', "log_format q '$remote_addr $request_method $status';\n"))).toBeNull()
    expect(nginxProblem(nginxWith(OFF, 'access_log off;'))).toBeNull()
  })

  it('Caddy', () => {
    expect(caddyProblem('notify.example.com {\n\treverse_proxy 127.0.0.1:8080\n}\n')).toContain('no global options')
    expect(caddyProblem('{\n\temail a@b.c\n}\nnotify.example.com {\n\treverse_proxy 127.0.0.1:8080\n}\n')).toContain('do not filter')
    // test.14: the query out, but the receipt token, the file's id and the headers kept.
    expect(caddyProblem(`${TEST14_CADDY}n {\n\treverse_proxy x\n}\n`)).toContain("keeps the path's secret")
    expect(caddyProblem(`${caddyGlobal('\t\t\t\trequest>uri regexp "(/receipts/+)[^/?]+|(/files?/+[^/?]{6})[^/?]+" "${1}${2}…"\n\t\t\t\trequest>headers delete')}n {\n\treverse_proxy x\n}\n`)).toContain('keeps the query')
    expect(caddyProblem(`${caddyGlobal('\t\t\t\trequest>uri regexp "(/api/v1/receipts/)[^/?]+|(\\?).*" "${1}${2}…"\n\t\t\t\trequest>headers delete')}n {\n\treverse_proxy x\n}\n`)).toContain("keeps the path's secret")
    expect(caddyProblem(`${caddyGlobal('\t\t\t\trequest>uri regexp "(/receipts/+)[^/?]+|(/files?/+[^/?]{6})[^/?]+|(\\?).*" "${1}${2}${3}…"')}n {\n\treverse_proxy x\n}\n`)).toContain('headers are not deleted')
    expect(caddyProblem(`${caddyGlobal('\t\t\t\trequest>uri regexp "(" ""')}n {\n\treverse_proxy x\n}\n`)).toContain('does not compile')
    const global = caddyGlobal(RC1_FIELDS)
    expect(caddyProblem(`${global}n {\n\treverse_proxy x\n}\n`)).toBeNull()
    expect(caddyProblem(`${global}n {\n\treverse_proxy x\n\tlog\n}\n`)).toContain('a log directive')
    expect(caddyProblem(`${global}n {\n\treverse_proxy x\n\tlog {\n\t\toutput file /var/log/caddy/n.log\n\t}\n}\n`)).toContain('a log directive')
    expect(caddyProblem(`${global.replace('{\n\tlog', '{\n\tservers {\n\t\tlog_credentials\n\t}\n\tlog')}n {\n\treverse_proxy x\n}\n`)).toContain('log_credentials')
    expect(caddyProblem(`{\n\t# log default { format filter { fields { request>uri regexp "\\?.*" "" } } }\n}\nn {\n\treverse_proxy x\n}\n`)).toContain('do not filter')
  })

  it('Traefik and compose files', () => {
    expect(textProblem('    command: --providers.docker --accesslog=true')).toContain('access log')
    expect(textProblem('accessLog:\n  filePath: /logs/access.log')).toContain('access log')
    expect(textProblem('      - traefik.http.routers.skirl.observability.accesslogs=true')).toContain('access log')
    expect(textProblem('      - traefik.http.routers.skirl.observability.accesslogs=false')).toBeNull()
    expect(textProblem('    command: --providers.docker --log.level=DEBUG')).toContain('debug')
    expect(textProblem('    command: tunnel --no-autoupdate --loglevel debug run')).toContain('debug')
    expect(textProblem('      TUNNEL_LOGLEVEL: debug')).toContain('debug')
    expect(textProblem('    image: nginx:1.30')).toContain('not read here')
    expect(textProblem('    image: cloudflare/cloudflared:2026.11.2\n    command: tunnel --no-autoupdate run')).toBeNull()
  })
})
