# Skirl — SEC4 build spec (GitHub's code scanning alerts)

CodeQL has run on every push since the repository went public, and nobody has read what it filed. On 2026-12-01 the Security tab held 23 open code scanning alerts (18 high, 5 medium) and no open Dependabot alerts. This work order goes through every one, fixes what is real, dismisses what is not with a written reason, and makes an unread alert impossible from now on. (Secret scanning alerts are handled by the owner directly; section 4 removes what raised them.)

For one Claude Code session. Read `docs/SPEC.md`, `docs/security/review-2026-11.md`, `docs/security/claims.md`, `.github/workflows/codeql.yml` and this file. Branch `sec4-code-scanning`, one PR, started from `main` after the RC4 pull request has merged. It does not merge, tag or publish.

## Ground rules
Research before code. For each alert, read the alert itself with its data-flow path (`gh api repos/Homelabza/skirl/code-scanning/alerts/<n>` and `.../instances`), not only the line. An alert is closed in one of three ways and no other: **fixed** in code with a test that fails before; **dismissed as a false positive** with the reason why the flagged thing cannot happen, naming the guard and the test that holds the guard; **dismissed as used in tests** for code that never ships. No alert is dismissed because it is inconvenient. No `// codeql` or `lgtm` suppression comments. Dismissals are made with `gh api -X PATCH … -f state=dismissed -f dismissed_reason=… -f dismissed_comment=…` only after the owner has read the table in the PR and said yes; the PR lists the exact commands.

---

## 1. The alerts, with a first reading to confirm or overturn
The first reading below was made from the code alone, without the alerts' data-flow paths. Treat each as a hypothesis.

| Alert | Where | First reading |
|---|---|---|
| go/clear-text-logging (high) | `internal/api/errors.go:236`, `:238` | The request's path goes through `logPath`, which hides secret-bearing paths. The open question is `err`: can an error carry a password, a token, a setup token or a message body into the log? Follow the flow CodeQL shows. If any error text can hold a secret, that is real and is fixed at the place the error is made. |
| go/clear-text-logging (high) | `internal/settings/hsts.go:157` | Logs the host name and who changed the setting. Probably a false positive from a name; confirm what CodeQL takes for the secret. |
| go/incorrect-integer-conversion (high) | `internal/tmpl/funcs/numeric.go:81` | **Probably real on 32-bit.** `toInt` turns an int64 into an int; on linux/arm/v7, which Skirl ships, a large value wraps. It feeds slice indices in `funcs/list.go`. Clamp instead of wrapping, test with GOARCH=arm (or a build-tagged test of the clamp), and check every other int64→int in `internal/tmpl` and in the code that parses sizes, counts and durations from requests. |
| go/path-injection (high) | `internal/attach/attach.go:349` | `ValidID` requires the exact length and the id alphabet before the path is built. Confirm the alphabet cannot contain a separator or a dot, and that a test holds that. Probably a false positive. |
| go/regex/missing-regexp-anchor (high) | `scripts/release/installdocs.go:81` | A search pattern in a release script, not a host check. Probably a false positive; say what it would take to be otherwise. |
| go/cookie-secure-not-set (medium) | `internal/api/native.go:324`, `:331` | Intended and already reviewed: the plain cookie exists only for plain HTTP, beside the `__Host-` one, and the HTTPS-only setting removes it. Dismiss as "won't fix" citing the section of `docs/security/claims.md` that states it; if no section states it, write it. |
| js/incomplete-multi-character-sanitization (high) | `web/src/help/HelpMarkdown.tsx:235`, `web/src/help/search.ts:56` | Strips HTML comments from Skirl's own Help files, which are built into the app; not a defence against anyone's input. Confirm no text a sender or a member can write ever reaches either function. Then either dismiss, or make the stripping a loop so the question never comes back. |
| the same rule, and js/incomplete-sanitization (high) | nine test files under `web/src` and `web/tools` | Test code. |
| js/server-side-unvalidated-url-redirection, js/shell-command-injection-from-environment (medium) | `web/e2e/reader.spec.ts:128`, `web/e2e/webhooks.spec.ts:354`, `web/tools/wazuhScript.test.ts:209` | Test code. Read the two shell ones anyway: they run in CI, and what they pass to a shell must not come from anything a pull request can set. |

## 2. Test code
Decide once, and say why: either CodeQL stops analysing test files (a `paths-ignore` in a CodeQL config for `**/*.test.ts`, `**/*.test.tsx`, `web/e2e/**`, `web/tools/**`, `*_test.go`), or it keeps analysing them and each is dismissed as used in tests. Weigh that CI's own scripts are an attack surface in a public repository (a test that shells out with a value a fork's pull request controls is a real fault), so anything that runs with secrets or write permissions stays analysed.

## 3. So an alert is never unread again
1. CI fails a pull request that adds a code scanning alert of severity high or above (research the supported way: the CodeQL action's own setting, a ruleset's code scanning rule on `main`, or a check that reads the alerts for the pull request's ref). Say which you chose and prove it with a throwaway branch that adds an obvious fault; do not merge that branch.
2. `scripts/check-going-public.sh` gains three lines: no open code scanning alerts, no open secret scanning alerts, no open Dependabot alerts. Where the signed-in account cannot read one, it says "cannot check" with the scope needed, as it does now.
3. `docs/testing/release-1.0.0.md` (written in the RC4 round) gains the step: those three counts are zero on the day.
4. `SECURITY.md` or `docs/security/claims.md` says in one sentence what is scanned, by what, and when.

## 4. Test values that look like a provider's secret
Two secret scanning alerts ("Stripe API Key") were raised by made-up test values in `internal/store/capture_expiry_test.go:31` (two values starting `sk_live_`, the old and the young capture's secret; the values are not repeated here, so that this page does not raise the same alert); a third of the same shape is in `internal/store/data_remnants_test.go:107`. Replace every test value that has the prefix of a real provider's secret (`sk_live_`, `sk_test_`, `ghp_`, `AKIA`, `xoxb-` and the like) with one that cannot be mistaken for any provider's, and add a test that fails when a file in the repository contains such a prefix outside a short allow list with a reason per entry. The owner has resolved alerts 1 and 2 as used in tests.

## 5. The version
If section 1 changes anything that ships (the 32-bit clamp will), `VERSION` goes up by one candidate with a changelog entry, and `published.json` lists the candidate before it if that has been published. If nothing that ships changes, no bump.

## 6. Added by the owner
1. `scripts/release/published.json`: add 1.0.0-rc.4 (published).
2. `promote.yml` moves the main image's tags before it has checked the companion's attestation. Check both images' attestations first, then move the tags of both, so a failed check moves nothing. Extend the promote tests so the order is held.

## Report
One table: alert number, rule, place, verdict (fixed / false positive / test code / intended), the proof, and for dismissals the exact command waiting for the owner's yes. Then sections 2 and 3: what was chosen and why. Then section 4: every value replaced, where, and the allow list with its reasons.
