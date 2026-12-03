# Publishing 1.0.0

For the owner, on the day 1.0.0 is published: once 1.0.0-rc.7 is
published, listed in `scripts/release/published.json`, and running on your
server. The steps in order, each with its command and what to expect. If
something else comes back, stop there.

1.0.0 is the first release that is not a candidate. Every tag before it was
a pre-release, so this is the first time:

- the draft is made without "pre-release", and publishing it makes it
  GitHub's **Latest** release;
- `promote.yml` moves `1.0`, `1` and `latest` (it moved nothing for a
  candidate);
- the documents name `1`, the tag that follows 1.x, where they named the
  candidate's own version ([Images and tags](../install.md#images-and-tags)).

What the workflows do at each of these steps, for a candidate and for
1.0.0, is proven in `scripts/release` (`finalrelease_test.go` and
`prerelease_test.go`); what only GitHub can show is checked below, by hand.

## What cannot be undone

- **Pushing the tag** publishes `ghcr.io/homelabza/skirl:1.0.0` and
  `ghcr.io/homelabza/skirl-docker:1.0.0` as soon as the release run's
  checks pass, before you publish anything: the packages are public. If the
  run fails after that, do not tag `v1.0.0` again: leave its draft
  unpublished and list it under `never` in `published.json`, as
  `1.0.0-rc.1` is ([going-public.md](../security/going-public.md), step 10),
  and release the next version.
