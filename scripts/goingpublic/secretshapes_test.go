// SPDX-License-Identifier: AGPL-3.0-only

// SEC4, section 4: no file of the tree holds a value shaped like a
// provider's secret. GitHub's secret scanning raised "Stripe API Key"
// alerts on made-up test values that began as a Stripe key begins; a
// made-up value never takes a real provider's prefix, so an alert is about
// a real secret or about nothing.

package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A secretShape is one provider's secret as secret scanning finds it: the
// prefix, then the characters of a value. A sentence that only names a
// prefix (a key "starting `sk_live_`") is not one. Each shape is looser
// than the provider's own (fewer characters, any length above that), so a
// made-up value too short to be real is found too. From GitHub's supported
// secret scanning patterns (those with push protection) and gitleaks'
// default rules.
//
// A match counts where it starts a word: the byte before it is not a
// letter, a digit or an underscore. The patterns leave that to the test
// rather than starting with \b, which would make Go's regexp read every
// byte of the tree slowly instead of jumping from prefix to prefix. The
// few that start with no fixed text are read only in a file that holds the
// text every match of theirs does (gate), when there is one.
type secretShape struct {
	provider, what string
	re             *regexp.Regexp
	gate           string
	// A value of the shape, in two parts so that this file holds none.
	head, tail string
}

func shape(provider, what, re, head, tail string) secretShape {
	return secretShape{provider, what, regexp.MustCompile(re), "", head, tail}
}

func gated(gate string, s secretShape) secretShape { s.gate = gate; return s }

// rep is n characters of a made-up value's alphabet.
func rep(chars string, n int) string { return strings.Repeat(chars, n/len(chars)+1)[:n] }

const (
	alnumChars = "aB3dE6gH9k"
	hexChars   = "0a1b2c3d4e5f"
	upperChars = "Q7RT2WZ5"
)

