# Skirl — T1c build spec (optional Docker companion)

From the first real-world test (2026-11-26, see `T1a.md`). The owner asked: "Maybe the user wants Docker to send notifications when things are happening. Are we able to satisfy that request?" The Docker engine cannot send webhooks; something has to watch it. This work order adds a small **optional** container that does, and sends what it sees to a Skirl topic. Skirl itself does not change behaviour for anyone who does not add it.

For one Claude Code session, after T1b is merged. Read `docs/SPEC.md`, `docs/specs/M6c.md`, `docs/specs/R1.md` (release pipeline) and this file. Branch `t1c-docker-companion`, one PR.

## Ground rules
- Research before code. I have checked from Docker's API reference only this: `GET /events` streams events; it takes `since`, `until` and `filters` (a JSON map; keys include `container`, `event`, `image`, `label`, `type`); containers report, among others, `die`, `oom`, `health_status`, `start`, `stop`, `restart`, `kill`, `destroy`. I could **not** open the event message schema. Check from the Engine API reference and a running daemon: the exact field names of an event, how `health_status` actions are written, where the exit code and container name are, which API version to ask for and how to stay compatible with older daemons.
- No Docker SDK unless the standard library truly cannot do it: this is plain HTTP over a Unix socket. Say in the report what you used.
- The companion is a separate binary and a separate image. The Skirl server gains only a template and a sender entry.
- It never sends environment variables, labels (other than the ones named below), command lines or anything else that could hold a secret.

---

## 1. What it is
`cmd/skirl-docker`, image `ghcr.io/homelabza/skirl-docker`, same base image, architectures and release rules as the server. One static binary, no shell, no web server, no state on disk.

It connects to the Docker socket, follows container events, and posts the ones worth knowing about to a Skirl topic as JSON with `?template=docker`. The built-in `docker` template in the server turns them into messages. Because it posts ordinary webhooks with a publish-only token, it needs nothing else from Skirl.

## 2. What it reports
Each is on or off by name; the default set is the first five.

| Name | When | Message |
|---|---|---|
| `crash` | a container exits with a non-zero code and was not stopped on purpose | name, image, exit code, how long it ran |
| `oom` | the kernel killed it for memory | name, image, its memory limit if set |
| `unhealthy` | its health check turns unhealthy | name, image, the last health check output if the daemon gives it (cut short) |
| `recovered` | it becomes healthy again, or runs again after a crash | replaces the earlier message for that container (same sequence id), marked resolved |
| `restart-loop` | 3 or more restarts within 5 minutes | one message, not one per restart; a further one only after it has been stable for 10 minutes and starts again |
| `stopped` | stopped on purpose | off by default |
| `started` | started | off by default |
| `updated` | a container is recreated from a newer image | off by default; only if you can tell this reliably, otherwise leave it out and say so |

Telling "stopped on purpose" from "crashed" matters most: `docker stop`, `docker compose down` and a restart during an update must not page anyone. Work out the reliable rule from the event sequence (a `kill`/`stop` before the `die`, the exit code, the signal) and test it against a real daemon for: `docker stop`, `docker kill`, `docker compose up -d` replacing a container, `docker compose down`, a process exiting 1, a process exiting 0, an out-of-memory kill, a failing health check, the daemon restarting.

Priority: `crash`, `oom`, `unhealthy` and `restart-loop` high; `recovered` and the rest low. Each message carries the host's name so several hosts can share a topic.

## 3. Settings (environment only)
| Variable | Meaning | Default |
|---|---|---|
| `SKIRL_URL` | the topic's address, `https://notify.example.com/docker` | required |
| `SKIRL_TOKEN` | a publish-only token for that topic | required |
| `EVENTS` | names from section 2, comma-separated | the default set |
| `HOST_NAME` | shown in every message | the daemon's host name |
| `INCLUDE`, `EXCLUDE` | container names or patterns | everything, nothing |
| `DOCKER_HOST` | `unix:///var/run/docker.sock`, or `tcp://socket-proxy:2375` | the Unix socket |

A container labelled `skirl.notify=false` is always left out; `skirl.notify=true` includes one that `EXCLUDE` would drop. The companion leaves itself out.

Behaviour: at start it posts nothing about containers that were already stopped. If Skirl cannot be reached it keeps the last 100 events and retries with a growing wait; if Docker's stream ends it reconnects and asks for events since the last one it saw. A missing or wrong setting stops it at start with one clear line saying which. `skirl-docker check` validates the settings, reaches Docker and Skirl, sends nothing, and prints what it would watch — the docs use it as the check after the install step.

## 4. Safety
Access to the Docker socket is access to the whole host, and mounting it `:ro` does not limit the API. The docs say this plainly and give two compose examples:
- **Simple**: the socket mounted into the companion.
- **Safer**: a socket proxy in front that allows only reading events and container details, with the companion talking to the proxy. I have not checked which proxy and which settings; pick a maintained one, pin it, and prove in a test that with it the companion works and a create or exec request is refused.

The companion makes read-only requests only (events, and container inspect if needed for names, images and health output). A test asserts it never issues anything else.

## 5. In Skirl
- Built-in template `docker`, with `?events=` choices matching the names in section 2.
- A "Docker" entry in the sender tables (group Monitoring), in `/connect` and on the Send tab: tick the events, and the page shows the compose block whole, filled in with this server's address, the topic and the token, in both the simple and the safer form, followed by the check command and its expected output.
- A help page `docs/help/docker.md` and a section in `docs/install.md` ("Optional: notifications about your containers"), in the step-by-step shape from T1a.

## 6. Release
`release.yml` builds and publishes the second image with the same tag rules, attestations and SBOM as the server, and the dry run covers it. `deploy/docker-companion/` holds the two compose examples, kept in step with the docs by the existing deploy-examples test.

## Out of scope
Podman, Swarm and Kubernetes (say in the docs what is known to work and what is not); image update checks against registries; controlling containers from Skirl (restart buttons) — a possible later feature that would need write access and a different safety story.

## Acceptance
- Every case in section 2's list, run against a real daemon in CI, produces exactly the expected messages and no others.
- `docker compose down` and an image update of a watched stack produce no message with the default settings.
- A crash followed by a healthy restart leaves one message, marked resolved.
- With Skirl unreachable for 2 minutes, the events from that time arrive once it is back, in order, none twice.
- The safer example works and refuses a write request.
- The server's behaviour, images and tests are unchanged for someone who never adds the companion.

## Report back
The event rules you settled on and the evidence for each; the API version and compatibility range; what you used to talk to Docker; the socket proxy chosen and its settings; anything in this spec that turned out wrong; what the owner should test on his own server (add the companion beside his existing containers, stop one, crash one).
