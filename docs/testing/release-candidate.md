# Trying 1.0.0-rc.2 beside the test install

For the owner, once he has pushed the tag `v1.0.0-rc.2`, its release run
has passed and he has published the draft release (docs/specs/RC1.md,
section 3). It installs the published image,
`ghcr.io/homelabza/skirl:1.0.0-rc.2`, from an empty folder on his server,
the way [the install guide](../install.md) does, and checks what a
stranger would get. Release candidates have only their own tag: `1`,
`1.0` and `latest` do not exist before 1.0.0, and the guide at this
version names `1.0.0-rc.2` ([Images and tags](../install.md#images-and-tags)).
The first release candidate, 1.0.0-rc.1, was built and never published
([going-public.md](../security/going-public.md), step 10): this is the
first one to try.

The test install is left as it is. The release candidate has a folder,
a Compose project, a container, a volume, a port and a web address of
its own:

| | Test install (the guide's) | Release candidate |
|---|---|---|
| Folder | `/opt/docker/skirl` | `/opt/docker/skirl-rc` |
| Compose project and volume | `skirl`, `skirl_data` | `skirl-rc`, `skirl-rc_data` |
| Container | `skirl` | `skirl-rc` |
| Port on the server | 8080 | `127.0.0.1:8081` |
| Address | `https://notify.example.com` | `https://notify-rc.example.com` |

If the test install already uses one of the release candidate's names or
port 8081, pick another and use it throughout. Nothing below stops,
restarts or removes the container `skirl`, its folder or its volume; the
`docker compose` commands run in `/opt/docker/skirl-rc`, whose
`compose.yml` names its own project.

## 1. What was published

On your computer, with the [GitHub CLI](https://cli.github.com) signed in.

The release is published, as a pre-release:

```sh
gh release view v1.0.0-rc.2 --repo homelabza/skirl --json isDraft,isPrerelease,tagName --jq '"\(.tagName) draft=\(.isDraft) prerelease=\(.isPrerelease)"'
```

```text
v1.0.0-rc.2 draft=false prerelease=true
```

While the image is private (before setting 15 of
[going-public.md](../security/going-public.md#15-the-images-are-public-and-belong-to-this-repository)),
Docker must sign in to read it, here and on the server, with a classic
personal access token that has `read:packages` (it asks for it):

```sh
docker login ghcr.io -u <your GitHub user name>
```

The image and the companion's, each checked with the install guide's
command ([Checking a download](../install.md#checking-a-download)) for
this tag:

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl:1.0.0-rc.2 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.2 --source-ref refs/tags/v1.0.0-rc.2 --deny-self-hosted-runners
```

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl-docker:1.0.0-rc.2 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.2 --source-ref refs/tags/v1.0.0-rc.2 --deny-self-hosted-runners
```

Each prints `Verification succeeded!`. The image has all three platforms
(`linux/amd64`, `linux/arm64`, `linux/arm/v7`):

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl:1.0.0-rc.2
```

And no tag moved: a pre-release moves none, so this fails with "not found":

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl:1
```

## 2. Install it

On the server. If the image is still private, sign Docker in there first,
as above.

**The folder**, new and empty:

```sh
sudo mkdir -p /opt/docker/skirl-rc && sudo chown "$USER" /opt/docker/skirl-rc && cd /opt/docker/skirl-rc
```

```sh
ls -A
```

It prints nothing.

**`.env`**, with the release candidate's address and a setup token of its
own:

```sh
printf 'SKIRL_BASE_URL=https://notify-rc.example.com\nSKIRL_SETUP_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env && chmod 600 .env
```

**`compose.yml`**, the install guide's (the at-home path's) with the
release candidate's project, container and port, on the loopback for a
proxy on this machine:

```yaml
name: skirl-rc
services:
  skirl:
    image: ghcr.io/homelabza/skirl:1.0.0-rc.2
    container_name: skirl-rc
    restart: unless-stopped
    env_file:
      - .env
    ports:
      - "127.0.0.1:8081:8080"
    volumes:
      - data:/data
volumes:
  data:
```

If the test install's proxy runs in Docker (Traefik) or is a Cloudflare
Tunnel, leave out `ports`, join that network as the guide's Traefik or
tunnel `compose.yml` does (with Traefik, its labels too, with
`notify-rc.example.com` and a router name of its own), and the proxy
reaches it as `http://skirl-rc:8080`.

```sh
docker compose config --quiet && echo ok
```

```text
ok
```

**Start it**:

```sh
docker compose pull
```

```sh
docker compose up -d
```

```sh
docker inspect -f '{{.State.Health.Status}}' skirl-rc
```

```text
healthy
```

It says `starting` for a few seconds first. It answers on its own port,
and the test install still runs:

```sh
curl -s http://127.0.0.1:8081/v1/health
```

```text
{"healthy":true}
```

```sh
docker inspect -f '{{.State.Health.Status}}' skirl
```

```text
healthy
```

**Its address.** Phones get notifications only over HTTPS, so give the
release candidate a second name the way the test install has its own:
with Caddy or nginx on the server, copy the test install's site block
(`notify.example.com { … }`, or its two `server { … }` blocks), change
the name to `notify-rc.example.com` and `127.0.0.1:8080` to
`127.0.0.1:8081`, and reload the proxy; through a tunnel, add a route
for the name to `http://skirl-rc:8080`. Then, from your computer:

```sh
curl -s https://notify-rc.example.com/v1/health
```

```text
{"healthy":true}
```

## 3. The wizard and a first message

The setup token:

```sh
grep SKIRL_SETUP_TOKEN .env
```

Open `https://notify-rc.example.com` on your computer. The wizard asks for
the setup token, then makes the release candidate's own admin (not one of
the test install: the two share nothing), shows the public address as set
by `SKIRL_BASE_URL`, runs the connection test (every check passes; fix
the proxy as it says if not), shows the push keys, and in step 5 turns
notifications on in this browser and sends a test.

**The phone.** In step 5, scan the QR code with the phone. On an iPhone
the release candidate is a web app of its own, beside the test install's:
add `https://notify-rc.example.com` to the Home Screen from Safari, open
it from there, sign in as the release candidate's admin and press
**Allow notifications** ([Phones and browsers](../help/phones.md)). The
wizard's **Your devices** shows the phone receiving once its test arrives.

**A first message.** **Topics → New topic**: Topic `rc-test`, Text
`First message from 1.0.0-rc.2`, **Send**. It arrives on the phone as a
notification, and the message's deliveries say "received" for the phone.

## 4. What to check

- **The version.** **Admin → Overview** says `Skirl 1.0.0-rc.2` (no
  `+` and a commit after it), and its commit is the tag's. In your clone
  of the repository:

  ```sh
  git rev-parse --short=12 v1.0.0-rc.2
  ```

  On the server, the same from the program:

  ```sh
  docker exec skirl-rc /skirl version
  ```

  Its first line is `skirl 1.0.0-rc.2`.
- **Diagnostics.** **Admin → Diagnostics**, opened at
  `https://notify-rc.example.com`, then **Run checks again**: "The server
  checks pass. The connection checks from this browser pass." Every card
  is green: Database **Writable**, HTTPS **Valid certificate**, Live
  connection **Passing through proxy**, Push **Keys in place** with
  Apple, Google and Mozilla reachable, Devices **Everyone receiving**,
  Deliveries **Getting through** ([Diagnostics](../help/diagnostics.md)).
- **The notices.** The image carries the licence and every third-party
  notice in `/usr/share/doc/skirl/` (it has no shell, so copy them out):

  ```sh
  docker cp skirl-rc:/usr/share/doc/skirl - | tar -tv
  ```

  It lists `skirl/LICENSE` and `skirl/THIRD_PARTY_NOTICES.md`. They are
  the tag's files:

  ```sh
  docker cp skirl-rc:/usr/share/doc/skirl/THIRD_PARTY_NOTICES.md - | tar -xO | sha256sum
  ```

  prints the same hash as, in your clone (on macOS),

  ```sh
  git show v1.0.0-rc.2:THIRD_PARTY_NOTICES.md | shasum -a 256
  ```

  and the same for `LICENSE`.
- **A backup and a restore**, as [Backup and restore](../help/backup.md)
  does it in Docker, with the release candidate's container and image. In
  `/opt/docker/skirl-rc`, make the backup:

  ```sh
  docker exec skirl-rc /skirl backup --data-dir /data --with-attachments /data/skirl-backup.tar.gz
  ```

  ```sh
  docker cp skirl-rc:/data/skirl-backup.tar.gz ./skirl-rc-backup.tar.gz
  ```

  ```sh
  docker run --rm --volumes-from skirl-rc busybox:1.37 rm /data/skirl-backup.tar.gz
  ```

  Then send a second message to `rc-test` (`After the backup`), which
  the restore must undo, and restore:

  ```sh
  docker stop skirl-rc
  ```

  ```sh
  sudo chown 65532:65532 skirl-rc-backup.tar.gz
  ```

  ```sh
  docker run --rm --volumes-from skirl-rc --entrypoint /skirl -v "$PWD/skirl-rc-backup.tar.gz":/restore/skirl-rc-backup.tar.gz:ro ghcr.io/homelabza/skirl:1.0.0-rc.2 restore --force --data-dir /data /restore/skirl-rc-backup.tar.gz
  ```

  ```sh
  docker start skirl-rc
  ```

  The inbox has the first message and not the second; the admin, the
  phone and Diagnostics are as before; the test install's inbox is as it
  was. The backup also checks out in a one-off container:

  ```sh
  docker run --rm --entrypoint /skirl -v "$PWD/skirl-rc-backup.tar.gz":/restore/skirl-rc-backup.tar.gz:ro ghcr.io/homelabza/skirl:1.0.0-rc.2 restore --data-dir /tmp/skirl-check /restore/skirl-rc-backup.tar.gz
  ```

Write down anything that differs from this page or from Help, as for a
test build ([test-builds.md](test-builds.md)).

## 5. Remove it

On the server, in `/opt/docker/skirl-rc`. This removes the container
`skirl-rc`, its network and its volume, `skirl-rc_data`, and nothing of
the project `skirl`:

```sh
docker compose down -v
```

```sh
cd / && sudo rm -rf /opt/docker/skirl-rc
```

```sh
docker image rm ghcr.io/homelabza/skirl:1.0.0-rc.2
```

Take the `notify-rc.example.com` block out of the proxy and reload it (or
the tunnel's route), remove the release candidate's web app from the
phone's Home Screen, and, if Docker signed in for it, sign out, here and
on your computer:

```sh
docker logout ghcr.io
```

The test install is untouched:

```sh
docker inspect -f '{{.State.Health.Status}}' skirl
```

```text
healthy
```