var secretShapes = []secretShape{
	shape("Stripe", "secret API keys, live and test", `sk_(?:live|test|prod)_[0-9A-Za-z]{8,}`, "sk_li", "ve_"+rep(alnumChars, 24)),
	shape("Stripe", "restricted API keys, live and test", `rk_(?:live|test|prod)_[0-9A-Za-z]{8,}`, "rk_te", "st_"+rep(alnumChars, 24)),
	shape("Stripe", "webhook signing secret", `whsec_[0-9A-Za-z+/=]{16,}`, "whs", "ec_"+rep(alnumChars, 32)),
	shape("GitHub", "personal access, OAuth, user, installation and refresh tokens", `gh[oprsu]_[0-9A-Za-z]{8,}`, "gh", "p_"+rep(alnumChars, 36)),
	shape("GitHub", "fine-grained personal access token", `github_pat_[0-9A-Za-z_]{8,}`, "github", "_pat_"+rep(alnumChars, 82)),
	shape("AWS", "access key IDs, long-lived and temporary", `A(?:KIA|SIA|BIA|CCA|3T[A-Z0-9])[A-Z0-9]{12,}`, "AK", "IA"+rep(upperChars, 16)),
	shape("Slack", "bot, user, workspace and configuration tokens", `xox[abeoprs]-[0-9A-Za-z-]{8,}`, "xo", "xb-1234567890-1234567890-"+rep(alnumChars, 24)),
	shape("Slack", "app-level token", `xapp-[0-9A-Za-z-]{8,}`, "xa", "pp-1-A0123456789-0123456789-"+rep(hexChars, 64)),
	shape("Slack", "incoming and workflow webhook URLs", `hooks\.slack\.com/(?:services|workflows|triggers)/[0-9A-Za-z_/+-]{8,}`, "hooks.sla", "ck.com/services/T0000000000/B0000000000/"+rep(alnumChars, 24)),
	shape("Google", "API key", `AIza[0-9A-Za-z_-]{16,}`, "AI", "za"+rep(alnumChars, 35)),
	shape("Google", "OAuth client secret", `GOCSPX-[0-9A-Za-z_-]{8,}`, "GOC", "SPX-"+rep(alnumChars, 28)),
	shape("Google", "OAuth access token", `ya29\.[0-9A-Za-z_-]{16,}`, "ya", "29."+rep(alnumChars, 64)),
	shape("OpenAI", "project, service account and admin keys", `sk-(?:proj|svcacct|admin)-[0-9A-Za-z_-]{8,}`, "sk-", "proj-"+rep(alnumChars, 48)),
	shape("OpenAI, DeepSeek and others", "sk- and a long value (OpenAI's older keys)", `sk-[0-9A-Za-z]{20,}`, "sk", "-"+rep(alnumChars, 48)),
	shape("Anthropic", "API, admin and session keys", `sk-ant-[0-9A-Za-z_-]{8,}`, "sk-", "ant-api03-"+rep(alnumChars, 93)+"AA"),
	shape("OpenRouter", "API key", `sk-or-v1-[0-9a-f]{8,}`, "sk-or", "-v1-"+rep(hexChars, 64)),
	shape("GitLab", "personal, deploy, runner, CI job, feed, mail, agent, OAuth, SCIM and feature flag tokens", `gl(?:pat|dt|ptt|rt|cbt|ft|imt|agent|oas|soat|ffct)-[0-9A-Za-z_-]{8,}`, "gl", "pat-"+rep(alnumChars, 20)),
	shape("npm", "access token", `npm_[0-9A-Za-z]{16,}`, "np", "m_"+rep(alnumChars, 36)),
	shape("PyPI", "API token", `pypi-AgE[0-9A-Za-z_-]{8,}`, "pypi-", "AgEIcHlwaS5vcmc"+rep(alnumChars, 60)),
	shape("RubyGems", "API key", `rubygems_[0-9a-f]{16,}`, "rubygems", "_"+rep(hexChars, 48)),
	shape("Docker", "personal and organisation access tokens", `dckr_(?:pat|oat)_[0-9A-Za-z_-]{8,}`, "dckr", "_pat_"+rep(alnumChars, 27)),
	shape("SendGrid", "API key", `SG\.[0-9A-Za-z_-]{16,}`, "SG", "."+rep(alnumChars, 22)+"."+rep(alnumChars, 43)),
	shape("Mailgun", "API key", `key-[0-9a-f]{32}\b`, "ke", "y-"+rep(hexChars, 32)),
	shape("Twilio", "account SID", `AC[0-9a-f]{32}\b`, "A", "C"+rep(hexChars, 32)),
	shape("Twilio", "API key SID", `SK[0-9a-f]{32}\b`, "S", "K"+rep(hexChars, 32)),
	shape("Discord", "bot token", `[MNO][0-9A-Za-z_-]{23,27}\.[0-9A-Za-z_-]{6}\.[0-9A-Za-z_-]{27,40}\b`, "M", rep(alnumChars, 23)+"."+rep(alnumChars, 6)+"."+rep(alnumChars, 27)),
	gated(":A", shape("Telegram", "bot token", `[0-9]{5,16}:A[0-9A-Za-z_-]{30,}`, "123456789", ":AA"+rep(alnumChars, 33))),
	shape("Hugging Face", "user access token", `hf_[0-9A-Za-z]{20,}`, "h", "f_"+rep(alnumChars, 34)),
	shape("Hugging Face", "organisation API token", `api_org_[0-9A-Za-z]{20,}`, "api_o", "rg_"+rep(alnumChars, 34)),
	shape("DigitalOcean", "personal, OAuth and refresh tokens", `do[opr]_v1_[0-9a-f]{16,}`, "dop", "_v1_"+rep(hexChars, 64)),
	shape("Shopify", "access, custom and private app tokens, shared secret", `shp(?:at|ca|pa|ss)_[0-9a-fA-F]{16,}`, "shp", "at_"+rep(hexChars, 32)),
	shape("HashiCorp", "Vault service and batch tokens", `hv[bs]\.[0-9A-Za-z_-]{20,}`, "hv", "s."+rep(alnumChars, 90)),
	gated(".atlasv1.", shape("HashiCorp", "Terraform Cloud API token", `[0-9A-Za-z]{14}\.atlasv1\.[0-9A-Za-z_=-]{20,}`, rep(alnumChars, 14)+".atlas", "v1."+rep(alnumChars, 67))),
	shape("Grafana", "service account and Cloud tokens", `gl(?:sa|c)_[0-9A-Za-z+/=_]{16,}`, "gl", "sa_"+rep(alnumChars, 32)+"_"+rep(hexChars, 8)),
	shape("Atlassian", "API token", `ATATT3[0-9A-Za-z_=-]{16,}`, "ATAT", "T3"+rep(alnumChars, 186)),
	shape("Doppler", "personal, service, CLI, SCIM and audit tokens", `dp\.(?:pt|st|ct|sa|scim|audit)\.[0-9A-Za-z]{16,}`, "dp", ".pt."+rep(alnumChars, 43)),
	shape("Linear", "API key", `lin_api_[0-9A-Za-z]{16,}`, "lin", "_api_"+rep(alnumChars, 40)),
	shape("Sentry", "user and organisation tokens", `sntry[su]_[0-9A-Za-z+/=_]{16,}`, "sntr", "yu_"+rep(hexChars, 64)),
	shape("Postman", "API key", `PMAK-[0-9A-Fa-f]{16,}`, "PM", "AK-"+rep(hexChars, 24)+"-"+rep(hexChars, 34)),
	shape("Heroku", "API key", `HRKU-[0-9A-Za-z_-]{16,}`, "HR", "KU-AA"+rep(alnumChars, 58)),
	shape("1Password", "service account token", `ops_eyJ[0-9A-Za-z+/=]{16,}`, "ops", "_eyJ"+rep(alnumChars, 250)),
	shape("Groq", "API key", `gsk_[0-9A-Za-z]{20,}`, "gs", "k_"+rep(alnumChars, 52)),
	shape("xAI", "API key", `xai-[0-9A-Za-z]{20,}`, "xa", "i-"+rep(alnumChars, 80)),
	shape("Perplexity", "API key", `pplx-[0-9A-Za-z]{20,}`, "pp", "lx-"+rep(alnumChars, 48)),
	shape("Replicate", "API token", `r8_[0-9A-Za-z]{20,}`, "r", "8_"+rep(alnumChars, 37)),
	shape("Square", "access token and application secret", `sq0(?:atp|csp)-[0-9A-Za-z_-]{16,}`, "sq0", "atp-"+rep(alnumChars, 22)),
	shape("Databricks", "access token", `dapi[0-9a-f]{32}\b`, "da", "pi"+rep(hexChars, 32)),
	shape("Notion", "API token", `ntn_[0-9]{11}[0-9A-Za-z]{20,}`, "nt", "n_12345678901"+rep(alnumChars, 35)),
	shape("Supabase", "personal access token and secret key", `sb(?:p_[0-9a-f]{20,}|_secret_[0-9A-Za-z_-]{16,})`, "sb", "p_"+rep(hexChars, 40)),
	shape("New Relic", "user API key", `NRAK-[0-9A-Z]{20,}`, "NR", "AK-"+rep(upperChars, 27)),
	shape("Mapbox", "secret access token", `sk\.eyJ[0-9A-Za-z_-]{20,}`, "sk", ".eyJ"+rep(alnumChars, 60)),
	shape("Any", "a private key block (SSH, TLS, PGP) with its key", `-----BEGIN[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----(?:\\[nr]|\s)+[0-9A-Za-z+/=]{16,}`, "-----BEGIN RSA PRIV", "ATE KEY-----\n"+rep(alnumChars, 64)),
}

