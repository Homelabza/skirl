# Skirl — RC1 build spec (the last round before the repository is public)

The owner's server runs `1.0.0-test.14` and every test he has run passes. Every finding of the security review is fixed, released to him and deployed. This work order clears what is left so the tree is fit to publish, and sets the version to the first release candidate. It adds no features.

For one Claude Code session. Read `docs/SPEC.md`, `docs/security/going-public.md`, `docs/security/claims.md`, `CHANGELOG.md`, `docs/testing/test-builds.md` and this file. Branch `rc1-prep`, one PR. This PR ships `1.0.0-rc.1`. It does **not** tag, publish, change any GitHub setting or make anything public; the owner does those by hand afterwards.

## Ground rules
Research before code. Golden runs, Help coverage, link and layout tests pass. Upgrade from `1.0.0-test.14` with real data loses nothing. Anything that turns out bigger than its line here is reported, not squeezed in.

---

## 1. Left open by earlier rounds
1. **Caddy's error log records receipt tokens and file ids** in the paths of failed requests (SEC3, question 7). No shipped proxy configuration, in any of its logs, records a secret-bearing path or a query string. Prove it against real Caddy, nginx and Traefik in the proxy job, with requests that fail on purpose.
2. **The served web app carries the licence notices** (SEC3, question 5): reachable from Help's footer, the same text the archives and images ship.
3. **`TestSEC1_SSRF0_DialCheckHolds` depends on the machine having IPv6**: on a host without it the dial fails with "address family not supported" before the address check's own error, and the test fails. Make the refusal come from the address check on every machine, and make the test independent of the host's network. Then look for any other test that depends on the host's network, clock, locale or free ports and fix what you find.
4. **Apple asks senders not to refresh the VAPID token more than once an hour**, and the push library signs a new one per push (T6, open risk). Sign once per push service origin and reuse it within the limits each service documents; research those limits and what each does to a sender who ignores them; never reuse across key rotation.
5. **Microsoft's push service is reported to ignore TTL** (T6, open risk): research, and say in Help what that means for Edge if it is true. No code unless there is something Skirl can do.
6. **The `contact-email` pull request** (`support@skirl.app` in the README's "Getting help" and in `SECURITY.md` for reporters without a GitHub account) is still open. Bring its change into this PR (rebased on today's files) and close that pull request. The address appears wherever a person is told how to reach the project, and nowhere as a promise of response time.
7. **Four Dependabot pull requests are open.** For each: read what changes, run the full suite on it, and either bring it into this PR or say why not. The Ubuntu 26.04 bump of the install box decides which system the install guide is proven on; say which the guide now claims.

