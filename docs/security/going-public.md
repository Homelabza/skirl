# Going public

How `homelabza/skirl` becomes public: the owner's steps in order, each with its command and what to expect, and what must be true on GitHub before and after, with the command that shows each. It answers CI1, CI2 and CI9 of the [security review](review-2026-11.md), and the release's hygiene (settings 11 to 15, [SEC3](../specs/SEC3.md) section C): everything the workflows, the release gate and the documents rely on that only GitHub's settings can make true. Settings 1 to 10 keep strangers' code off the runners and make a version tag mean what the release checks; 11 to 15 keep `main`, the releases and the images trustworthy once people use them. Checks 16 to 18 read what the tree publishes; 19 to 21 ([SEC4](../specs/SEC4.md), section 3.2) find any alert of GitHub's scanners left open.

The public repository is a new one, made from a single commit of the finished tree ([RC1](../specs/RC1.md), section 6, the owner's decision of 2026-11-29). Today's repository is renamed and stays private as the archive. Nothing of the old history, its pull requests, its branches or its CI runs is published. The old history names the runners' label and the owner's live server, carries the owner's own e-mail address in the last three commits made by merging in the web interface, and the runs' logs name the self-hosted runners; a fresh repository carries none of it.

It went public on 2026-11-30 by these steps. Where GitHub answered otherwise than this page first said, the step now says what it answered, and the order is the one that worked on GitHub's free plan: a private repository there refuses settings 4, 10 and 11, so they are applied in the minutes after it becomes public (step 9). The first tag, `v1.0.0-rc.1`, was built and never published: its release run's last check refused the signature, because the documented command spelled the organisation `homelabza` and the signature `Homelabza` (step 10). `1.0.0-rc.2` is the release candidate to publish.

## Why settings, not the workflows

A `pull_request` run uses the workflow file of the pull request's merge commit, so a fork's pull request runs the workflow as the fork wrote it ([Events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request)). It can replace any job's `runs-on` with the self-hosted runners' labels, and nothing in a workflow file can stop that: the fork edits the file. Deleting the `RUNS_ON` variable changes nothing for such a pull request.

The runners are permanent machines on the owner's network, with Docker and passwordless sudo, shared with other repositories (CI2). GitHub's own advice: "self-hosted runners should almost never be used for public repositories on GitHub, because any user can open pull requests against the repository and compromise the environment" ([Secure use reference](https://docs.github.com/en/actions/reference/security/secure-use#hardening-for-self-hosted-runners)).

So only GitHub's settings keep a stranger's code off the runners. Settings 1 to 3 below together keep every self-hosted runner away from this repository's jobs, whatever a workflow names; setting 5 on its own stops strangers opening pull requests at all. The rest make an approved or merged change less dangerous.

## Check them

```sh
scripts/check-going-public.sh
```

Run it in a clone of the new repository (step 3 makes one): checks 16 to 18 read the files and the history of the clone it runs in, which must be what is published. In a clone of the archive, 17 and 18 fail, as they should. Checks 19 to 21 read the repository's open alerts on GitHub, wherever it runs.

It only reads: every request to GitHub is a `gh api` GET, the images' visibility is asked of ghcr.io as a stranger asks it (setting 15), and the tree checks are `git grep` and `git log`. It changes no setting. Each line starts with `pass`, `FAIL` or `cannot check`, and ends with the command that shows the same thing. The last line counts them. It exits 0 when everything passes, 1 when something fails, and 2 when nothing fails but something could not be checked.

`cannot check` says why: usually the signed-in account cannot see that setting (GitHub answers 403 or 404, and names the permission it wants when it can). The organisation's settings need an organisation owner, and with a classic token the `admin:org` scope:

```sh
gh auth refresh -h github.com -s admin:org
```

A missing answer is never a pass. Run it after each step below that changes a setting.

The script is `scripts/goingpublic` (Go). Its tests check it against recorded answers, never the real repository, organisation or registry (`go test ./scripts/goingpublic`, part of CI's `go test ./...`).

## The steps, in order

The commands use `gh` signed in as the owner (an organisation owner, `admin:org`), from the clone named in each step. The archive's new name here is `skirl-history`: any name not in use will do, but not `skirl-archive`, which the first archive holds.

### 0. Before you start

- **Commits carry the project's address, merges made on GitHub the account's no-reply address.** The owner's own commits carry the project's commit address, `no-reply@skirl.app`, verified on his GitHub account. It takes two settings of the account, under **Settings → Emails** ("Access"; [Setting your commit email address](https://docs.github.com/en/account-and-profile/how-tos/email-preferences/setting-your-commit-email-address)), and the clone's own `user.email`:
  - **Keep my email addresses private**: on. A merge or an edit made in the web interface then carries the account's GitHub no-reply address, `ID+USERNAME@users.noreply.github.com`, never a private one. Check what the web interface will use:

    ```sh
    gh repo view homelabza/skirl --json viewerDefaultCommitEmail --jq .viewerDefaultCommitEmail
    ```

    Expect an address ending in `@users.noreply.github.com`: the one merges made on GitHub will carry.
  - **Block command line pushes that expose my email**: off. It refuses a push whose commit carries an address of the account kept private, and `no-reply@skirl.app` is one, so it would refuse the owner's own pushes ([Blocking command line pushes](https://docs.github.com/en/account-and-profile/how-tos/email-preferences/blocking-command-line-pushes-that-expose-your-personal-email-address)). With it off, only the clone's own setting keeps another address out of a push, and check 18 finds one only once it is in the history. In the clone you commit from (the archive's until step 3, then the fresh clone):

    ```sh
    git config user.email
    ```

    Expect `no-reply@skirl.app`. If it prints anything else, set it: `git config user.email no-reply@skirl.app`.

  So the history holds two addresses, `no-reply@skirl.app` on the commits the owner makes and pushes and the account's GitHub no-reply address on the merges made on GitHub (whose committer is `noreply@github.com`), and both are fine, as neither is anyone's own address. Check 18 accepts these and nothing else. The last three merges on the archive's `main` were made with the owner's own address; check 18 fails on any such commit in the new repository.
- **Record what the settings hold today.** [What only the old repository's settings hold](#what-only-the-old-repositorys-settings-hold) lists each with the command that reads it. Run those against `homelabza/skirl` now or against `homelabza/skirl-history` after step 1, before step 5.
- **`main` is the finished tree**: the RC1 pull request merged, CI passed for it, `VERSION` is `1.0.0-rc.1`.

### 1. Rename the current repository

```sh
gh repo rename skirl-history --repo homelabza/skirl --yes
gh api repos/homelabza/skirl-history --jq '{full_name, private}'
```

Expect `{"full_name":"homelabza/skirl-history","private":true}`. Settings (**Repository name** → **Rename**) does the same.

What a rename does ([Renaming a repository](https://docs.github.com/en/repositories/creating-and-managing-repositories/renaming-a-repository)):

- **The old address redirects** to the renamed repository, on the web and for `git clone`, `fetch` and `push`, but only until a repository takes the old name: "do not reuse the original name of the renamed repository. If you do, redirects to the renamed repository will no longer work." Step 2 does exactly that, on purpose: from then on `homelabza/skirl` is the new repository.
- **So every clone of the old repository must point at the archive before step 2.** A push from a clone still pointing at `homelabza/skirl` would send its branch, with the whole old history behind it, into the new repository. In the main checkout (its worktrees share its configuration), and in any other clone:

  ```sh
  git remote set-url origin https://github.com/homelabza/skirl-history.git
  git remote get-url origin
  ```
- **Dependabot, its pull requests, the issues, the pull requests, the Actions runs and the variables stay with the archive.** GitHub's page on renaming says nothing about Dependabot; its alerts and pull requests belong to the repository, which a rename does not change. The new repository gets Dependabot from `.github/dependabot.yml` and the settings of step 5.
- **Packages stay linked to the archive.** A container package belongs to the organisation and is linked to a repository, and it inherits that repository's access ([Connecting a repository to a package](https://docs.github.com/en/packages/learn-github-packages/connecting-a-repository-to-a-package)). GitHub's pages say nothing about a rename; the link is the repository's, so if `ghcr.io/homelabza/skirl` or `skirl-docker` was ever pushed from the old repository, expect it to stay the archive's, and the new repository's release workflow unable to write it until the package is linked to the new one (unlink, then link) or given **Manage Actions access** for `skirl` with the write role ([Configuring a package's access control](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)). If no image was ever pushed, the first release creates both, linked to the new repository by the image's `org.opencontainers.image.source` label.
- **A GitHub App has the repositories it was given.** An app installed with **Only select repositories** has none of the new repository until it is added (it gets those it creates itself, which is not the case here); one with **All repositories** covers it. The Claude GitHub app is one to check ([Reviewing and modifying installed GitHub Apps](https://docs.github.com/en/apps/using-github-apps/reviewing-and-modifying-installed-github-apps)). See which: `gh api orgs/homelabza/installations --jq '.installations[] | {app_slug, repository_selection}'`. Add the new one in organisation **Settings → GitHub Apps** (under "Third-party Access") **→ Configure → Repository access**, if it should have it.

### 2. Create the new private repository

```sh
gh repo create homelabza/skirl --private --description "Self-hosted push notifications, compatible with ntfy"
gh api repos/homelabza/skirl --jq '{full_name, private, size}'
```

Expect `{"full_name":"homelabza/skirl","private":true,"size":0}`: empty, no README, no licence file (the tree brings its own). Copy the description, homepage and topics from the archive instead if they differ ([below](#what-only-the-old-repositorys-settings-hold)).

So that step 3's push runs CI on the self-hosted runners (step 4), give the new repository the runners now, while it is private:

```sh
gh variable set RUNS_ON --repo homelabza/skirl --body "$(gh variable get RUNS_ON --repo homelabza/skirl-history)"
gh api 'orgs/homelabza/actions/runner-groups?per_page=100' --jq '.runner_groups[] | {id, name, visibility, allows_public_repositories}'
```

A group whose `visibility` is `all` serves every private repository of the organisation, the new one included. One with `selected` needs it added: `gh api -X PUT orgs/homelabza/actions/runner-groups/<id>/repositories/$(gh api repos/homelabza/skirl --jq .id)` ([runner groups API](https://docs.github.com/en/rest/actions/self-hosted-runner-groups)).

Actions must be on for the new repository before the push, or the push starts nothing, and only another push to `main` would:

```sh
gh api repos/homelabza/skirl/actions/permissions --jq .enabled
```

Expect `true`. If the organisation allows Actions only in selected repositories, add it (organisation **Settings → Actions → General**, or `gh api -X PUT orgs/homelabza/actions/permissions/repositories/$(gh api repos/homelabza/skirl --jq .id)`).

### 3. Push the single commit

In the archive's clone (its `origin` is `skirl-history` since step 1). `git commit-tree` makes a commit of `main`'s tree with no parent, so nothing of the history comes with it; the push sends only that commit and the files it holds.

```sh
git fetch origin main
name=$(gh api user --jq '.name // .login')
addr=no-reply@skirl.app
commit=$(GIT_AUTHOR_NAME="$name" GIT_AUTHOR_EMAIL="$addr" GIT_COMMITTER_NAME="$name" GIT_COMMITTER_EMAIL="$addr" \
  git commit-tree 'origin/main^{tree}' -m 'Skirl 1.0.0-rc.1')
git push https://github.com/homelabza/skirl.git "${commit}:refs/heads/main"
```

Expect `* [new branch] <commit> -> main`. The first push may also answer `This repository moved`, with `https://github.com/Homelabza/skirl.git` as the new location. That is the same new repository, with the organisation's name as GitHub writes it (a capital H), not the archive: the archive is `skirl-history`, and the old name stopped leading there when step 2 took it (step 1). The commands below show what the new repository holds. The address is the project's commit address (step 0), verified on the owner's account, so GitHub shows the commit as his; author and committer are both set, as the committer would otherwise be the clone's own `user.email`. Check what GitHub holds:

```sh
gh api repos/homelabza/skirl/commits --jq 'length'
gh api repos/homelabza/skirl/commits/main --jq '{parents: (.parents | length), tree: .commit.tree.sha, author: .commit.author.email, committer: .commit.committer.email, message: .commit.message}'
git rev-parse 'origin/main^{tree}'
```

Expect `1`; then `0` parents, the same tree as `origin/main`'s (the last line), `no-reply@skirl.app` twice, and `Skirl 1.0.0-rc.1`. Rehearsed on scratch copies (an empty bare repository standing in for the new one): one commit, no parent, the tree identical to the source's, exactly the objects that commit reaches and none of the history's, and checks 16 to 18 passing in a clone of it.

From here on, work in a fresh clone of the new repository, with the same identity for every later commit and tag:

```sh
git clone https://github.com/homelabza/skirl.git skirl-public && cd skirl-public
git config user.name "$name" && git config user.email no-reply@skirl.app
git log --oneline
```

Expect one line. Make Claude Code sessions work in this clone from now on, never in the archive's.

### 4. Run CI there on the self-hosted runners while it is still private

The push to `main` started CI and CodeQL on the runners (`RUNS_ON`, step 2): a `push` event "runs your workflow when you push a commit or tag", and GitHub takes the workflow files "present in the associated commit SHA or Git ref of the event", here the single commit's `.github/workflows/` ([Events that trigger workflows: push](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#push); [Workflows](https://docs.github.com/en/actions/concepts/workflows-and-actions/workflows)). It shows the tree passes on the runners before anything is public. Run the release workflow's dry run too:

```sh
gh run list --repo homelabza/skirl --branch main --event push
gh workflow run release.yml --repo homelabza/skirl --ref main
gh run list --repo homelabza/skirl --workflow release.yml --limit 1
```

Expect CI and CodeQL `completed` / `success` for the commit, and the dry run likewise (it publishes nothing). CodeQL prints its findings in the log while the repository is private, and uploads them once it is public (`codeql.yml`). Dependabot may open its first pull requests now (`.github/dependabot.yml`); their CI runs on the runners too.

These runs are deleted in step 7, before the repository is public (see there). The release gate then has no CI run to point to, which step 10 deals with.

### 5. Apply the settings a private repository accepts

Apply settings 1, 2, 5, 7, 8 and 13 now, each with the command under it ([The settings](#the-settings)): the organisation's (1, 2), who may open pull requests (5), the repository's Actions settings (7, 8) and immutable releases (13). The others wait:

- **Setting 4** (approval for outside contributors' runs): a private repository refuses it, `422` "Fork PR approval is not allowed for private repositories."
- **Settings 10 and 11** (the rulesets): on GitHub's free plan a private repository has none, `403` "Upgrade to GitHub Pro or make this repository public to enable this feature."
- **Settings 12 and 14** exist only for a public repository.
- **Setting 15** needs the images a release publishes (step 11).

4, 10, 11, 12 and 14 are applied at once after the switch (step 9). Then recreate whatever else the archive's settings hold ([below](#what-only-the-old-repositorys-settings-hold)), and run the script in the fresh clone:

```sh
scripts/check-going-public.sh
```

Expect every line to pass but 4, 10, 11, 12 and 14 (step 9), 9 (`RUNS_ON` is still set: step 6) and 15 (nothing published yet: the images are FAIL, not public or not there, and which repository they belong to is `cannot check`). Setting 7's list of actions takes effect only once the repository is public: GitHub documents `patterns_allowed` as applying to public repositories only ([Actions permissions API](https://docs.github.com/en/rest/actions/permissions)).

### 6. Delete RUNS_ON

```sh
gh variable delete RUNS_ON --repo homelabza/skirl
gh api repos/homelabza/skirl/actions/variables --jq '.variables[].name'
gh api repos/homelabza/skirl/actions/organization-variables --jq '.variables[].name'
```

Neither list may name `RUNS_ON` (setting 9). From now on every job runs on GitHub's hosted runners.

### 7. Delete every workflow run

Every run so far was on the self-hosted runners, and each job's record names its runner, runner group and labels (`runner_name`, `runner_group_name`, `labels` in the [workflow jobs API](https://docs.github.com/en/rest/actions/workflow-jobs)). Making the repository public publishes them: "Actions history and logs will be visible to everyone" ([Setting repository visibility](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/managing-repository-settings/setting-repository-visibility)). Delete them all, Dependabot's included:

```sh
gh run list --repo homelabza/skirl --limit 1000 --json databaseId --jq '.[].databaseId' | xargs -n1 gh run delete --repo homelabza/skirl
gh api repos/homelabza/skirl/actions/runs --jq .total_count
```

Expect `0`. `gh run delete` only asks GitHub to delete a run, and the run goes some time later: repeat both until the count is `0`, and only then make the repository public. This also deletes the CI run that passed on `main`, which the tag needs (step 10).

### 8. Make it public

```sh
gh repo edit homelabza/skirl --visibility public --accept-visibility-change-consequences
gh api repos/homelabza/skirl --jq .visibility
```

Expect `public`. Settings → **Danger Zone** → **Change visibility** does the same. GitHub warns, among others: "Actions history and logs will be visible to everyone", "Anyone can fork your repository", "All push rulesets will be disabled", and the repository "will automatically gain access to GitHub Advanced Security features" ([Setting repository visibility](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/managing-repository-settings/setting-repository-visibility)).

### 9. At once, the settings only a public repository accepts

Straight after step 8, apply settings 4 (approval for outside contributors' runs), 10 and 11 (the rulesets on the version tags and on `main`), 12 (private vulnerability reporting) and 14 (secret scanning, push protection, Dependabot's alerts and security updates), each with the command under it. In the minutes between, setting 5 already stops strangers opening pull requests, and settings 1 to 3 keep every job off the self-hosted runners. Then run the script:

```sh
scripts/check-going-public.sh
```

Expect every line to pass but 15 (nothing published yet: FAIL for the images, `cannot check` for which repository they belong to), and 19 to 21 until the scanners have read the new repository and their alerts are closed: code scanning has no analysis before CodeQL's first run on `main`, and secret scanning reads the whole tree once it is on.

### 10. Tag v1.0.0-rc.2

The tag needs a new push to `main` through a pull request first. The release workflow's plan job refuses a tag unless CI passed for the tagged commit on `main` (`release.yml`: a run with `event=push` and `branch=main`). Step 7 deleted that run, and `ci.yml` has no manual trigger: it runs only on a push to `main` and on pull requests. So make a change by pull request (setting 11 refuses a direct push): its CI is the first on GitHub's runners, and merging it pushes a new commit to `main`, whose CI is the run the tag needs. For `v1.0.0-rc.2` that pull request is the one that raised `VERSION` to `1.0.0-rc.2`. Then check it passed:

```sh
gh run list --repo homelabza/skirl --workflow ci.yml --branch main --event push --limit 1
```

Expect `completed` and `success`, for the commit at the tip of `main`. Then, in the fresh clone, on `main` as GitHub has it:

```sh
git pull --ff-only
cat VERSION
git tag v1.0.0-rc.2 origin/main
git push origin refs/tags/v1.0.0-rc.2
gh run list --repo homelabza/skirl --workflow release.yml --limit 1
```

Expect `1.0.0-rc.2`, then a `release.yml` run for the tag, on GitHub's runners. Tag only now: artifact attestations work only in public repositories on GitHub Free, Pro and Team ([actions/attest-build-provenance](https://github.com/actions/attest-build-provenance)). Its plan job refuses unless the tag is `vMAJOR.MINOR.PATCH-rc.N`, equals `v` + `VERSION`, names a commit on `main`, and CI passed for that commit on `main` (above). Then it builds everything twice and compares, pushes both images under `1.0.0-rc.2` alone, attests them and the archives, makes a draft release marked as a pre-release, and checks what it published with the documented commands. Only the owner can push the tag (setting 10).

**`v1.0.0-rc.1`, built and never published.** The owner pushed it on 2026-12-01. Its run built and compared everything, pushed both images under `1.0.0-rc.1`, attested them and the archives and made the draft release; then its last job, "Verify the published files and image with the documented commands", failed at the first archive: `Error: verifying with issuer "sigstore.dev"`. The command's `--cert-identity` was `https://github.com/homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.1`, and the certificate's identity is `https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.1`: the organisation is `Homelabza`, with a capital H, as GitHub names it, and `gh attestation verify` compares the identity letter for letter, where git, `--repo`, the API and GitHub's web addresses all ignore case. The same command with `Homelabza` passes. So its draft was never published, and `promote.yml` never ran for it; its images are in the packages under `1.0.0-rc.1` and become visible when the packages are made public (step 11), with no release that names them. Since `1.0.0-rc.2`, `release.yml` and `promote.yml` build the identity from GitHub's own names for the server and the repository (`${{ github.server_url }}/${{ github.repository }}`) instead of writing it out, the documents write `Homelabza`, and `scripts/release/ci_supplychain_test.go` (`TestSignerIdentityNamesTheOwnerAsGitHubDoes`) fails on any `--cert-identity` or `--signer-workflow` in the repository that does not name the owner exactly so.

Why the private rehearsal did not catch it: there, the release workflow ran only as a dry run (step 4), which builds and checks the files but publishes and attests nothing, so its verify job, the only one that runs `gh attestation verify`, does not run (`if: needs.plan.outputs.publish == 'true'`). A private repository on GitHub's free plan cannot make attestations at all, so until the first tag of the public repository there was no certificate to compare the identity with. The tests compared the commands with each other and with the identity as the tests themselves wrote it, in the same lower case, and every other use of the name ignores case, so nothing else could fail on it.

### 11. Check the draft release and the published images

```sh
gh release view v1.0.0-rc.2 --repo homelabza/skirl --json isDraft,isPrerelease,assets --jq '{isDraft, isPrerelease, assets: [.assets[].name]}'
```

Expect `"isDraft": true`, `"isPrerelease": true`, and the archives for every platform, `SHA256SUMS` and the SBOM. Now setting 15: both packages exist, private, as every new package is ("When you first publish a package, the default visibility is private"); allow public packages in the organisation, make each public and give only `skirl` Actions access. Then, as anyone would:

```sh
docker buildx imagetools inspect ghcr.io/homelabza/skirl:1.0.0-rc.2
docker buildx imagetools inspect ghcr.io/homelabza/skirl-docker:1.0.0-rc.2
gh attestation verify oci://ghcr.io/homelabza/skirl:1.0.0-rc.2 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.2 --source-ref refs/tags/v1.0.0-rc.2 --deny-self-hosted-runners
gh attestation verify oci://ghcr.io/homelabza/skirl-docker:1.0.0-rc.2 --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0-rc.2 --source-ref refs/tags/v1.0.0-rc.2 --deny-self-hosted-runners
docker buildx imagetools inspect ghcr.io/homelabza/skirl:latest
```

Expect three platforms (linux amd64, arm64, arm/v7) for each image, both attestations verified, and no `latest` (nor `1`, `1.0`): a pre-release moves no tag. Check a downloaded archive the same way ([Checking a download](../install.md#checking-a-download), with `v1.0.0-rc.2`). The script now passes on every line. Publish the draft (Releases → the draft → **Publish release**) when the install below works: `promote.yml` then runs and moves no tag, as it is a pre-release, and the release becomes immutable (setting 13).

### 12. Install from them

Follow `docs/testing/release-candidate.md`: `1.0.0-rc.2` from the published image into an empty folder on the owner's server, beside the test install, and what to check there.

## The settings

### 1. Every runner group refuses public repositories

Organisation **Settings → Actions → Runner groups**: for each group, public repositories not allowed. This includes **Default**, where a runner goes when no group is named. If the groups come from an enterprise, the enterprise's setting must be off too.

```sh
gh api 'orgs/homelabza/actions/runner-groups?per_page=100' --jq '.runner_groups[] | {name, allows_public_repositories, inherited, inherited_allows_public_repositories}'
```

Every group must show `"allows_public_repositories": false`, and an inherited one `"inherited_allows_public_repositories": false` as well. GitHub: "By default, only private repositories can access runners in a runner group, but you can override this" ([Managing access to self-hosted runners](https://docs.github.com/en/actions/how-tos/manage-runners/self-hosted-runners/manage-access); [runner groups API](https://docs.github.com/en/rest/actions/self-hosted-runner-groups)).

Set it: `gh api -X PATCH orgs/homelabza/actions/runner-groups/<id> -f name='<name>' -F allows_public_repositories=false`.

### 2. No repository may have runners of its own

Runner groups cover the organisation's runners only. A runner registered on the repository itself would serve its public pull requests whatever the groups say. Organisation **Settings → Actions → General → Runners**: **Disabled** ("self-hosted runners cannot be created at the repository level"), or **Selected repositories** without `skirl` ([Disabling or limiting GitHub Actions for your organization](https://docs.github.com/en/organizations/managing-organization-settings/disabling-or-limiting-github-actions-for-your-organization)).

```sh
gh api orgs/homelabza/actions/permissions/self-hosted-runners
```

`"enabled_repositories": "none"`, or `"selected"` with `skirl` absent from `gh api orgs/homelabza/actions/permissions/self-hosted-runners/repositories` ([Actions permissions API](https://docs.github.com/en/rest/actions/permissions); [added 2025-07-31](https://github.blog/changelog/2025-07-31-github-actions-new-apis-and-windows-latest-migration-notice/)).

Set it: `gh api -X PUT orgs/homelabza/actions/permissions/self-hosted-runners -f enabled_repositories=none`.

### 3. The repository has no runners of its own

Repository **Settings → Actions → Runners** lists none. A new repository has none.

```sh
gh api 'repos/homelabza/skirl/actions/runners?per_page=100' --jq .total_count
```

`0` ([self-hosted runners API](https://docs.github.com/en/rest/actions/self-hosted-runners)).

### 4. Every outside contributor's workflows wait for approval

Repository **Settings → Actions → General → Approval for running fork pull request workflows from contributors**: **Require approval for all external contributors**.

```sh
gh api repos/homelabza/skirl/actions/permissions/fork-pr-contributor-approval --jq .approval_policy
```

`all_external_contributors` ([Actions permissions API](https://docs.github.com/en/rest/actions/permissions)). On its own this is not enough: once someone approves a run, the fork's workflow runs as written, `runs-on` included, and with the weaker policies "a user that has had any commit or pull request merged into the repository will not require approval" ([Managing GitHub Actions settings for a repository](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository)). Read a fork's workflow changes before approving a run.

Set it, once the repository is public (step 9): `gh api -X PUT repos/homelabza/skirl/actions/permissions/fork-pr-contributor-approval -f approval_policy=all_external_contributors`. A private repository refuses it: `422` "Fork PR approval is not allowed for private repositories.".

### 5. Only collaborators may open pull requests

Skirl takes no outside code ([CONTRIBUTING.md](../../CONTRIBUTING.md)), so nobody else needs to open one. Repository **Settings → General → Features**: **Restrict pull requests to collaborators** (or **Disable pull requests entirely**) ([2026-02-13](https://github.blog/changelog/2026-02-13-new-repository-settings-for-configuring-pull-request-access/)).

```sh
gh api repos/homelabza/skirl --jq '{has_pull_requests, pull_request_creation_policy}'
```

`"pull_request_creation_policy": "collaborators_only"`, or `"has_pull_requests": false` ([repositories API](https://docs.github.com/en/rest/repos/repos)). This is a lasting setting; the interaction limits (`collaborators_only` there) last six months at most ([interactions API](https://docs.github.com/en/rest/interactions/repos)).

Set it: `gh api -X PATCH repos/homelabza/skirl -f pull_request_creation_policy=collaborators_only`.

### 6. No pull request from a fork is open

An open pull request keeps getting `pull_request` runs when its author pushes to it. A new repository has none but Dependabot's, which come from the repository itself.

```sh
gh api 'repos/homelabza/skirl/pulls?state=open&per_page=100' --jq '.[] | {number, from: .head.repo.full_name}'
```

Every one must come from `homelabza/skirl` itself. Close the others first.

### 7. Only chosen actions run, each pinned to a commit

Repository **Settings → Actions → General → Actions permissions**: **Allow homelabza, and select non-homelabza, actions and reusable workflows**, with the ones the workflows use (today: `actions/*`, `docker/*`, `github/codeql-action/*`, `golangci/golangci-lint-action`, `lycheeverse/lychee-action`; `scripts/release/workflow_test.go` keeps the list), and **Require actions to be pinned to a full-length commit SHA** on. The workflows already pin every action this way.

```sh
gh api repos/homelabza/skirl/actions/permissions --jq '{allowed_actions, sha_pinning_required}'
```

`"allowed_actions": "selected"` (or `"local_only"`) and `"sha_pinning_required": true` ([Actions permissions API](https://docs.github.com/en/rest/actions/permissions); [SHA pinning, 2025-08-15](https://github.blog/changelog/2025-08-15-github-actions-policy-now-supports-blocking-and-sha-pinning-actions/)).

Set it: "Actions created by GitHub are located in the `actions` and `github` organizations", which `github_owned_allowed` covers; the other three are patterns.

```sh
gh api -X PUT repos/homelabza/skirl/actions/permissions -F enabled=true -f allowed_actions=selected -F sha_pinning_required=true
gh api -X PUT repos/homelabza/skirl/actions/permissions/selected-actions -F github_owned_allowed=true -F verified_allowed=false \
  -f 'patterns_allowed[]=docker/*' -f 'patterns_allowed[]=golangci/golangci-lint-action@*' -f 'patterns_allowed[]=lycheeverse/lychee-action@*'
```

### 8. A workflow's token reads, and cannot approve pull requests

Repository **Settings → Actions → General → Workflow permissions**: read-only (the `contents` and `packages` permissions), and **Allow GitHub Actions to create and approve pull requests** off. Each workflow asks for what more it needs.

```sh
gh api repos/homelabza/skirl/actions/permissions/workflow
```

`"default_workflow_permissions": "read"` and `"can_approve_pull_request_reviews": false`.

Set it: `gh api -X PUT repos/homelabza/skirl/actions/permissions/workflow -f default_workflow_permissions=read -F can_approve_pull_request_reviews=false`.

### 9. RUNS_ON is deleted

Not a safeguard against forks (see above), but without it every job of this repository runs on GitHub's hosted runners, as a public repository's jobs must. Step 6.

```sh
gh api repos/homelabza/skirl/actions/variables --jq '.variables[].name'
gh api repos/homelabza/skirl/actions/organization-variables --jq '.variables[].name'
```

Neither list may name `RUNS_ON`: an organisation variable shared with the repository counts as much as the repository's own ([variables API](https://docs.github.com/en/rest/actions/variables)).

### 10. Only the owner makes or moves a version tag

The documented attestation check accepts what the release workflow built for a tag `v…` ([Checking a download](../install.md#checking-a-download)), so it is worth what that tag is worth: a tag ruleset on `refs/tags/v*` restricts creating, updating and deleting them to the owner. Repository **Settings → Rules → Rulesets → New ruleset → New tag ruleset**: enforcement **Active**, target `refs/tags/v*`, with **Restrict creations**, **Restrict updates** and **Restrict deletions**, and the owner as the only bypass ([Creating rulesets for a repository](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository); [Available rules](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)).

```sh
gh api 'repos/homelabza/skirl/rulesets?targets=tag&includes_parents=true' --jq '.[].id'
gh api repos/homelabza/skirl/rulesets/<id>
```

One with `"target": "tag"`, `"enforcement": "active"`, `refs/tags/v*` in `conditions.ref_name.include`, and rules of type `creation`, `update` and `deletion` ([rulesets API](https://docs.github.com/en/rest/repos/rules)).

On GitHub's free plan a private repository has no rulesets: `403` "Upgrade to GitHub Pro or make this repository public to enable this feature." Set it once the repository is public (step 9), with the owner himself as the bypass (a user may be one since [2026-05-07](https://github.blog/changelog/2026-05-07-repository-rulesets-user-bypass-and-branch-renaming)):

```sh
gh api -X POST repos/homelabza/skirl/rulesets --input - <<EOF
{"name": "Version tags", "target": "tag", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": []}},
 "rules": [{"type": "creation"}, {"type": "update", "parameters": {"update_allows_fetch_and_merge": false}}, {"type": "deletion"}],
 "bypass_actors": [{"actor_id": $(gh api user --jq .id), "actor_type": "User", "bypass_mode": "always"}]}
EOF
```

If the archive has one, copying it is the same: `gh api repos/homelabza/skirl-history/rulesets/<id> --jq '{name, target, enforcement, conditions, rules, bypass_actors}' | gh api -X POST repos/homelabza/skirl/rulesets --input -`.

### 11. `main` takes changes only by pull request, and is never forced or deleted

A release tag must be on `main`, and CI must have passed for its commit there (`release.yml`'s plan job). That means something only if nothing reaches `main` without a pull request and nothing rewrites it. Repository **Settings → Rules → Rulesets → New ruleset → New branch ruleset**: enforcement **Active**, targeting the default branch, with **Restrict deletions**, **Block force pushes** and **Require a pull request before merging** (also **Require status checks to pass**, with CI's jobs, though the script does not ask for it). Classic branch protection with the same three passes too. Like setting 10, it waits until the repository is public on GitHub's free plan (step 9); it would refuse step 3's push in any case.

```sh
gh api 'repos/homelabza/skirl/rules/branches/main?per_page=100' --jq '.[].type'
```

`pull_request`, `non_fast_forward` and `deletion` among them ([rules for a branch](https://docs.github.com/en/rest/repos/rules#get-rules-for-a-branch); [branch protection](https://docs.github.com/en/rest/branches/branch-protection#get-branch-protection)).

Set it, then add CI's jobs as required checks in the ruleset's page (they are offered once CI has run in the repository: after step 7, step 10's pull request is the first), or copy the archive's ruleset as in setting 10:

```sh
gh api -X POST repos/homelabza/skirl/rulesets --input - <<'EOF'
{"name": "main", "target": "branch", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
 "rules": [{"type": "deletion"}, {"type": "non_fast_forward"},
  {"type": "pull_request", "parameters": {"required_approving_review_count": 0, "dismiss_stale_reviews_on_push": false,
   "require_code_owner_review": false, "require_last_push_approval": false, "required_review_thread_resolution": false}}]}
EOF
```

### 12. Security problems can be reported privately

[SECURITY.md](../../SECURITY.md) tells people to report a problem through GitHub's private reporting, which exists for public repositories only ("Owners and administrators of public repositories can allow security researchers to report vulnerabilities securely"). Repository **Settings → Advanced Security** (under "Security and quality") **→ Private vulnerability reporting**: **Enable** ([Configuring private vulnerability reporting](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/configure-vulnerability-reporting/configuring-private-vulnerability-reporting-for-a-repository)). Step 9.

```sh
gh api repos/homelabza/skirl/private-vulnerability-reporting
```

`{"enabled": true}` ([private vulnerability reporting API](https://docs.github.com/en/rest/repos/repos#check-if-private-vulnerability-reporting-is-enabled-for-a-repository)).

Set it: `gh api -X PUT repos/homelabza/skirl/private-vulnerability-reporting`.

### 13. Published releases are immutable

Once a release is published, its tag cannot be moved and its assets cannot be changed or deleted, so the `SHA256SUMS` and archives a user checked stay the ones there ([Immutable releases](https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/immutable-releases); [2025-10-28](https://github.blog/changelog/2025-10-28-immutable-releases-are-now-generally-available/)). The workflow only makes drafts, which stay editable until the owner publishes them. "Immutability will only apply to future releases", so turn it on before the first tag. Repository **Settings → General → Releases**: **Enable release immutability** ([Preventing changes to your releases](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/establish-provenance-and-integrity/preventing-changes-to-your-releases)).

```sh
gh api repos/homelabza/skirl/immutable-releases
```

`{"enabled": true, …}`. GitHub answers 404 when it is off, and also when the account is not the repository's admin, so the script counts a 404 as off ([immutable releases API](https://docs.github.com/en/rest/repos/repos#check-if-immutable-releases-are-enabled-for-a-repository)).

Set it: `gh api -X PUT repos/homelabza/skirl/immutable-releases`.

### 14. Secret scanning, push protection and Dependabot's security updates are on

A token pushed by mistake is found, or refused at the push; a dependency with an advisory gets its pull request ([.github/dependabot.yml](../../.github/dependabot.yml) relies on that setting). For a public repository "Secret scanning runs automatically for free"; a private organisation repository needs GitHub Secret Protection ([About secret scanning](https://docs.github.com/en/code-security/secret-scanning/introduction/about-secret-scanning)). Step 9. Repository **Settings → Advanced Security** (under "Security and quality"): **Secret Protection** → **Enable**, then **Push protection** → **Enable** ([Enabling push protection](https://docs.github.com/en/code-security/how-tos/secure-your-secrets/prevent-future-leaks/enabling-push-protection-for-your-repository)); **Dependabot alerts** and **Dependabot security updates** → **Enable** ([Configuring Dependabot security updates](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/secure-your-dependencies/configuring-dependabot-security-updates)).

```sh
gh api repos/homelabza/skirl --jq .security_and_analysis
```

`"status": "enabled"` for `secret_scanning`, `secret_scanning_push_protection` and `dependabot_security_updates`. Only the repository's admins (and the organisation's owners and security managers) see this part of the answer ([repositories API](https://docs.github.com/en/rest/repos/repos#get-a-repository)).

Set it:

```sh
gh repo edit homelabza/skirl --enable-secret-scanning --enable-secret-scanning-push-protection
gh api -X PUT repos/homelabza/skirl/vulnerability-alerts
gh api -X PUT repos/homelabza/skirl/automated-security-fixes
```

### 15. The images are public and belong to this repository

The install guide names `ghcr.io/homelabza/skirl` and `ghcr.io/homelabza/skirl-docker`. A new package is private; each must be public, and linked to this repository so that only its workflows may write it. First the organisation must allow public packages: **Organization settings → Packages → Package creation → Public**. Without it the package's page shows "Setting is disabled by organization administrators." Then, for each image, the package's **Package settings**: under **Manage Actions access**, only `skirl`; under **Danger Zone**, **Change visibility** → **Public**. "Once you make a package public, you cannot make it private again" ([Configuring a package's access control and visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)). Step 11.

The script checks each image as a stranger meets it, with no account and no scope: it asks ghcr.io for an anonymous pull token, then for the manifest of the version in `VERSION`. By hand, in a clone, for `skirl` and then `skirl-docker`:

```sh
curl -sS -H "Authorization: Bearer $(curl -sS 'https://ghcr.io/token?scope=repository:homelabza/skirl:pull' | jq -r .token)" -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json' "https://ghcr.io/v2/homelabza/skirl/manifests/$(cat VERSION)"
```

Expect the image's index, `"mediaType": "application/vnd.oci.image.index.v1+json"`: the script says pass. ghcr.io answers a private package and a missing one alike: it refuses the token, `403` and `DENIED`, and the script says FAIL, not public or not there. A public package without that version answers `404` and `MANIFEST_UNKNOWN`: FAIL, not there, as between changing `VERSION` and publishing that release. No answer at all is "cannot check".

Which repository each belongs to, only the packages API says, and it needs a classic token with `read:packages` (`gh auth refresh -h github.com -s read:packages`); without it, or before the first release, the script reports "cannot check" ([packages API](https://docs.github.com/en/rest/packages/packages#get-a-package-for-an-organization)):

```sh
gh api orgs/homelabza/packages/container/skirl --jq .repository.full_name
gh api orgs/homelabza/packages/container/skirl-docker --jq .repository.full_name
```

`Homelabza/skirl` (GitHub's own capitalisation of the organisation; the script compares the names ignoring case). A package linked to the archive (step 1) shows `Homelabza/skirl-history`: link it to the new repository. Who else may write them is by hand, below.

## In the tree (CI9)

Making a repository public publishes every file and its whole history. In the new repository the history is the one commit of step 3, so checks 16 to 18 read what that publishes. They read the clone they run in, so run them in the fresh clone.

**16. No file names the runners, the owner's hosts or a home folder.** The runners' own label is not written in `CONTRIBUTING.md` or `.github/workflows/ci.yml` (they say `RUNNER-LABEL`; the value lives in the `RUNS_ON` variable, which step 6 deletes), and neither the work orders nor the security review name the owner's live server or a runner (RC1). What stays on purpose: the generic labels `self-hosted`, `Linux` and `X64`, and CONTRIBUTING's account of what a self-hosted runner needs (Docker, passwordless sudo), because someone running these workflows on runners of their own needs it, and settings 1 to 3 keep this repository's jobs off the owner's. The search reads binary files too, in the C locale (in a UTF-8 one, git's patterns match nothing on a line that is not valid UTF-8, which is every line of a test database): a test database made in a scratch folder named after a home folder keeps that path. `scripts/goingpublic` (`TestSEC1_CI9_NoRunnerHostOrHomeFolderInTheTree`) keeps any new mention out of every file; only the script's own source, which states the pattern, is left out.

```sh
LC_ALL=C git grep -l -a -E 'proxmox0[0-9]|gha-px[0-9]|homelabza[.]com|[/-]Users[/-]' -- ':!scripts/goingpublic'
```

Nothing.

**17. No commit names them.** In the new repository, the single commit, and any commit after it.

```sh
LC_ALL=C git log --all --oneline -E -G 'proxmox0[0-9]|gha-px[0-9]|homelabza[.]com|[/-]Users[/-]' -- ':!scripts/goingpublic'
```

Nothing. In the one-commit repository this reads the same text as check 16; it matters for every commit after it. `git log -G` reads text changes only; check 16 reads the binary files of the tree. In a clone of the archive this lists ten commits, which is why the archive stays private.

**18. Every commit names its author and committer by the project's commit address or a GitHub no-reply address.** A person's own address in the history is published with it. Step 3 makes the commit with the project's address, and step 0 makes the web interface use the account's no-reply address for merges.

```sh
git log --all --format='%h %ae %ce'
```

Every address is `no-reply@skirl.app` (the owner's commits), ends in `@users.noreply.github.com` (merges made on GitHub, and bots), or is `noreply@github.com` (the web interface's committer). The script reads the project's address from `scripts/goingpublic/commit-address.txt`, the one place the checks have it, and takes nothing else: no look-alike such as `no-reply@skirl.app.example`, and no other address at `skirl.app`.

## Open alerts (SEC4)

GitHub's scanners file what they find under the repository's **Security** tab, and an alert nobody reads protects nobody: CodeQL ran on every push from the day the repository went public, and on 2026-12-01 none of its 23 open alerts had been read ([SEC4](../specs/SEC4.md)). Checks 19 to 21 count the open alerts of each list, every page of it, and fail on any, with how many and the first five by number and rule or type. Each is closed one way: fixed, or dismissed with the reason it cannot happen or that it is test code (SEC4's ground rules).

A list GitHub cannot fill fails too, and says why: with the feature off, or before CodeQL's first upload, no alert means that nothing looked. GitHub answers 403 or 404 both for that and for an account that may not read the list; the script tells them apart by GitHub's message, and says `cannot check`, with what is needed, only for the second. Reading code scanning and Dependabot alerts needs write access to the repository, and secret scanning alerts its admin; with a classic token, the `repo` or `security_events` scope (gh's usual sign-in has `repo`); with a fine-grained one, read access to Code scanning alerts, Secret scanning alerts and Dependabot alerts ([code scanning](https://docs.github.com/en/rest/code-scanning/code-scanning#list-code-scanning-alerts-for-a-repository), [secret scanning](https://docs.github.com/en/rest/secret-scanning/secret-scanning#list-secret-scanning-alerts-for-a-repository) and [Dependabot alerts](https://docs.github.com/en/rest/dependabot/alerts#list-dependabot-alerts-for-a-repository) APIs; [permissions for fine-grained tokens](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)).

**19. No code scanning alert is open.** CodeQL (`.github/workflows/codeql.yml`) files them, for the default branch.

```sh
gh api --paginate 'repos/homelabza/skirl/code-scanning/alerts?state=open&per_page=100' --jq '.[] | "#\(.number) \(.rule.id)"'
```

Nothing. `403` "Advanced Security must be enabled for this repository to use code scanning." means code scanning is off: on GitHub Free a private repository has none, as the archive answers. `404` "no analysis found" means CodeQL has not uploaded an analysis of the default branch yet. Both fail.

**20. No secret scanning alert is open.** A real secret is revoked first, then its alert closed. A made-up value in a test that looks like a provider's secret is closed as used in tests, and replaced by one no provider's could be: `TestSEC4_NoValueShapedLikeAProvidersSecret` (`scripts/goingpublic/secretshapes_test.go`, in CI's `go test ./...`) keeps every tracked file free of them.

```sh
gh api --paginate 'repos/homelabza/skirl/secret-scanning/alerts?state=open&per_page=100&hide_secret=true' --jq '.[] | "#\(.number) \(.secret_type_display_name)"'
```

Nothing. `hide_secret=true` leaves the secrets out of the answer, so the check never fetches one. `404` "Secret scanning is disabled on this repository." means it is off (setting 14): it fails. A `404` "Not Found" means the account is not the repository's admin: `cannot check`.

**21. No Dependabot alert is open.**

```sh
gh api --paginate 'repos/homelabza/skirl/dependabot/alerts?state=open&per_page=100' --jq '.[] | "#\(.number) \(.dependency.package.name) \(.security_advisory.ghsa_id)"'
```

Nothing. `403` "Dependabot alerts are disabled for this repository." means they are off (setting 14): it fails.

## What only the old repository's settings hold

The tree brings the workflows, `dependabot.yml`, the issue templates and `SECURITY.md`; everything else is a setting of the repository and must be made again. Read each from the archive, set it on the new one:

| What | Read it from the archive | Set it on the new repository |
|---|---|---|
| Description, homepage, topics | `gh repo view homelabza/skirl-history --json description,homepageUrl,repositoryTopics` | `gh repo edit homelabza/skirl --description '…' --homepage '…' --add-topic …` |
| Features and merging | `gh repo view homelabza/skirl-history --json hasIssuesEnabled,hasWikiEnabled,hasProjectsEnabled,hasDiscussionsEnabled,mergeCommitAllowed,squashMergeAllowed,rebaseMergeAllowed,deleteBranchOnMerge` | `gh repo edit homelabza/skirl --enable-wiki=false --enable-projects=false --enable-merge-commit=false --enable-rebase-merge=false --enable-squash-merge --delete-branch-on-merge` (as the archive has them) |
| Variables (`RUNS_ON`, while private) | `gh variable list --repo homelabza/skirl-history` | step 2; deleted in step 6 |
| Secrets (expected: none; the workflows read only `GITHUB_TOKEN`) | `gh secret list --repo homelabza/skirl-history` | `gh secret set <name> --repo homelabza/skirl` |
| Actions permissions, allowed actions, SHA pinning | `gh api repos/homelabza/skirl-history/actions/permissions`; `…/actions/permissions/selected-actions` | setting 7 |
| Workflow permissions | `gh api repos/homelabza/skirl-history/actions/permissions/workflow` | setting 8 |
| Fork pull request approval | `gh api repos/homelabza/skirl-history/actions/permissions/fork-pr-contributor-approval` | setting 4 |
| Who may open pull requests | `gh api repos/homelabza/skirl-history --jq '{has_pull_requests, pull_request_creation_policy}'` | setting 5 |
| Rulesets and branch protection | `gh api 'repos/homelabza/skirl-history/rulesets?includes_parents=false' --jq '.[] \| {id, name, target}'`; `gh api repos/homelabza/skirl-history/branches/main/protection` | settings 10 and 11 |
| Immutable releases | `gh api repos/homelabza/skirl-history/immutable-releases` | setting 13 |
| Dependabot alerts and security updates | `gh api repos/homelabza/skirl-history/vulnerability-alerts` (204 on); `gh api repos/homelabza/skirl-history/automated-security-fixes` | setting 14 |
| Secret scanning, push protection | `gh api repos/homelabza/skirl-history --jq .security_and_analysis` | setting 14 |
| Code scanning: `codeql.yml` is the advanced setup, so the default setup stays off | `gh api repos/homelabza/skirl-history/code-scanning/default-setup --jq .state` | `gh api repos/homelabza/skirl/code-scanning/default-setup --jq .state` must say `not-configured` ([code scanning API](https://docs.github.com/en/rest/code-scanning/code-scanning)) |
| Environments (expected: none, on purpose; see below) | `gh api repos/homelabza/skirl-history/environments --jq '.environments[].name'` | none |
| Webhooks, deploy keys, autolinks | `gh api repos/homelabza/skirl-history/hooks`; `…/keys`; `…/autolinks` | the same paths with `-X POST`, if any |
| Collaborators and teams | `gh api repos/homelabza/skirl-history/collaborators --jq '.[].login'`; `…/teams --jq '.[].slug'` | `gh api -X PUT repos/homelabza/skirl/collaborators/<login> -f permission=<role>` |
| Runner group access, while private | `gh api 'orgs/homelabza/actions/runner-groups?per_page=100'` | step 2 |
| GitHub Apps (the Claude app among them) | `gh api orgs/homelabza/installations --jq '.installations[] \| {app_slug, repository_selection}'` | step 1 |
| Packages' Actions access | each package's settings | setting 15 |

## Decisions

The owner decided both on 2026-11-29 ([RC1](../specs/RC1.md), section 6); no check waits for them any more.

- [x] **The security review may be published.** Every finding of `review-2026-11.md` is fixed, released (`1.0.0-test.12` to `1.0.0-test.14`) and deployed on every server the owner runs, so the review, the work orders and the proving tests (`docs/security/review-*.md`, the SEC work orders, `TestSEC1_*`, `web/e2e/sec/`) describe nothing an attacker can still use there. Until this round, the script's check 18 held them back; it now checks the commits' addresses instead.
- [x] **The runners' label and the live host name are not published.** The public repository starts from a fresh history, one commit of a tree that names neither (check 16); the commits that do stay in the archive, which stays private.

## By hand

These have no setting to read:

- **The new repository's Actions history is public.** Step 7 deleted the runs on the self-hosted runners before the switch; every run since is on GitHub's runners, and anyone can read it.
- **The archive keeps running**: its scheduled workflows (CodeQL weekly, `wazuh.yml`) on the runners, and Dependabot's pull requests. Stop its workflows if they are not wanted: `gh api -X PUT repos/homelabza/skirl-history/actions/permissions -F enabled=false`. Archiving it (`gh repo archive homelabza/skirl-history --yes`) makes it read-only; GitHub's page does not say whether that stops workflows ([Archiving repositories](https://docs.github.com/en/repositories/archiving-a-github-repository/archiving-repositories)).
- **The runners themselves** (CI2) stay permanent, shared and privileged for the other repositories that use them. Once this repository is public and `RUNS_ON` is gone, none of its jobs runs on them.
- **Who may write the images.** Besides this repository's workflows, the organisation's owners, and anyone given a role on the package, can push a tag to it. The REST API does not list them: in each package's **Package settings → Manage access**, nobody but the owner. The moving tags (`1.0`, `1`, `latest`) are moved only by `promote.yml`, after the owner publishes a release ([Images and tags](../install.md#images-and-tags)); someone who could write the package could still move them, which is what the attestation check and pinning by digest are for.
- **No GitHub environment guards `promote.yml`, on purpose.** Publishing the draft release by hand is the owner's approval: it is what starts the workflow, and no workflow can do it for him (a release published with `GITHUB_TOKEN` starts nothing). An environment with required reviewers is available only to public repositories on GitHub Free, Pro and Team ([Deployments and environments](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments#required-reviewers)), and one named in a workflow but not configured exists with no protection at all, so the approval does not depend on one.
- After the switch, run `scripts/check-going-public.sh` again: the answers can change with the visibility (private repositories' fork settings stop applying).

## What the review could not see

The review's list "GitHub settings this review cannot see", item by item:

| Item | Here |
|---|---|
| The runner group's public-repository access | Setting 1 (and 2, 3) |
| The fork-PR approval policy | Setting 4 |
| Branch protection and tag rules | Settings 11 and 10 |
| Private vulnerability reporting | Setting 12 |
| Immutable releases | Setting 13 |
| GHCR visibility and who holds `packages: write` | Setting 15; who else may write: by hand. In the workflows, only `release.yml` and `promote.yml` ask for `packages: write` (`TestSEC1_CI6_MovingTagsWaitForTheOwner`) |
| Secret scanning | Setting 14 |
| The allowed-actions policy | Setting 7 |
| Whether `vars` reach fork-PR runs | Out of scope, on purpose. GitHub's documentation says only that secrets other than `GITHUB_TOKEN` are not passed to a fork's runs; about variables it says nothing either way. It does not matter here: the workflows read no variable but `RUNS_ON` and no secret but `GITHUB_TOKEN` (`TestWorkflowsReadOnlyRunsOnAndTheToken`), step 6 deletes `RUNS_ON`, and a fork's pull request names its runners itself anyway, which settings 1 to 3 answer |

## Sources

- GitHub Docs: [Workflows](https://docs.github.com/en/actions/concepts/workflows-and-actions/workflows); [Secure use reference: hardening for self-hosted runners](https://docs.github.com/en/actions/reference/security/secure-use#hardening-for-self-hosted-runners); [Managing access to self-hosted runners](https://docs.github.com/en/actions/how-tos/manage-runners/self-hosted-runners/manage-access); [Disabling or limiting GitHub Actions for your organization](https://docs.github.com/en/organizations/managing-organization-settings/disabling-or-limiting-github-actions-for-your-organization); [Events that trigger workflows: pull_request](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request); [Managing GitHub Actions settings for a repository](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository); [Setting repository visibility](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/managing-repository-settings/setting-repository-visibility); [Renaming a repository](https://docs.github.com/en/repositories/creating-and-managing-repositories/renaming-a-repository); [Archiving repositories](https://docs.github.com/en/repositories/archiving-a-github-repository/archiving-repositories); [Creating rulesets for a repository](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository); [Available rules for rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets); [Configuring private vulnerability reporting](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/configure-vulnerability-reporting/configuring-private-vulnerability-reporting-for-a-repository); [About secret scanning](https://docs.github.com/en/code-security/secret-scanning/introduction/about-secret-scanning); [Enabling push protection](https://docs.github.com/en/code-security/how-tos/secure-your-secrets/prevent-future-leaks/enabling-push-protection-for-your-repository); [Configuring Dependabot security updates](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/secure-your-dependencies/configuring-dependabot-security-updates); [Immutable releases](https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/immutable-releases); [Preventing changes to your releases](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/establish-provenance-and-integrity/preventing-changes-to-your-releases); [Connecting a repository to a package](https://docs.github.com/en/packages/learn-github-packages/connecting-a-repository-to-a-package); [Configuring a package's access control and visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility); [Reviewing and modifying installed GitHub Apps](https://docs.github.com/en/apps/using-github-apps/reviewing-and-modifying-installed-github-apps); [Setting your commit email address](https://docs.github.com/en/account-and-profile/how-tos/email-preferences/setting-your-commit-email-address); [Email addresses reference](https://docs.github.com/en/account-and-profile/reference/email-addresses-reference); [Blocking command line pushes that expose your personal email address](https://docs.github.com/en/account-and-profile/how-tos/email-preferences/blocking-command-line-pushes-that-expose-your-personal-email-address); [Troubleshooting the REST API](https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api) (404 in place of 403 for what the caller may not see).
- GitHub REST API: [self-hosted runner groups](https://docs.github.com/en/rest/actions/self-hosted-runner-groups), [self-hosted runners](https://docs.github.com/en/rest/actions/self-hosted-runners), [Actions permissions](https://docs.github.com/en/rest/actions/permissions), [variables](https://docs.github.com/en/rest/actions/variables), [workflow jobs](https://docs.github.com/en/rest/actions/workflow-jobs), [repositories](https://docs.github.com/en/rest/repos/repos), [rulesets and rules for a branch](https://docs.github.com/en/rest/repos/rules), [branch protection](https://docs.github.com/en/rest/branches/branch-protection), [code scanning](https://docs.github.com/en/rest/code-scanning/code-scanning), [interactions](https://docs.github.com/en/rest/interactions/repos), [packages](https://docs.github.com/en/rest/packages/packages).
- GitHub changelog: [2025-07-31, new Actions APIs](https://github.blog/changelog/2025-07-31-github-actions-new-apis-and-windows-latest-migration-notice/); [2025-08-15, SHA pinning](https://github.blog/changelog/2025-08-15-github-actions-policy-now-supports-blocking-and-sha-pinning-actions/); [2025-10-28, immutable releases](https://github.blog/changelog/2025-10-28-immutable-releases-are-now-generally-available/); [2026-02-13, who may open pull requests](https://github.blog/changelog/2026-02-13-new-repository-settings-for-configuring-pull-request-access/); [2026-05-07, a user as a ruleset's bypass](https://github.blog/changelog/2026-05-07-repository-rulesets-user-bypass-and-branch-renaming).
- [actions/attest-build-provenance](https://github.com/actions/attest-build-provenance): artifact attestations in private repositories need GitHub Enterprise Cloud.