// secretShapesAllowed is every tracked file that may hold one of the
// shapes, with the reason. Nothing needs it today: a made-up value takes no
// provider's prefix (Skirl's own tokens, skl_ and ntfy's tk_, are no
// provider's). An entry that no longer holds a match fails the test, so the
// list stays as short as it is needed.
var secretShapesAllowed = map[string]string{}

// secretShapesIn reports each shape found in data, as "provider (what):
// line n: value".
func secretShapesIn(data []byte) []string {
	var found []string
	for _, s := range secretShapes {
		if s.gate != "" && !bytes.Contains(data, []byte(s.gate)) {
			continue
		}
		for _, loc := range s.re.FindAllIndex(data, -1) {
			if loc[0] > 0 && isWordByte(data[loc[0]-1]) {
				continue // inside a longer word: not this prefix
			}
			v := string(data[loc[0]:loc[1]])
			if len(v) > 40 {
				v = v[:40] + "…"
			}
			found = append(found, fmt.Sprintf("%s (%s): line %d: %q", s.provider, s.what, bytes.Count(data[:loc[0]], []byte("\n"))+1, v))
		}
	}
	return found
}

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// Each shape finds a value of its provider's, and the four made-up values
// that raised (or would raise) the alerts; it finds no sentence that names
// a prefix, and no value of Skirl's own.
func TestSEC4_TheSecretShapes(t *testing.T) {
	for _, s := range secretShapes {
		v := s.head + s.tail
		if found := secretShapesIn([]byte(`{"key":"` + v + `"}`)); len(found) == 0 {
			t.Errorf("%s (%s) does not find %q", s.provider, s.what, v)
		}
		if found := secretShapesIn([]byte(`{"key":"x` + v + `"}`)); len(found) > 0 {
			t.Errorf("%s (%s) finds its value inside a longer word: %v", s.provider, s.what, found)
		}
		if s.re.MatchString(s.head) {
			t.Errorf("%s (%s): this file holds %q, which it finds", s.provider, s.what, s.head)
		}
	}
	// The values SEC4 replaced: internal/store/capture_expiry_test.go (two),
	// internal/store/data_remnants_test.go and internal/api/authz_findings_test.go.
	for _, v := range []string{"sk" + "_live_dayoldcapturedsecret0001", "sk" + "_live_youngcapturedsecret00002", "sk" + "_live_capturedwebhooksecret91", "gh" + "p_secretFromTheCI"} {
		if found := secretShapesIn([]byte(`const secret = "` + v + `"`)); len(found) != 1 {
			t.Errorf("%q: %v", v, found)
		}
	}
	for _, prose := range []string{
		"two values starting `sk_live_`, the old and the young capture's secret",
		"Replace every test value that has the prefix of a real provider's secret (`sk_live_`, `sk_test_`, `ghp_`, `AKIA`, `xoxb-` and the like)",
		"GitHub ghp_/gho_/ghu_/ghs_/ghr_/github_pat_, AWS AKIA/ASIA, Slack xoxb-/xoxp-/xapp- and Anthropic sk-ant-",
		"-----BEGIN PRIVATE KEY-----",
		"made-up-secret-from-the-ci", "skl_" + rep(alnumChars, 43), "tk_" + rep(alnumChars, 29),
		"skirl_session=abc", "npm_config_cache=/tmp/npm", "slovakia",
	} {
		if found := secretShapesIn([]byte(prose)); len(found) > 0 {
			t.Errorf("%q: %v", prose, found)
		}
	}
}