- **Publishing the draft** makes the release immutable
  ([going-public.md](../security/going-public.md#13-published-releases-are-immutable)):
  the tag `v1.0.0` stays on its commit for good, and its files (the
  archives, `SHA256SUMS`, the SBOM) can no longer be changed, removed or
  added to. The title, the notes, the pre-release mark and **Latest** can
  still be changed.
- **The moved tags.** From the moment `promote.yml` moves them, everyone
  whose `compose.yml` says `1` or `latest` gets 1.0.0 at their next
  `docker compose pull`. Only the next release moves them again.
- **The message to the people who asked to hear about 1.0** (step 8) cannot
  be unsent.

The website can be put back as it was (step 8): it is the only part that
can.

## 0. Before you start

On your computer, in your clone of the repository, with the
[GitHub CLI](https://cli.github.com) signed in as the owner:

```sh
git switch main && git pull --ff-only
```

```sh
gh release list --repo homelabza/skirl --json tagName,isDraft,isPrerelease,isLatest --jq '.[] | "\(.tagName) draft=\(.isDraft) prerelease=\(.isPrerelease) latest=\(.isLatest)"'
```

```text
v1.0.0-rc.7 draft=false prerelease=true latest=false
v1.0.0-rc.6 draft=false prerelease=true latest=false
v1.0.0-rc.5 draft=false prerelease=true latest=false
v1.0.0-rc.4 draft=false prerelease=true latest=false
v1.0.0-rc.3 draft=false prerelease=true latest=false
v1.0.0-rc.2 draft=false prerelease=true latest=false
```

(and `v1.0.0-rc.1 draft=true`, which was never published). No release is
**Latest** yet, so this answers `HTTP 404`:

```sh
gh api repos/homelabza/skirl/releases/latest --jq .tag_name
```

The list of published versions has all six candidates:

```sh
jq -c .versions scripts/release/published.json
```

```text
["1.0.0-rc.2","1.0.0-rc.3","1.0.0-rc.4","1.0.0-rc.5","1.0.0-rc.6","1.0.0-rc.7"]
```

If `1.0.0-rc.7` is missing, add it first, in a pull request of its own:
the release run refuses the tag until it is listed.

No alert of GitHub's scanners is open: code scanning, secret scanning and
Dependabot. The going-public checks read all three lists, every page:

```sh
scripts/check-going-public.sh
```

Among its lines, checks 19 to 21:

```text
pass          no code scanning alert is open  [gh api --paginate …]
pass          no secret scanning alert is open  [gh api --paginate …]
pass          no Dependabot alert is open  [gh api --paginate …]
```

A `FAIL` there says how many are open and names the first five. Fix each,
or close it as [CONTRIBUTING.md](../../CONTRIBUTING.md#code-scanning)
says, then run it again; tag nothing until all three pass. (Its other lines
are for step 6.)

## 1. The version pull request

It changes the version and what follows from it, and nothing else:

- `VERSION`: `1.0.0`.
- `CHANGELOG.md`: in the `## 1.0.0` section, the upgrade notes become
  "Upgrading from 1.0.0-rc.7": what someone running 1.0.0-rc.7 has to do,
  or that nothing needs doing. The rest of the section stays: it is the
  release's notes.
- What `install-docs` writes for 1.0.0, in 13 files: `README.md`,
  `deploy/docker-compose.yml`, `deploy/traefik/compose.yml`,
  `deploy/cloudflare-tunnel/compose.yml`,
  `deploy/docker-companion/compose.yml`,
  `deploy/docker-companion/compose.safer.yml`, `docs/install.md`,
  `docs/help/backup.md`, `docs/help/commands.md`,
  `docs/help/configuration.md`, `docs/help/docker.md`,
  `docs/help/upgrading.md` and `web/src/topic/dockerCompanion.ts`. The
  compose files, the README's quick start and Help name `:1`; the guide's
  downloads, attestation checks, digest lookup and the systemd unit name
  `1.0.0` (`v1.0.0`); going back, on the Upgrading page, names
  `1.0.0-rc.7`.

```sh
git switch -c release-1.0.0
```

```sh
echo 1.0.0 > VERSION
```

```sh
go run ./scripts/release install-docs
```

Its last line starts with `the documents give ghcr.io/homelabza/skirl:1
for VERSION 1.0.0, and Help's example outputs skirl 1.0.0` and ends with
`(13 files changed)`. Then edit `CHANGELOG.md` as above, and check that
the documents name what 1.0.0 gives:

```sh
go run ./scripts/release doc-images
```

```text
ghcr.io/homelabza/skirl:1
ghcr.io/homelabza/skirl:1.0.0
```

```sh
go test ./scripts/release -run 'TestInstallDocs|TestSetupToken|TestPreviousVersion'
```

It prints `ok` and the package's name.

```sh
git status --short
```

It lists `CHANGELOG.md`, `VERSION` and the 13 files, and nothing else.
Commit, push and open the pull request:

```sh
git commit -am '1.0.0' && git push -u origin release-1.0.0
```

```sh
gh pr create --repo homelabza/skirl --base main --title '1.0.0' --body 'VERSION 1.0.0, its changelog, and what install-docs writes for it.'
```

Every check must pass. Two of them do for 1.0.0 what no candidate's did:
**Install paths** builds the image as `:1` and `:1.0.0` and follows every
path of the guide with `:1` (and the systemd path with the `v1.0.0`
downloads), and the **Release** dry run says `Dry run 1.0.0+dryrun.N`,
not a pre-release. Merge it as the others were.

From the merge until step 5, `main`'s README and guide name
`ghcr.io/homelabza/skirl:1`, which does not exist yet: go on to the tag at
once.

## 2. The tag

CI passed for the merge on `main`:

```sh
git switch main && git pull --ff-only
```

```sh
gh run list --repo homelabza/skirl --workflow ci.yml --branch main --event push --limit 1
```

It says `completed` and `success`, for the commit at the tip of `main`.

```sh
cat VERSION
```

```text
1.0.0
```

```sh
git tag v1.0.0 origin/main
```

```sh
git push origin refs/tags/v1.0.0
```

```sh
gh run list --repo homelabza/skirl --workflow release.yml --limit 1
```

A run for `v1.0.0`, on GitHub's runners. Follow it to the end (it builds
everything twice, so it takes a while):

```sh
gh run watch --repo homelabza/skirl --exit-status $(gh run list --repo homelabza/skirl --workflow release.yml --limit 1 --json databaseId --jq '.[0].databaseId')
```

Every job passes. Its summary starts `### Release v1.0.0`. It pushed both
images under `1.0.0` alone, attested them and the archives, made the draft,
and checked what it published with the guide's commands. It moved no tag.

## 3. The draft

```sh
gh release view v1.0.0 --repo homelabza/skirl --json tagName,isDraft,isPrerelease --jq '"\(.tagName) draft=\(.isDraft) prerelease=\(.isPrerelease)"'
```

```text
v1.0.0 draft=true prerelease=false
```

`prerelease=false` is the difference from every candidate. Its files:

```sh
gh release view v1.0.0 --repo homelabza/skirl --json assets --jq '.assets[].name'
```

In any order: `SHA256SUMS`, `skirl_1.0.0_sbom.spdx.json`, and the archives
for `darwin_amd64`, `darwin_arm64`, `linux_amd64`, `linux_arm64` and
`linux_armv7` (`.tar.gz`) and `windows_amd64` (`.zip`): eight. Its notes are
the changelog's `## 1.0.0` section:

```sh
gh release view v1.0.0 --repo homelabza/skirl --json body --jq .body | head -n 1
```

```text
The first release. Skirl is a self-hosted notification server: your scripts,
```

The images, as anyone gets them, each with all three platforms
(`linux/amd64`, `linux/arm64`, `linux/arm/v7`):

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl:1.0.0
```

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl-docker:1.0.0
```

Each checked with the guide's command
([Checking a download](../install.md#checking-a-download)):

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl:1.0.0 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners
```

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl-docker:1.0.0 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners
```

Each prints `Verification succeeded!`. And no tag has moved yet: `1` has
never existed, so this fails with "not found":

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl:1
```

## 4. Upgrade your server from 1.0.0-rc.7

On the server, in the folder of its install (the guide's
`/opt/docker/skirl`). Read "Upgrading from 1.0.0-rc.7" in the draft's notes
first: anything to do is there. A full version never moves, so change it
to the new one:

```sh
sed -i 's|ghcr.io/homelabza/skirl:1.0.0-rc.7|ghcr.io/homelabza/skirl:1.0.0|' compose.yml
```

```sh
grep 'image: ghcr.io/homelabza' compose.yml
```

```text
    image: ghcr.io/homelabza/skirl:1.0.0
```

If the Docker companion runs here, change its `skirl-docker:1.0.0-rc.7` the
same way in its `compose.yml`. Then, as Help's
[Upgrading](../help/upgrading.md#upgrading-in-docker) does it:

```sh
docker compose pull
```

```sh
docker compose up -d
```

```sh
docker inspect -f '{{.State.Health.Status}}' skirl
```

```text
healthy
```

It says `starting` for a few seconds first.

```sh
docker exec skirl /skirl version
```

Its first line is `skirl 1.0.0`, with no `+` after it. Then, in the
browser:

- **Admin → Overview** says `Skirl 1.0.0`, and its commit is the tag's
  (`git rev-parse --short=12 v1.0.0` in your clone).
- **Admin → Diagnostics → Check again**: every card as before the upgrade,
  as the release candidate's checks list them
  ([What to check](release-candidate.md#4-what-to-check)).
- The inbox, the topics, the people and the devices are all still there. A
  message sent to a topic arrives on the phone, and its deliveries say
  "received".
- With Wazuh: on the manager, the setup check still ends `OK`:

  ```sh
  /var/ossec/integrations/custom-skirl --check-setup
  ```

If something is wrong, do not publish. Go back to 1.0.0-rc.7 as
[Going back](../help/upgrading.md#going-back) says (the copy of the
database it names exists only if 1.0.0 changed the database), and decide
from there; the draft stays a draft.

## 5. Publish the release

**Releases → the draft v1.0.0 → Edit**. Leave **This is a pre-release** off.
Leave **Set as latest release** as it is: GitHub then marks the newest
release by version number as **Latest**, which is 1.0.0 (a pre-release
cannot be). Then **Publish release**.

Publishing it starts `promote.yml`:

```sh
gh run list --repo homelabza/skirl --workflow promote.yml --limit 1
```

A run for the release `v1.0.0`. It checks the release is published and
every job of its release run passed, works out which tags move, and checks
both images' attestations with the guide's command; only then does it move
each image's tags, to the digest it checked, and read them back. It passes,
and its summary says:

```text
### v1.0.0: moving 1.0 1 latest
ghcr.io/homelabza/skirl:1.0 → sha256:…
ghcr.io/homelabza/skirl:1 → sha256:…
ghcr.io/homelabza/skirl:latest → sha256:…
ghcr.io/homelabza/skirl-docker:1.0 → sha256:…
ghcr.io/homelabza/skirl-docker:1 → sha256:…
ghcr.io/homelabza/skirl-docker:latest → sha256:…
```

with one digest for the three tags of each image. If it failed, fix the
cause and run it again from the Actions tab (**Move the image tags → Run
workflow**, with the tag `v1.0.0`). A failed check moves nothing, and its
error names the image (`Refusing: the attestation of
ghcr.io/homelabza/skirl-docker:1.0.0 (sha256:…) does not verify. No tag of
either image has moved.`). A failed move, the registry refusing a push, can
leave `skirl:1` moved and `skirl-docker:1` not: its error lists the tags
moved and read back so far, and running it again moves the rest.

## 6. The moved tags and Latest

The release, published, not a pre-release, immutable:

```sh
gh release view v1.0.0 --repo homelabza/skirl --json tagName,isDraft,isPrerelease,isImmutable --jq '"\(.tagName) draft=\(.isDraft) prerelease=\(.isPrerelease) immutable=\(.isImmutable)"'
```

```text
v1.0.0 draft=false prerelease=false immutable=true
```

And **Latest**:

```sh
gh api repos/homelabza/skirl/releases/latest --jq .tag_name
```

```text
v1.0.0
```

Each moved tag names the same image as `1.0.0`, for both images:

```sh
for t in 1.0.0 1.0 1 latest; do docker buildx imagetools inspect ghcr.io/homelabza/skirl:$t --format '{{.Manifest.Digest}}'; done
```

```sh
for t in 1.0.0 1.0 1 latest; do docker buildx imagetools inspect ghcr.io/homelabza/skirl-docker:$t --format '{{.Manifest.Digest}}'; done
```

Each prints one `sha256:…` four times. A tag names the image's index, whose
digest covers the three platforms, so `1` has exactly 1.0.0's three:

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl:1
```

lists `linux/amd64`, `linux/arm64` and `linux/arm/v7`, with the same
digests as `docker buildx imagetools inspect ghcr.io/homelabza/skirl:1.0.0`.

The guide's attestation check works against a moved tag too, while it
names 1.0.0: `gh attestation verify` looks up the digest the tag names and
checks that image's attestation (it was tried by tag and by digest on
1.0.0-rc.3: the same image, the same signer). For `1`, `latest` and the
companion's `1`:

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl:1 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners
```

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl:latest --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners
```

```sh
gh attestation verify oci://ghcr.io/homelabza/skirl-docker:1 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners
```

Each prints `Verification succeeded!`. (Once 1.0.1 is out, `1` names its
image and these fail with 1.0.0's identity, as they should.)

Then, in your clone, the going-public checks, which now read 1.0.0's image
as a stranger does:

```sh
scripts/check-going-public.sh
```

Every line passes.

Your server can now follow 1.x: in its `compose.yml`, `1.0.0` to `1` (and
the companion's the same), then `docker compose pull` and
`docker compose up -d`. It is the same image, so `docker exec skirl
/skirl version` still says `skirl 1.0.0`.

## 7. published.json

A pull request that adds `1.0.0` to the list of published versions:
without it, the next tag (and the dry run of the next version) is refused,
"GitHub has published 1.0.0 … and scripts/release/published.json lists it
under neither". In `scripts/release/published.json`, add `"1.0.0"` to
`versions`, after `"1.0.0-rc.7"`. Then:

```sh
go run ./scripts/release check-published 1.0.1
```

```text
scripts/release/published.json: 5 versions listed, each published on GitHub, and every release GitHub has published before 1.0.1 listed
```

It changes nothing that ships, so it raises no version. Open it, let CI
pass, and merge it.

## 8. The website

In your clone of `skirl-site`, beside the Skirl clone (`../skirl`), which
is on `main` after the version pull request:

```sh
cat ../skirl/VERSION
```

```text
1.0.0
```

In `site/site.config.json`, set `"tag": "1.0.0"` (the home page's
`docker run` line) and `"released": true` (which takes away the "This is
release candidate …" notice and its "Tell me when 1.0 is out" form). Then
copy the docs from the Skirl clone and build:

```sh
npm run docs:sync
```

(With the Skirl clone elsewhere: `npm run docs:sync -- /path/to/skirl`.)
It ends `Synced … docs pages from …/skirl (Skirl 1.0.0).` Check what it
built:

```sh
jq -r .version content/docs/contents.json
```

```text
1.0.0
```

```sh
grep -o 'ghcr.io/homelabza/skirl:[0-9a-z.-]*' dist/index.html
```

```text
ghcr.io/homelabza/skirl:1.0.0
```

```sh
grep -c 'This is release candidate' dist/index.html
```

```text
0
```

Then put it online. `npm run deploy` builds it again, applies any new
database migration to the site's database (it asks first) and uploads it:

```sh
npm run deploy
```

```sh
curl -s https://skirl.app/ | grep -o 'ghcr.io/homelabza/skirl:[0-9a-z.-]*'
```

```text
ghcr.io/homelabza/skirl:1.0.0
```

The docs on the site now say 1.0.0's: its install guide downloads
`v1.0.0` and names `:1`. To put the site back as it was, set the two
switches back and deploy again.

The home page promised one message to everyone who left their address in
that form. Their addresses are under **Sign-ups** at `https://skirl.app/admin/`
(the list, or its CSV), marked as wanting the release.
