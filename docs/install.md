# Installing Skirl

Skirl is one program with the web app inside. Pick the way your browser and phone will reach it, follow that one section from an empty folder to the end, and it ends with the address open in your browser. After every step there is one command and the exact answer that means the step worked: if you get something else, stop there.

| How it is reached | Follow |
|---|---|
| Only at home, by its address on your network (plain HTTP) | [At home, no proxy](#at-home-no-proxy) |
| From anywhere, through a Cloudflare Tunnel | [Cloudflare Tunnel](#cloudflare-tunnel) |
| From anywhere, through a Traefik you already run in Docker | [Traefik that is already running](#traefik-that-is-already-running) |
| From anywhere, through Caddy on the same machine | [Caddy](#caddy) |
| From anywhere, through nginx on the same machine | [nginx](#nginx) |
| As a program on Linux, without Docker | [The binary with systemd](#the-binary-with-systemd) |

The Docker paths need Docker with Compose (`docker compose version` prints a version). Phones and browsers allow notifications only over HTTPS, so for real use pick a path with a proxy or the tunnel. Every example uses `notify.example.com` for your server's name and `/opt/docker/skirl` for its folder: use your own.

If it runs but does not open in your browser: [It works on the server but not in my browser](help/troubleshooting.md#it-works-on-the-server-but-not-in-my-browser).

To hear about your other containers too (a crash, an out-of-memory kill, a failing health check), add the Docker companion afterwards: [Docker containers](help/docker.md).

Every path but the Cloudflare Tunnel is followed in CI as written here, each step's command and its check, on Ubuntu 26.04 LTS (amd64) with Ubuntu's own Docker, Caddy and nginx packages, a test certificate in place of Let's Encrypt's and a local copy of the release in place of GitHub's: that is the system this guide is proven on.

<!-- path: lan -->
## At home, no proxy

Skirl on a machine at home, opened by its address on your network, such as `http://192.168.1.20:8080`. Plain HTTP works for the web app, sending messages and the inbox. It does not give push notifications (browsers allow them only over HTTPS, or on the machine itself as `localhost`), and an iPhone cannot add it to the Home Screen as an app. Add a proxy or the tunnel later; the data stays.

**1. Make the folder.**

<!-- run -->
```sh
sudo mkdir -p /opt/docker/skirl && sudo chown "$USER" /opt/docker/skirl && cd /opt/docker/skirl
```

<!-- check -->
```sh
pwd
```

<!-- output -->
```text
/opt/docker/skirl
```

**2. Make `.env`**, the settings, with a setup token of its own:

<!-- run -->
```sh
printf 'SKIRL_SETUP_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env
```

The file, whole:

```sh
SKIRL_SETUP_TOKEN=<64 random hex characters>
```

- `SKIRL_SETUP_TOKEN`: the wizard asks for it before it creates the first admin, so nobody else on your network gets there first. Once an admin exists it does nothing. Keep it until then: `cat .env` shows it.

<!-- check -->
```sh
grep -Ec '^SKIRL_SETUP_TOKEN=[0-9a-f]{64}$' .env
```

<!-- output -->
```text
1
```

**3. Make `compose.yml`** with exactly this:

<!-- file: compose.yml -->
```yaml
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1.0.0-rc.7
    container_name: skirl
    restart: unless-stopped
    env_file:
      - .env
    ports:
      - "8080:8080"
    volumes:
      - data:/data
volumes:
  data:
```

- `image`: Skirl's image and its tag; which tags exist when: [Images and tags](#images-and-tags).
- `container_name`: the container is called `skirl`, so the commands here can name it.
- `restart`: it starts again after a crash or a reboot, unless you stopped it.
- `env_file`: the settings from `.env`.
- `ports`: port 8080 of this machine reaches Skirl.
- `volumes`: everything Skirl keeps (database, files, keys) is in the volume `data`, which outlives the container.

<!-- check -->
```sh
docker compose config --quiet && echo ok
```

<!-- output -->
```text
ok
```

**4. Start it.**

<!-- run -->
```sh
docker compose up -d
```

<!-- check -->
```sh
docker inspect -f '{{.State.Health.Status}}' skirl
```

<!-- output -->
```text
healthy
```

It says `starting` for a few seconds first.

**5. Ask it from another computer on your network**, with this machine's address (`hostname -I` on the machine prints it):

<!-- check -->
```sh
curl -s http://192.168.1.20:8080/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

**6. Open the address.** Open `http://192.168.1.20:8080`: the wizard asks for the setup token, then creates your admin and checks the rest with you. This is what the page asks for first:

<!-- check -->
```sh
curl -s http://192.168.1.20:8080/api/v1/setup/state
```

<!-- output -->
```text
{"needs_admin":true,"token_required":true,"completed":false}
```
<!-- /path -->

<!-- path: tunnel -->
## Cloudflare Tunnel

Skirl reached from anywhere at `https://notify.example.com` through a Cloudflare Tunnel: no port opened at home, Cloudflare holds the certificate. `cloudflared` and Skirl share a Docker network, and the tunnel sends the name straight to the container, `http://skirl:8080`. WebSockets and Skirl's long-lived streams pass a tunnel without extra settings (Skirl sends a keepalive every 45 seconds, inside Cloudflare's 125-second limit).

This path was run by hand on 2026-11-26; CI cannot run it, because it needs a Cloudflare account and a real domain. You need a domain whose DNS is on Cloudflare.

**1. Make the tunnel.** In the Cloudflare dashboard: **Networking → Tunnels → Create a tunnel**, type **Cloudflared**, give it a name. Of the install command it shows, copy only the long token after `--token`. Then, on the tunnel's **Routes** tab: **Add route → Published application**: **Hostname** `notify` and your domain, **Service URL** `http://skirl:8080`. Adding the route makes the DNS record for the name: a CNAME to `<tunnel ID>.cfargotunnel.com`, proxied. Do not make an A record for the name yourself.

<!-- by hand -->
```sh
dig +short notify.example.com
```

It answers with Cloudflare's addresses (such as `104.21.x.x` and `172.67.x.x`), not one of yours.

**2. Make the folder.**

<!-- run -->
```sh
sudo mkdir -p /opt/docker/skirl && sudo chown "$USER" /opt/docker/skirl && cd /opt/docker/skirl
```

<!-- check -->
```sh
pwd
```

<!-- output -->
```text
/opt/docker/skirl
```

**3. Make `.env`**, Skirl's settings:

<!-- run -->
```sh
printf 'SKIRL_BASE_URL=https://notify.example.com\nSKIRL_SETUP_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env
```

The file, whole:

```sh
# /opt/docker/skirl/.env
SKIRL_BASE_URL=https://notify.example.com
SKIRL_SETUP_TOKEN=<output of: openssl rand -hex 32>
```

- `SKIRL_BASE_URL`: the address people use. Links in notifications and the phone install link use it, and the web app shows it as fixed, set here.
- `SKIRL_SETUP_TOKEN`: the address is on the internet from the moment the tunnel runs, so the wizard asks for this before it creates the first admin. Once an admin exists it does nothing.

and `tunnel.env`, the tunnel's token, kept out of Skirl's settings:

<!-- run -->
```sh
printf 'TUNNEL_TOKEN=%s\n' 'paste-the-tunnel-token-here' > tunnel.env && chmod 600 .env tunnel.env
```

<!-- check -->
```sh
grep -c . .env tunnel.env
```

<!-- output -->
```text
.env:2
tunnel.env:1
```

**4. Make the shared network**, once per machine (if `cloudflared` already runs here, connect it instead: `docker network connect proxy <its container>`, and leave its service out of the file below):

<!-- run -->
```sh
docker network create proxy
```

<!-- check -->
```sh
docker network inspect -f '{{.Name}}' proxy
```

<!-- output -->
```text
proxy
```

**5. Make `compose.yml`** with exactly this ([`deploy/cloudflare-tunnel/compose.yml`](../deploy/cloudflare-tunnel/compose.yml)):

<!-- file: compose.yml -->
```yaml
# /opt/docker/skirl/compose.yml: Skirl behind a Cloudflare Tunnel, as the
# install guide sets it up:
# https://github.com/homelabza/skirl/blob/main/docs/install.md#cloudflare-tunnel
# The tunnel's route sends notify.example.com to http://skirl:8080 on the
# network both containers join.
# .env holds SKIRL_SETUP_TOKEN, which the setup wizard asks for before it
# creates the first admin.
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1.0.0-rc.7
    container_name: skirl
    restart: unless-stopped
    env_file:
      - .env
    volumes:
      - data:/data
    networks:
      - proxy
  cloudflared:
    image: cloudflare/cloudflared:2026.11.2
    container_name: cloudflared
    restart: unless-stopped
    command: tunnel --no-autoupdate run
    env_file:
      - tunnel.env
    networks:
      - proxy
volumes:
  data:
networks:
  proxy:
    external: true
```

- Skirl publishes no port: only `cloudflared`, on the same network, reaches it, by its name `skirl`.
- `cloudflared` reads its token from `tunnel.env` (`TUNNEL_TOKEN`) and connects out to Cloudflare. Its image is pinned to a release (2026.11.2, checked 2026-11-26); raise it when Cloudflare releases a newer one. It is made for amd64 and arm64 only, not for a 32-bit Raspberry Pi OS.
- `networks: proxy: external: true`: the network made in step 4, which both join.

<!-- check -->
```sh
docker compose config --quiet && echo ok
```

<!-- output -->
```text
ok
```

**6. Start it.**

<!-- run -->
```sh
docker compose up -d
```

<!-- check -->
```sh
docker inspect -f '{{.State.Health.Status}}' skirl
```

<!-- output -->
```text
healthy
```

In the dashboard the tunnel now says **Healthy**.

**7. Ask it through the tunnel**, from any computer:

<!-- check -->
```sh
curl -s https://notify.example.com/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

**8. Open the address.** Open `https://notify.example.com`: the wizard asks for the setup token (`cat .env` shows it), creates your admin and checks the rest; at its connection step, **Trust this proxy** trusts `cloudflared`. This is what the page asks for first:

<!-- check -->
```sh
curl -s https://notify.example.com/api/v1/setup/state
```

<!-- output -->
```text
{"needs_admin":true,"token_required":true,"completed":false}
```
<!-- /path -->

<!-- path: traefik -->
## Traefik that is already running

Skirl joins the Docker network of a Traefik you already run, which holds the certificate for `notify.example.com`. This assumes a Traefik with the Docker provider, an entry point `websecure` on port 443 that does TLS for its routers (a certificate resolver), and a network called `proxy` it is on, and an entry point `web` on port 80 for plain HTTP; change the names in the labels to yours. If your `websecure` routers need a resolver named, add `traefik.http.routers.skirl.tls.certresolver=<yours>`.

**1. Make the folder.**

<!-- run -->
```sh
sudo mkdir -p /opt/docker/skirl && sudo chown "$USER" /opt/docker/skirl && cd /opt/docker/skirl
```

<!-- check -->
```sh
docker network inspect -f '{{.Name}}' proxy && pwd
```

<!-- output -->
```text
proxy
/opt/docker/skirl
```

**2. Make `.env`**, the settings:

<!-- run -->
```sh
printf 'SKIRL_BASE_URL=https://notify.example.com\nSKIRL_SETUP_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env && chmod 600 .env
```

The file, whole:

```sh
# /opt/docker/skirl/.env
SKIRL_BASE_URL=https://notify.example.com
SKIRL_SETUP_TOKEN=<output of: openssl rand -hex 32>
```

- `SKIRL_BASE_URL`: the address people use. Links in notifications and the phone install link use it, and the web app shows it as fixed, set here.
- `SKIRL_SETUP_TOKEN`: the address is on the internet as soon as Skirl starts, so the wizard asks for this before it creates the first admin. Once an admin exists it does nothing.

<!-- check -->
```sh
grep -Ec '^(SKIRL_BASE_URL=https://notify.example.com|SKIRL_SETUP_TOKEN=[0-9a-f]{64})$' .env
```

<!-- output -->
```text
2
```

**3. Make `compose.yml`** with exactly this ([`deploy/traefik/compose.yml`](../deploy/traefik/compose.yml)):

<!-- file: compose.yml -->
```yaml
# /opt/docker/skirl/compose.yml: Skirl behind a Traefik already running
# in Docker, as the install guide sets it up:
# https://github.com/homelabza/skirl/blob/main/docs/install.md#traefik-that-is-already-running
# Traefik finds it by its labels on the network both share and sends
# notify.example.com to port 8080.
# .env holds SKIRL_SETUP_TOKEN, which the setup wizard asks for before it
# creates the first admin.
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1.0.0-rc.7
    container_name: skirl
    restart: unless-stopped
    env_file:
      - .env
    volumes:
      - data:/data
    networks:
      - proxy
    labels:
      - traefik.enable=true
      - traefik.docker.network=proxy
      - traefik.http.routers.skirl.rule=Host(`notify.example.com`)
      - traefik.http.routers.skirl.entrypoints=websecure
      - traefik.http.services.skirl.loadbalancer.server.port=8080
      # Plain HTTP on the entry point web (port 80): to the same address on HTTPS.
      - traefik.http.routers.skirl-http.rule=Host(`notify.example.com`)
      - traefik.http.routers.skirl-http.entrypoints=web
      - traefik.http.routers.skirl-http.middlewares=skirl-https
      - traefik.http.middlewares.skirl-https.redirectscheme.scheme=https
      - traefik.http.middlewares.skirl-https.redirectscheme.permanent=true
volumes:
  data:
networks:
  proxy:
    external: true
```

- No published port: Traefik reaches Skirl on the network.
- The labels: Traefik may route to it (`enable`), over the network `proxy`, for the name `notify.example.com` on the entry point `websecure`, to its port 8080. The router `skirl-http` sends plain HTTP for that name on the entry point `web` to the same address on HTTPS. If your `web` entry point redirects everything already (`entryPoints.web.http.redirections`), or has another name, leave those five lines out or rename it; without a `web` entry point Traefik skips that router and logs why.

<!-- check -->
```sh
docker compose config --quiet && echo ok
```

<!-- output -->
```text
ok
```

**4. Start it.**

<!-- run -->
```sh
docker compose up -d
```

<!-- check -->
```sh
docker inspect -f '{{.State.Health.Status}}' skirl
```

<!-- output -->
```text
healthy
```

**5. Ask it through Traefik:**

<!-- check -->
```sh
curl -s https://notify.example.com/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

**6. Open the address.** Open `https://notify.example.com`: the wizard asks for the setup token (`cat .env` shows it), creates your admin and checks the rest; at its connection step, **Trust this proxy** trusts Traefik. If Traefik itself sits behind another proxy, the wizard shows the lines for Traefik's `forwardedHeaders.trustedIPs`. This is what the page asks for first:

<!-- check -->
```sh
curl -s https://notify.example.com/api/v1/setup/state
```

<!-- output -->
```text
{"needs_admin":true,"token_required":true,"completed":false}
```
<!-- /path -->

<!-- path: caddy -->
## Caddy

Caddy on the machine, in front of Skirl in Docker. Caddy gets the certificate for `notify.example.com` by itself, so the name must already point at this machine and ports 80 and 443 must reach it.

**1. Install Caddy** as [its own instructions](https://caddyserver.com/docs/install) say for your system (on Debian and Ubuntu, from Caddy's package repository).

<!-- check -->
```sh
systemctl is-active caddy
```

<!-- output -->
```text
active
```

**2. Make the folder.**

<!-- run -->
```sh
sudo mkdir -p /opt/docker/skirl && sudo chown "$USER" /opt/docker/skirl && cd /opt/docker/skirl
```

<!-- check -->
```sh
pwd
```

<!-- output -->
```text
/opt/docker/skirl
```

**3. Make `.env`**, the settings:

<!-- run -->
```sh
printf 'SKIRL_BASE_URL=https://notify.example.com\nSKIRL_SETUP_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env && chmod 600 .env
```

The file, whole:

```sh
SKIRL_BASE_URL=https://notify.example.com
SKIRL_SETUP_TOKEN=<output of: openssl rand -hex 32>
```

- `SKIRL_BASE_URL`: the address people use. Links in notifications and the phone install link use it, and the web app shows it as fixed, set here.
- `SKIRL_SETUP_TOKEN`: the address is on the internet as soon as Caddy serves it, so the wizard asks for this before it creates the first admin. Once an admin exists it does nothing.

<!-- check -->
```sh
grep -Ec '^(SKIRL_BASE_URL=https://notify.example.com|SKIRL_SETUP_TOKEN=[0-9a-f]{64})$' .env
```

<!-- output -->
```text
2
```

**4. Make `compose.yml`** with exactly this:

<!-- file: compose.yml -->
```yaml
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1.0.0-rc.7
    container_name: skirl
    restart: unless-stopped
    env_file:
      - .env
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - data:/data
volumes:
  data:
```

`127.0.0.1:8080:8080`: only programs on this machine, Caddy among them, reach Skirl directly; everyone else comes through Caddy.

<!-- check -->
```sh
docker compose config --quiet && echo ok
```

<!-- output -->
```text
ok
```

**5. Start it.**

<!-- run -->
```sh
docker compose up -d
```

<!-- check -->
```sh
curl -s http://127.0.0.1:8080/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

**6. Tell Caddy.** Make `Caddyfile` with exactly this ([`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile), the setup wizard's own, tested against Caddy in CI), then put it in place:

<!-- file: Caddyfile -->
```caddy
# Caddy in front of Skirl: this is all it needs. Caddy gets the certificate itself,
# and answers plain HTTP on port 80 with a redirect to the same address on HTTPS.
# Change notify.example.com, then: caddy reload --config /etc/caddy/Caddyfile
# Skirl listens on 127.0.0.1:8080 (skirl serve --listen 127.0.0.1:8080).
# Made from the setup wizard's fix table and tested against the real proxy in Skirl's CI.
# HSTS: none here. Skirl sends it itself once you turn on Admin → Settings → HTTPS only, and turning it off there undoes it.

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

<!-- run -->
```sh
sudo cp Caddyfile /etc/caddy/Caddyfile && sudo systemctl reload caddy
```

<!-- check -->
```sh
curl -s https://notify.example.com/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

The first answer can take a few seconds while Caddy gets the certificate.

**7. Open the address.** Open `https://notify.example.com`: the wizard asks for the setup token (`cat .env` shows it), creates your admin and checks the rest; at its connection step, **Trust this proxy** trusts Caddy. This is what the page asks for first:

<!-- check -->
```sh
curl -s https://notify.example.com/api/v1/setup/state
```

<!-- output -->
```text
{"needs_admin":true,"token_required":true,"completed":false}
```
<!-- /path -->

<!-- path: nginx -->
## nginx

nginx on the machine, in front of Skirl in Docker, with a certificate from Let's Encrypt. The name `notify.example.com` must already point at this machine, and ports 80 and 443 must reach it.

**1. Install nginx and get the certificate.**

<!-- run -->
```sh
sudo apt-get install -y nginx
```

<!-- by hand -->
```sh
sudo apt-get install -y certbot python3-certbot-nginx
sudo certbot certonly --nginx -d notify.example.com
```

<!-- check -->
```sh
sudo test -f /etc/letsencrypt/live/notify.example.com/fullchain.pem && echo ok
```

<!-- output -->
```text
ok
```

**2. Make the folder.**

<!-- run -->
```sh
sudo mkdir -p /opt/docker/skirl && sudo chown "$USER" /opt/docker/skirl && cd /opt/docker/skirl
```

<!-- check -->
```sh
pwd
```

<!-- output -->
```text
/opt/docker/skirl
```

**3. Make `.env`**, the settings:

<!-- run -->
```sh
printf 'SKIRL_BASE_URL=https://notify.example.com\nSKIRL_SETUP_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env && chmod 600 .env
```

The file, whole:

```sh
SKIRL_BASE_URL=https://notify.example.com
SKIRL_SETUP_TOKEN=<output of: openssl rand -hex 32>
```

- `SKIRL_BASE_URL`: the address people use. Links in notifications and the phone install link use it, and the web app shows it as fixed, set here.
- `SKIRL_SETUP_TOKEN`: the address is on the internet as soon as nginx serves it, so the wizard asks for this before it creates the first admin. Once an admin exists it does nothing.

<!-- check -->
```sh
grep -Ec '^(SKIRL_BASE_URL=https://notify.example.com|SKIRL_SETUP_TOKEN=[0-9a-f]{64})$' .env
```

<!-- output -->
```text
2
```

**4. Make `compose.yml`** with exactly this:

<!-- file: compose.yml -->
```yaml
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1.0.0-rc.7
    container_name: skirl
    restart: unless-stopped
    env_file:
      - .env
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - data:/data
volumes:
  data:
```

`127.0.0.1:8080:8080`: only programs on this machine, nginx among them, reach Skirl directly; everyone else comes through nginx.

<!-- check -->
```sh
docker compose config --quiet && echo ok
```

<!-- output -->
```text
ok
```

**5. Start it.**

<!-- run -->
```sh
docker compose up -d
```

<!-- check -->
```sh
curl -s http://127.0.0.1:8080/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

**6. Tell nginx.** Make `skirl.conf` with exactly this ([`deploy/nginx/skirl.conf`](../deploy/nginx/skirl.conf), the setup wizard's own, tested against nginx in CI; every line in `location` matters), then put it in place:

<!-- file: skirl.conf -->
```nginx
# nginx in front of Skirl. Put this in /etc/nginx/conf.d/ (or a sites-available file),
# change notify.example.com and the certificate paths, then: nginx -t && nginx -s reload
# Skirl listens on 127.0.0.1:8080 (skirl serve --listen 127.0.0.1:8080).
# Made from the setup wizard's fix table and tested against the real proxy in Skirl's CI.
# Then run the wizard's connection test: it says what is wrong if anything is.
# HSTS: none here. Skirl sends it itself once you turn on Admin → Settings → HTTPS only, and turning it off there undoes it.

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

<!-- run -->
```sh
sudo cp skirl.conf /etc/nginx/conf.d/skirl.conf && sudo nginx -t && sudo systemctl reload nginx
```

<!-- check -->
```sh
curl -s https://notify.example.com/v1/health
```

<!-- output -->
```text
{"healthy":true}
```

**7. Open the address.** Open `https://notify.example.com`: the wizard asks for the setup token (`cat .env` shows it), creates your admin and checks the rest; at its connection step, **Trust this proxy** trusts nginx. This is what the page asks for first:

<!-- check -->
```sh
curl -s https://notify.example.com/api/v1/setup/state
```

<!-- output -->
```text
{"needs_admin":true,"token_required":true,"completed":false}
```
<!-- /path -->

<!-- path: systemd -->
## The binary with systemd

Skirl as a program on Linux, run by systemd as its own user, with its data in `/var/lib/skirl`. It listens on `127.0.0.1:8080`, for a proxy on the same machine: the Caddy and nginx sections' `Caddyfile` and `skirl.conf` work with it unchanged.

**1. Make the folder and download** the release for your machine (`linux_amd64`, `linux_arm64` or `linux_armv7`), its checksums and the service file:

<!-- run -->
```sh
mkdir -p ~/skirl-install && cd ~/skirl-install
curl -fsSLO https://github.com/homelabza/skirl/releases/download/v1.0.0-rc.7/skirl_1.0.0-rc.7_linux_amd64.tar.gz
curl -fsSLO https://github.com/homelabza/skirl/releases/download/v1.0.0-rc.7/SHA256SUMS
curl -fsSLO https://raw.githubusercontent.com/homelabza/skirl/v1.0.0-rc.7/deploy/skirl.service
```

<!-- check -->
```sh
sha256sum --ignore-missing -c SHA256SUMS
```

<!-- output -->
```text
skirl_1.0.0-rc.7_linux_amd64.tar.gz: OK
```

**2. Install the binary.**

<!-- run -->
```sh
tar -xzf skirl_1.0.0-rc.7_linux_amd64.tar.gz
sudo install -m 0755 skirl_1.0.0-rc.7_linux_amd64/skirl /usr/local/bin/skirl
```

<!-- check -->
```sh
skirl version | head -1
```

<!-- output -->
```text
skirl 1.0.0-rc.7
```

**3. Make its user and its service.** [`deploy/skirl.service`](../deploy/skirl.service) runs it as the user `skirl` with systemd's sandboxing, its data in `/var/lib/skirl`, listening on `127.0.0.1:8080`.

<!-- run -->
```sh
sudo useradd --system --no-create-home --shell /usr/sbin/nologin skirl
sudo install -m 0644 skirl.service /etc/systemd/system/skirl.service
sudo systemctl daemon-reload
sudo systemctl enable --now skirl
```

<!-- check -->
```sh
systemctl is-active skirl
```

<!-- output -->
```text
active
```

**4. Ask it.**

<!-- check -->
```sh
skirl health --listen 127.0.0.1:8080
```

<!-- output -->
```text
healthy
```

**5. Find the setup token.** Skirl made one when it started and printed it in its log, on the line with `setup_token=`; the wizard asks for it before it creates the first admin. Until the admin exists, every start makes a new one and prints it, and only the newest works, so take the last line. Only someone who can read the log of this machine has it (root, and the groups `adm` and `systemd-journal`):

```sh
sudo journalctl -u skirl -o cat | grep setup_token | tail -n 1
```

Skirl has started once so far, so it is there once:

<!-- check -->
```sh
sudo journalctl -u skirl -o cat | grep -c 'setup_token=[0-9a-f]\{64\}$'
```

<!-- output -->
```text
1
```

**6. Open the address.** On this machine, open `http://localhost:8080` (or put Caddy or nginx in front, as their sections show, and open `https://notify.example.com`): the wizard asks for the setup token, then creates your admin and checks the rest. This is what the page asks for first:

<!-- check -->
```sh
curl -s http://127.0.0.1:8080/api/v1/setup/state
```

<!-- output -->
```text
{"needs_admin":true,"token_required":true,"completed":false}
```

To set anything else, such as `SKIRL_LISTEN=:8080` to serve it directly on the network: [With systemd](help/configuration.md#with-systemd). The command-line tools run as the service's user, with its data directory: [Running a command](help/commands.md#running-a-command).
<!-- /path -->

On macOS and Windows, run `skirl serve` (`skirl.exe serve`) from a terminal or your own service manager; there is no installer. The setup token the wizard asks for is printed in that terminal, or your service manager's log, at every start until the admin exists: the last line with `setup_token=`.

## Before the first admin exists

The setup wizard creates the first admin only with the setup token, so whoever reaches a new server before you cannot make themselves its admin. Every Docker path above sets its own in `.env` (`SKIRL_SETUP_TOKEN`, [what it does](help/configuration.md#skirl_setup_token)). Without one, as in the README's quick start, `deploy/docker-compose.yml` or the systemd path, Skirl makes one when it starts and prints it in its log, on the line with `setup_token=`. Until the admin exists, every start makes a new one and only the newest works, so take the last line. In Docker:

```sh
docker logs skirl 2>&1 | grep setup_token | tail -n 1
```

With Docker Compose:

```sh
docker compose logs skirl | grep setup_token | tail -n 1
```

With systemd:

```sh
sudo journalctl -u skirl -o cat | grep setup_token | tail -n 1
```

Skirl keeps only a hash of it, so a token is never printed twice: a restart makes and prints a new one, and the old one stops working. When `SKIRL_SETUP_TOKEN` is set, that is the token and nothing is printed. On a machine with other users, keep it out of the systemd unit's `Environment=` (every user can read that with `systemctl show`); the comments in [`deploy/skirl.service`](../deploy/skirl.service) show a file only root reads instead. An example's placeholder in `SKIRL_SETUP_TOKEN`, or a value shorter than 24 characters, is refused: Skirl does not start, and says why.

Once anyone has an account the token does nothing, and the wizard's first step is closed for good, even if every account were deleted later; sign-up stays closed: only an admin adds people.

Lost the token? Restart Skirl and take the new one from its log. Or, if you would rather not use the wizard, create the admin on the machine itself, which needs no token. In Docker:

```sh
docker exec -it skirl /skirl user add --data-dir /data --admin ann
```

With systemd:

```sh
sudo -u skirl skirl user add --data-dir /var/lib/skirl --admin ann
```

## Checking a download

Every release lists `SHA256SUMS`. With the archive and that file in one directory:

```sh
sha256sum --ignore-missing -c SHA256SUMS
```

(On macOS: `shasum -a 256 --ignore-missing -c SHA256SUMS`.) It prints `OK` for each file you have.

Each archive and image also carries a build-provenance attestation: proof, signed by GitHub, that it was built on GitHub's own machines by this repository's release workflow, run for that version's tag. With the [GitHub CLI](https://cli.github.com) 2.68 or newer signed in, and your version in place of `1.0.0-rc.7`:

```sh
gh attestation verify skirl_1.0.0-rc.7_linux_amd64.tar.gz --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.7 --source-ref refs/tags/v1.0.0-rc.7 --deny-self-hosted-runners
gh attestation verify oci://ghcr.io/homelabza/skirl:1.0.0-rc.7 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.7 --source-ref refs/tags/v1.0.0-rc.7 --deny-self-hosted-runners
```

`--cert-identity` takes only the release workflow, `release.yml`, run for the tag `v1.0.0-rc.7`, compared whole: an attestation made by another workflow of the repository, or by this one on a branch or another tag, fails. Copy it as it is: it is compared letter for letter, so the organisation must be `Homelabza`, with a capital H, as GitHub names it in the signature (the other names here, `--repo` and the image's, may be in lower case). `--source-ref` checks that the run was started from that tag, and `--deny-self-hosted-runners` refuses an attestation made on any machine but GitHub's. Each prints `Verification succeeded!` and what it checked, or why it failed. The release runs the same commands on what it has just published.

Each release also has an SBOM (`skirl_1.0.0-rc.7_sbom.spdx.json`): every Go module and web package Skirl is built from.

The archives are reproducible: the release builds each one twice, from the tagged commit, in the Node and Go images the `Dockerfile` names by digest, and stops if the two differ. You can build them the same way and compare your `SHA256SUMS` with the release's. With Git and Docker, in a copy of the repository at the tag, this writes them into `out`:

```sh
scripts/release/build-in-images.sh 1.0.0-rc.7 out
```

Every archive and both images carry `THIRD_PARTY_NOTICES.md` (in the images, `/usr/share/doc/skirl/` with Skirl's `LICENSE`): every Go module, web package and font in Skirl, with its licence.

## Images and tags

`ghcr.io/homelabza/skirl`: `latest` and `1` follow the newest 1.x release, `1.0` the newest 1.0.x, and `1.0.0` stays that release. Which tags exist when: a version's own tag (`1.0.0-rc.1`, `1.0.0`) from the moment its release run publishes it, and `1.0`, `1` and `latest` only from 1.0.0 on, since they never point at a release candidate; so this guide names a release candidate's own version, and `1` from 1.0.0 on. Images exist for amd64, arm64 and arm/v7 (32-bit Raspberry Pi OS). The image runs as an unprivileged user (65532), keeps its data in `/data`, checks its own health, and has no shell: the command-line tools run inside it ([Running a command](help/commands.md#running-a-command)). Its settings: [Configuration variables](help/configuration.md).

A new release's image appears first under its own version (`1.0.1`) alone. `1.0`, `1` and `latest` move to it only once every check of the release has passed and the release has been published, and only once both images' attestations verify, the server's and the Docker companion's: if either does not, no tag of either moves. A fix for an older line (`1.0.5` after `1.1.0`) moves `1.0` and nothing else. The Docker companion's image, `ghcr.io/homelabza/skirl-docker`, has the same tags.

### Pinning the image by its digest

A tag is a name the registry can point at another image; a digest names one image and nothing else. To run exactly the image you checked, and change it only when you choose to, pin it by its digest:

1. Find the digest of the version you want (one for every platform):

   ```sh
   docker buildx imagetools inspect ghcr.io/homelabza/skirl:1.0.0-rc.7
   ```

   It prints `Digest:` and then `sha256:` with 64 letters and digits. (`docker buildx` comes with Docker's own packages; with Ubuntu's `docker.io` package, install `docker-buildx` as well.)

2. Check that digest's attestation, with your digest in place of `<digest>`:

   ```sh
   gh attestation verify oci://ghcr.io/homelabza/skirl@sha256:<digest> --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.7 --source-ref refs/tags/v1.0.0-rc.7 --deny-self-hosted-runners
   ```

3. Put both the version and the digest in `compose.yml`: `image: ghcr.io/homelabza/skirl:1.0.0-rc.7@sha256:<digest>`. Docker then fetches that image and no other; the version only says which one it is.

Fetching it again never changes a pinned image: to upgrade, do the same for the new version and put its digest in `compose.yml` ([Upgrading](help/upgrading.md#upgrading-in-docker)). The companion is pinned the same way.

## Building the image yourself

From a copy of the repository, with Go installed: this builds `skirl:<version>`, with the version (the `VERSION` file, plus `+<commit>` for a build that is not that version's own), the commit and the date the image reports (Admin → Overview shows them):

```sh
make docker
```

`make docker-companion` builds the Docker companion the same way, as `skirl-docker:<version>`. Use the name it prints as `image:` in `compose.yml`. Without Go, `docker build -t skirl:local .` builds the same program, which reads its version from the `VERSION` file; only the image's version label is then empty.

## After installing

- [Backup and restore](help/backup.md): making a backup, restoring one, and [the data directory](help/backup.md#the-data-directory) each way of installing keeps everything in.
- [Upgrading](help/upgrading.md), and going back.
- [Configuration variables](help/configuration.md): every setting given at start, the [port](help/configuration.md#skirl_listen) among them.
- [The skirl commands](help/commands.md).
