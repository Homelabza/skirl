# Behind a reverse proxy

Browsers and phones allow push notifications only over HTTPS, and Skirl serves plain HTTP: a reverse proxy in front of it holds the certificate. To set one up from an empty folder, follow your proxy's section of the [installation guide](install.md) (Cloudflare Tunnel, Traefik, Caddy or nginx): every file whole, and a check after every step. This page is the reference: what any proxy must do, and each proxy's tested configuration with the command that shows it took.

## What any proxy must do

Pass the Host header through, say that the visitor came over HTTPS (`X-Forwarded-Proto`) and who they are (`X-Forwarded-For`), let WebSockets through, not buffer responses, and keep idle connections open for at least a minute.

**You do not have to get this right by reading.** Open Skirl through the proxy and run the setup wizard's connection test (step 3, or **Run setup again** in **Admin → Diagnostics** later). It checks each of those from your browser, names the proxy it finds, and shows the exact lines to add for it. When the proxy passes on the visitor's address or HTTPS but proxy mode is off, the check fails and offers **Trust this proxy**, which turns proxy mode on and trusts that proxy alone, its address or its network, so rate limits and sign-ins see each visitor's own address ([Skirl is behind a reverse proxy](help/admin-settings.md#skirl-is-behind-a-reverse-proxy), [Fixing the proxy from the page](help/diagnostics.md#fixing-the-proxy-from-the-page)). Unless told otherwise Skirl trusts only a proxy on the same machine.

The configurations below are the wizard's own (they come from the same table), CI runs each against the real proxy, and copies are in [`deploy/`](../deploy). They expect Skirl on the same machine at `127.0.0.1:8080` (in Docker: `ports: ["127.0.0.1:8080:8080"]`; as a binary: `SKIRL_LISTEN=127.0.0.1:8080`). For a proxy in Docker, use Skirl's container name instead, such as `skirl:8080`.

Whatever the proxy, this is the check that it works, from any computer:

```sh
curl -s https://notify.example.com/v1/health
```

```text
{"healthy":true}
```

## nginx

