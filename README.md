# skirl

[![ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/O5X02BH52W)

Skirl is a self-hosted notification server: your scripts, servers and tools
send a message, and it reaches your phone and your laptop. Anything that can
send to [ntfy](https://ntfy.sh) can send to Skirl by changing the address.
On top of that, Skirl sets itself up from the browser, keeps your history and
read state in sync across devices, and shows which device got each message.

![The inbox, in the dark theme](docs/images/inbox-dark.png)

## Quick start

With Docker:

<!-- quickstart -->
```sh
docker run -d --name skirl -p 8080:8080 -v skirl-data:/data ghcr.io/homelabza/skirl:1.0.0-rc.5
```
<!-- /quickstart -->

Then open `http://<this machine>:8080` and create your admin account. The
setup wizard first asks for the setup token Skirl printed in its log, so that
nobody who reaches the server before you can make themselves its admin. Until
the admin exists, every start prints a new one and only the newest works:

```sh
docker logs skirl 2>&1 | grep setup_token | tail -n 1
```

Then it checks the rest with you: the public address, HTTPS, your reverse
proxy, push keys and a test notification.

![The setup wizard, finding what is wrong with an nginx in front of Skirl](docs/images/wizard.png)

Phones and browsers only allow push notifications over HTTPS, so for real use
put Skirl behind a reverse proxy with a certificate:
[docs/reverse-proxy.md](docs/reverse-proxy.md). To choose the setup token
yourself, or to make the admin from the command line instead:
[docs/install.md](docs/install.md#before-the-first-admin-exists).

Other ways to run it (Docker Compose, the binary with systemd):
[docs/install.md](docs/install.md). Backups, upgrades and every setting are in
the app's Help, which is also in [docs/help](docs/help/start-here.md).

## What is different from ntfy

- **A setup wizard instead of a config file.** It tests your setup from your
  browser and, when your proxy gets something wrong, shows the exact lines to
  fix it for nginx, Caddy or Traefik.
- **The admin in the browser.** People, topics, tokens, settings, the delivery
  log and diagnostics: nothing needs a shell.
- **Synced history.** One inbox for all your topics, with read state that
  follows you from the laptop to the phone, and search.
- **Proof of delivery.** For each message, which of your devices got it and
  when, which have yet to (asleep, or the browser closed), or why not: muted,
  quiet hours, the subscription gone, the push service refusing it.
- **Webhooks built in.** Grafana, Prometheus Alertmanager, GitHub, Gitea and
  Forgejo, GitLab and anything that posts to a Slack or Discord webhook arrive
  as readable messages, and a resolved alert or a passing CI run replaces the
  message it follows. Each topic's **Send to this topic** tab gives the values
  to paste, with a token that may only send there.
- **iPhone notifications without an App Store app.** Add Skirl to the Home
  Screen (iOS 16.4 or later) and turn notifications on; Android and desktop
  browsers work without installing anything.

## Compatible with ntfy

The publish and subscribe API, with its headers, parameters, limits and
errors, is checked against ntfy itself in CI. curl, Apprise, Home Assistant,
Uptime Kuma, the ntfy command line and other tools work by changing the
address. Where Skirl differs on purpose (topics are private until you share
them, for one) is listed in [docs/ntfy-compat.md](docs/ntfy-compat.md), and
moving from an ntfy server, the ntfy phone apps included, is in
[ntfy's apps and tools](docs/help/ntfy-apps.md).

## Privacy

No telemetry, no update check, no account with anyone. A running Skirl
contacts only the push service of each browser you subscribe (that is how web
push works). Its server checks, which run by themselves every 30 minutes, open
a connection only to the push services those browsers use; when an admin runs
the checks, they try Google's, Mozilla's and Apple's push services to see
that it can reach them, sending no request. The web app loads nothing from other sites: its fonts and scripts are
its own, and publishers' pictures from other sites show only if an admin allows
them. What is stored, for how long, and what the log holds:
[Privacy](docs/help/privacy.md).

## Documentation

- [Installing](docs/install.md), [behind a reverse proxy](docs/reverse-proxy.md),
  [upgrading](docs/help/upgrading.md), [backup and restore](docs/help/backup.md)
- [Configuration variables](docs/help/configuration.md): every flag and environment
  variable; [the skirl commands](docs/help/commands.md)
- [ntfy's apps and tools](docs/help/ntfy-apps.md) and
  [what differs on the wire](docs/ntfy-compat.md)
- [The native API](docs/api.md)
- [Measured performance](docs/performance.md)
- [Security](SECURITY.md), [changes](CHANGELOG.md)

## Getting help

- Questions, and anything you would rather not post in public:
  [support@skirl.app](mailto:support@skirl.app).
- Bugs, and asking for a sender or a feature: an issue on this repository
  ([CONTRIBUTING.md](CONTRIBUTING.md) says what to put in it), or
  [support@skirl.app](mailto:support@skirl.app) if you have no GitHub account.
- A security problem: privately, as [SECURITY.md](SECURITY.md) describes.

## Building from source

Go 1.27+, Node.js 22.12+ (26 recommended) and make:

```sh
make build          # the web app, then ./skirl with it embedded
./skirl serve       # http://localhost:8080, data in ./data
```

[CONTRIBUTING.md](CONTRIBUTING.md) has the tests and the layout.

## Licence

AGPL-3.0-only, see [LICENSE](LICENSE). Skirl takes no outside code: pull
requests are not accepted ([CONTRIBUTING.md](CONTRIBUTING.md)). Bug reports
and requests are welcome, as [Getting help](#getting-help) says.