## 2. The tree is fit to be read by strangers
1. **Names.** `docs/security/review-2026-11.md` still names the owner's host and a runner. Replace them with neutral words in the tree (`the owner's live server`, `a self-hosted runner`), so check 16 of `scripts/check-going-public.sh` passes with no exclusions for that file. Search the whole tree, every branch that will be published and every file type, for the owner's host names, private addresses, user names and runner names; list what you found and changed. Test payloads that merely contain the words "docker hub" as a product name are fine.
2. **Secrets.** Scan the tree and all of git history for anything that is or looks like a credential (the review did this once; do it again on today's history). Report only; do not rewrite history.
3. **The specs and work orders** in `docs/specs/` were written for the owner and for you. Read each as a stranger would: remove nothing that explains a decision, but fix anything that names a private detail, and add a one-paragraph `docs/specs/README.md` saying what these files are (the working record of how Skirl was built, in order, not documentation).
4. **Every document a newcomer meets first** is read line by line against the product as it is at this commit: `README.md`, `docs/install.md`, `docs/reverse-proxy.md`, `SECURITY.md`, `CONTRIBUTING.md`, `CHANGELOG.md`, Help's Start here. Every command is run. Anything that says "test build" or assumes the private repository is corrected. `CONTRIBUTING.md` says plainly that outside code contributions are not accepted, and how to report a bug or ask for a sender instead.
5. **The changelog's 1.0.0 entry** becomes the release notes a user reads: what Skirl is, what it does that a stock ntfy server does not, the known limits (collect every one recorded in Help, `docs/ntfy-compat.md` and the specs into one list), and how to install. `docs/testing/test-builds.md` stays as the record of the private test builds.

## 3. Installing a release candidate actually works
The compose files, README and install guide name an image tag. Before 1.0.0 the moving tags (`1`, `1.0`, `latest`) do not exist: only `1.0.0-rc.1` will. Make every install path correct for a release candidate and for 1.0.0 without editing files between them (the tag in the examples comes from `VERSION` at build time, and the guide says in one sentence which tags exist when). The install-paths job proves each path with the tag the docs name. After the owner tags, the published image is what the guide installs; write `docs/testing/release-candidate.md`: the exact steps for the owner to install `1.0.0-rc.1` from the published image into an empty folder on his server beside his test install, and what to check.

## 4. The version
`VERSION` is `1.0.0-rc.1`. The release workflow's dry run passes for the tag `v1.0.0-rc.1` (pre-release: draft release marked as a pre-release, no moving tags). Upgrade from every test build the owner has run (`test.1` through `test.14` databases where you can make them; at least `test.8`, `test.11` and `test.14`) to `rc.1` loses nothing.

## 5. One last look for anything unfinished
Search the code, the app's text, Help and the docs for `TODO`, `FIXME`, `XXX`, "not yet", "coming soon", "placeholder" and disabled or skipped tests. For each: finish it if it is small, otherwise list it with why it is safe to ship as it is. Run the app once from an empty data folder through the wizard to a first delivered message and through every page, in both themes, at desktop and phone width, and report anything that looks wrong, unfinished or inconsistent, with a screenshot.

## 6. The public repository starts from a fresh history (decided by the owner, 2026-11-29)
The public repository will be a new one made from a single commit of the finished tree. Today's repository is renamed and stays private as the archive, as was done once before (`skirl-archive`). Nothing of the old history, pull requests or CI runs is published. Prepare the tree for that:
- Nothing may depend on the old history: find every test, script, workflow and document that reads git history, tags, pull-request numbers or earlier commits (the going-public check's history search, changelog or spec references to pull requests by number, `git describe`, the release notes' generation, anything comparing against a base commit) and make each correct in a repository whose first commit is this tree. References to old pull requests become plain words ("the SEC2 round"), not dead links.
- `docs/security/going-public.md` and `scripts/check-going-public.sh` are rewritten for this path: the two "Decisions" boxes are resolved (the review is fixed, released and deployed; the fresh history publishes neither the label nor the host), and the document gives the owner's steps in order for: renaming the current repository, creating the new private one, pushing the single commit, running CI there on the self-hosted runners while it is still private, applying each setting, deleting `RUNS_ON`, making it public, tagging `v1.0.0-rc.1`, checking the draft release and the published images, and installing from them. Each step has its command and what to expect. Research anything about GitHub's behaviour you rely on (what a rename does to the old address, to Dependabot, to package ownership on ghcr.io, to the Claude GitHub app's access).
- The single commit's author is the owner's GitHub no-reply address and its message is plain ("Skirl 1.0.0-rc.1"). Say exactly which command produces it from `main` without carrying history.
- Whatever exists only in today's repository settings and must be recreated in the new one (variables, rulesets, Dependabot and code-scanning settings, the Actions permissions) is listed with the command to set each.

## Out of scope
New features, new senders, the hosted cloud, trimming the main script's size, changing any GitHub setting, tagging, publishing.

## Acceptance
- `scripts/check-going-public.sh` passes on every in-tree check (16) with no exclusion for the review, and reports the settings checks for the owner to act on.
- No shipped proxy configuration logs a secret-bearing path.
- Every command in the newcomer documents was run and works.
- The install guide installs the tag it names.
- `VERSION` is `1.0.0-rc.1` and the release dry run passes for it.

## Report back
What changed per item. The names and secrets search results. Each Dependabot PR's verdict. The known-limits list as it now reads. The unfinished-things list. The screenshots' findings. The exact list of what the owner must do by hand to go public by the fresh-repository path (section 6), in order, with the command for each and what to expect, checked against today's GitHub documentation.