Put this in `/etc/nginx/conf.d/skirl.conf`, with your host name and certificate. Every line in the `location` block matters, and the wizard says which one is missing, except `client_max_body_size 0;`: without it nginx refuses every upload over 1 MB with a 413 of its own, and with it Skirl's own [Largest file](help/admin-settings.md#largest-file) decides. The `access_log` and `error_log` lines in each `server` block keep tokens and file links out of nginx's logs ([What the proxy logs](#what-the-proxy-logs)); the wizard cannot see them, so copy them as they are.

<!-- generated:nginx -->
```nginx
server {
    listen 80;
    server_name notify.example.com;
    # Plain HTTP: the same address on HTTPS. Nothing logged, as below.
    access_log off;
    error_log /dev/null;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    server_name notify.example.com;
    ssl_certificate /etc/letsencrypt/live/notify.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/notify.example.com/privkey.pem;
    # nginx's logs would keep each address whole (?auth= tokens, receipt tokens, file links), its error log at every level; Skirl logs every request itself, without them.
    access_log off;
    error_log /dev/null;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_buffering off;
        proxy_read_timeout 300s;
        client_max_body_size 0;
    }
}
```
<!-- end:nginx -->

Check the configuration, then load it:

```sh
sudo nginx -t && sudo systemctl reload nginx
```

`nginx -t` ends with `nginx: configuration file /etc/nginx/nginx.conf test is successful`. Then the health check above.

## Caddy

Caddy gets the certificate and passes everything on by itself; this is the whole Caddyfile. The block at the top is Caddy's global options: it keeps tokens, file links and headers out of Caddy's error log ([What the proxy logs](#what-the-proxy-logs)). A Caddyfile has one such block, first; if yours has one, put the `log default` lines in it.

<!-- generated:caddy -->
```caddy
{
	# Caddy's error log would name each failed request whole: cut receipt tokens, file ids and the query (?auth=) out of its address, and drop its headers.
	log default {
		format filter {
			wrap json
			fields {
				request>uri regexp "(/receipts/+)[^/?]+|(/files?/+[^/?]{6})[^/?]+|(\?).*" "${1}${2}${3}…"
				request>headers delete
			}
		}
	}
}

notify.example.com {
	reverse_proxy 127.0.0.1:8080
}
```
<!-- end:caddy -->

Load it:

```sh
sudo systemctl reload caddy
```

`systemctl status caddy` shows `active (running)`, and the health check above answers once the certificate is there (a few seconds the first time).

## Traefik

A router and a service for Traefik's file provider (`providers.file` in the static configuration). Add a certificate resolver under `tls:` if Traefik should get the certificate. For Traefik in Docker, the labels in the installation guide's [Traefik section](install.md#traefik-that-is-already-running) do the same.

<!-- generated:traefik -->
```yaml
http:
  routers:
    skirl:
      rule: Host(`notify.example.com`)
      service: skirl
      tls: {}
    skirl-http:
      rule: Host(`notify.example.com`)
      entryPoints:
        - web
      middlewares:
        - skirl-https
      service: skirl
  middlewares:
    skirl-https:
      redirectScheme:
        scheme: https
        permanent: true
  services:
    skirl:
      loadBalancer:
        servers:
          - url: http://127.0.0.1:8080
```
<!-- end:traefik -->

Traefik reads the file provider's changes by itself. Its dashboard (when on) lists the router `skirl` as enabled, and the health check above answers.

If Traefik itself sits behind another proxy (a load balancer, Cloudflare), it replaces their forwarded headers: trust that proxy on Traefik's entry point (`forwardedHeaders.trustedIPs`). The wizard notices and shows the lines.

## Nginx Proxy Manager

Edit the proxy host, point it at Skirl's address and port 8080, and switch on **Websockets Support**. Then the health check above. If a check in the wizard still fails, it shows nginx lines to paste into the proxy host's **Advanced** box.

## Cloudflare

Through a Cloudflare Tunnel, follow the installation guide's [Cloudflare Tunnel section](install.md#cloudflare-tunnel): the tunnel sends the name straight to the container, and WebSockets and Skirl's streams pass without extra settings.

With Cloudflare's proxy (the orange cloud) in front of your own proxy instead, **WebSockets** must be on for the domain (Network settings). If a check still fails behind Cloudflare, the proxy between Cloudflare and Skirl needs the fix: pick it in the wizard under "Show for another proxy".

## HSTS and port 80

Every configuration above answers plain HTTP on port 80 with a permanent redirect to the same address on HTTPS: nginx with its first `server` block, Caddy by itself, Traefik with the router `skirl-http` on its entry point `web`. None of them sends `Strict-Transport-Security` (HSTS): Skirl sends it itself, once an admin has turned on **Admin → Settings → HTTPS only** from a page on HTTPS at the name ([HTTPS only](help/admin-settings.md#https-only)), and the proxies pass it on. So it is never sent before you know HTTPS works, never over plain HTTP (which browsers ignore, RFC 6797 section 7.2), and turning it off in Skirl makes browsers forget it.

What Skirl sends, and why:

- **One name, a year.** `max-age=31536000`, renewed by every answer over HTTPS, for the name it was turned on at and no other. Never `includeSubDomains`: a policy for a parent name would reach every machine under it, and those that cannot do HTTPS would become unreachable (RFC 6797 section 14.5). Never `preload`: once on browsers' built-in list a name takes months to come off it ([hstspreload.org](https://hstspreload.org/)).
- **Never an IP address or a local name.** Browsers never keep HSTS for an IP address (RFC 6797 section 8.1.1). For names only a local network knows (`.local`, `.lan`, `.home.arpa`, `.internal`, a name without a dot) no public certificate authority issues a certificate, and with HSTS a browser lets nobody click through a certificate warning (sections 8.4 and 12.1): every phone or computer that does not trust your own certificate could not open Skirl at all. HSTS also covers every port of the name (Appendix B; section 8.3 keeps the port and changes only the scheme), so `http://nas.lan:5000` would stop working for anything else on that machine.
- **Undone from Skirl.** Turned off, Skirl answers `max-age=0` over HTTPS for a year, which makes each browser that visits forget it (section 6.1.1). A browser cannot be told that over plain HTTP, so keep HTTPS working until browsers have been back.

If you would rather your proxy sent HSTS (for a local name whose certificate every device trusts, say), add it there and leave Skirl's off: a browser reads only the first of two such headers (section 8.1). nginx: `add_header Strict-Transport-Security "max-age=31536000" always;` in the HTTPS `server` block. Caddy: `header Strict-Transport-Security "max-age=31536000"` in the site block. Traefik: a `headers` middleware with `stsSeconds: 31536000`.

## What the proxy logs

Some addresses carry a secret. Tools that cannot send a header carry the token after `?auth=` or `&auth=` ([Slack-compatible webhooks](help/slack.md)); a browser's delivery receipts carry theirs in the path (`/api/v1/receipts/<code>`); and a file's link (`/file/<id>`, and the app's `/api/v1/files/<id>`) is all anyone needs to download it. Skirl's own log never holds a query or a receipt code, and cuts a file's id to its first 6 characters ([What the server logs](help/privacy.md#what-the-server-logs)). A proxy that logs addresses whole keeps these wherever its logs go, for as long as they are kept, and some log headers too. So the configurations above write no query, receipt code, whole file link or request header to any log, whatever fails: Skirl stopped or restarting, a stream cut short, a timeout, a bad request, a TLS error.

- **nginx** adds the request line, query and all, the address it passed the request on to, and the `Host` and `Referer` to every error it logs about a request, at every level: `crit` too, which is what it logs when a request's body cannot be written to its temporary files (a full disk) or a TLS write fails. Its access log writes each request line whole. So each `server` block turns the access log off and sends the error log to `/dev/null`. In the `server` block, not in `location`: a request nginx refuses before it picks a location (a bad request, plain HTTP on the HTTPS port) is logged with the server's settings. nginx then writes nothing about this site's connections and requests; its start, its workers and its other sites still go to its main error log, and Skirl logs every request itself. To see why nginx answers 502 or 504, change `/dev/null` to a file for a while, knowing that it keeps those addresses whole, tokens included.
- **Caddy** keeps no access log unless the Caddyfile asks for one. At its default level its error log names each request that fails with a 5xx (Skirl stopped or restarting) or whose answer is cut short, with its address and its headers; Caddy hides only `Authorization`, `Cookie` and their proxy forms, not the setup token's `X-Setup-Token` or ntfy's `X-Token`. A request it refuses itself (a bad request, a TLS error) is not logged, nor a 4xx answer, except at its `debug` level. The global options above cut the address as Skirl's own log does (a receipt code becomes `…`, a file's id keeps its first 6 characters, the query becomes `?…`, as in `"uri":"/api/v1/receipts/…/key"`) and drop the headers. It is one `regexp` filter, which Caddy 2.6 (the version Ubuntu 24.04 and 26.04 ship) understands. If you add a `log` directive for an access log, give it the same `format filter`.
- **Traefik**: Skirl's files add a router and a service and change nothing else in your Traefik, its logs included. At Traefik's default level (`ERROR`) its log names no request: Skirl not answering, a timeout or a stream cut short is logged at `DEBUG`, and a bad request not at all. At `DEBUG` a request cut short is logged with its address, query and all (`Request has been aborted [… - /alerts/json?auth=…]`). Traefik keeps no access log unless your static configuration turns it on (`accessLog`); if yours does, each line holds the address with its query. To leave Skirl's requests out of it, add `observability: {accessLogs: false}` to Skirl's router yourself (Traefik 3.3 or newer), or the label `traefik.http.routers.skirl.observability.accesslogs=false`.
- **Cloudflare Tunnel**: `cloudflared` names requests (address and headers) only at its `debug` log level; a request it cannot pass on is logged with the error alone. The compose file leaves it at its default.
- **Nginx Proxy Manager**: it writes each proxy host's requests, address and query included, to `/data/logs/proxy-host-<n>_access.log` and its warnings to `…_error.log`. Keep those files as private as the tokens, or give tools a header with the token where they can send one.

CI reads every file in [`deploy/`](../deploy) for a log that would keep one of these (`web/tools/proxyLogs.test.ts`, which takes the paths that hold a secret from Skirl's own log code). It sends each of them, with `?auth=` and tokens in headers, through the real nginx, Caddy and Traefik: with Skirl answering, with Skirl down, with an upstream that breaks off or never answers, as bad requests and as plain HTTP on the HTTPS port. Then it searches everything each proxy printed and every file in its container (`web/e2e/proxies.spec.ts`).

## Flags

The wizard keeps the public address and the proxy setting in the database. If you would rather fix them at start-up, `--base-url`, `--behind-proxy` and `--trusted-proxies` (or `SKIRL_BASE_URL`, `SKIRL_BEHIND_PROXY`, `SKIRL_TRUSTED_PROXIES`) win over the stored values, and the web app shows them as fixed, naming the flag or variable: [Configuration variables](help/configuration.md).