// SEC4: no tracked file, binary files (test databases, images) included,
// holds a value shaped like a provider's secret, but those allowed with a
// reason.
func TestSEC4_NoValueShapedLikeAProvidersSecret(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	top, code := Git("rev-parse", "--show-toplevel")
	if code != 0 {
		t.Fatalf("git rev-parse: %d", code)
	}
	top = strings.TrimSpace(top)
	list, code := GitIn(top, "ls-files", "-z")
	if code != 0 {
		t.Fatalf("git ls-files: %d", code)
	}
	var files int
	matched := map[string]bool{}
	for _, name := range strings.Split(strings.TrimSuffix(list, "\x00"), "\x00") {
		p := filepath.Join(top, filepath.FromSlash(name))
		if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
			continue // deleted in this working tree, or a link
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files++
		found := secretShapesIn(data)
		if len(found) == 0 {
			continue
		}
		matched[name] = true
		if _, ok := secretShapesAllowed[name]; !ok {
			t.Errorf("%s holds a value shaped like a provider's secret; make it one that no provider's could be (made-up-…):\n\t%s", name, strings.Join(found, "\n\t"))
		}
	}
	if files < 1000 {
		t.Errorf("read %d tracked files; the tree has more", files)
	}
	for _, name := range slices.Sorted(maps.Keys(secretShapesAllowed)) {
		if !matched[name] {
			t.Errorf("secretShapesAllowed: %s holds no such value any more; remove it from the list", name)
		}
	}
}
