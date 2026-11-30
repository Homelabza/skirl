// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// Topics of the auth tests. On ntfy the access list (made by
// ntfy-auth-fixtures.sh) gives them meaning; on Skirl, provision creates
// them with the matching grants and visibilities.
const (
	topicPrivate     = "auth-private"      // the admin only
	topicMemberRW    = "auth-member-rw"    // member: read and publish
	topicMemberRO    = "auth-member-ro"    // member: read
	topicMemberWO    = "auth-member-wo"    // member: publish
	topicPublicRead  = "auth-public-read"  // anyone may read
	topicPublicWrite = "auth-public-write" // anyone may publish
	topicPublic      = "auth-public"       // anyone may do both
)

// fixtures are the accounts the auth tests use. Never print them.
type fixtures struct {
	adminUser, adminPassword, adminToken    string
	memberUser, memberPassword, memberToken string
	expiredToken, revokedToken              string
	scopedToken                             string // Skirl only
}

func fixturesFromEnv() fixtures {
	return fixtures{
		adminUser: os.Getenv("SKIRL_COMPAT_ADMIN_USER"), adminPassword: os.Getenv("SKIRL_COMPAT_ADMIN_PASSWORD"),
		adminToken: os.Getenv("SKIRL_COMPAT_ADMIN_TOKEN"), memberUser: os.Getenv("SKIRL_COMPAT_MEMBER_USER"),
		memberPassword: os.Getenv("SKIRL_COMPAT_MEMBER_PASSWORD"), memberToken: os.Getenv("SKIRL_COMPAT_MEMBER_TOKEN"),
		expiredToken: os.Getenv("SKIRL_COMPAT_EXPIRED_TOKEN"), revokedToken: os.Getenv("SKIRL_COMPAT_REVOKED_TOKEN"),
		scopedToken: os.Getenv("SKIRL_COMPAT_SCOPED_TOKEN"),
	}
}

func (f fixtures) complete() bool {
	return f.adminUser != "" && f.adminPassword != "" && f.adminToken != "" && f.memberUser != "" &&
		f.memberPassword != "" && f.memberToken != "" && f.expiredToken != "" && f.revokedToken != ""
}

// needAuth skips a test when the target has no auth fixtures (the open ntfy
// of the M1 golden run).
func needAuth(t *testing.T) {
	t.Helper()
	if !fx.complete() {
		t.Skip("no auth fixtures: run against an auth-enabled server (see the package comment)")
	}
}

func randomSecret() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// provision creates the fixtures in a Skirl data dir, the way
// ntfy-auth-fixtures.sh does on ntfy. noLoginLimit turns the failed-login
// limit off, which --no-rate-limit leaves on.
func provision(dir string, noLoginLimit bool) (fixtures, error) {
	ctx := context.Background()
	st, ws, err := server.OpenDataDir(ctx, dir, "compat", slog.New(slog.DiscardHandler))
	if err != nil {
		return fixtures{}, err
	}
	defer st.Close()
	if noLoginLimit {
		if err := st.SetSetting(ctx, ws.ID, ratelimit.KeyFailedLogins, "0"); err != nil {
			return fixtures{}, err
		}
	}
	// As the golden ntfy runs with NTFY_ATTACHMENT_FILE_SIZE_LIMIT=1M.
	if err := st.SetSetting(ctx, ws.ID, settings.KeyFileSizeLimit, strconv.Itoa(attachmentLimit)); err != nil {
		return fixtures{}, err
	}
	// The three-part custom template the golden ntfy reads from its
	// template directory (testdata/templates, mounted by the Makefile).
	if err := storeTemplates(ctx, st, ws.ID); err != nil {
		return fixtures{}, err
	}
	svc := auth.NewService(auth.Config{Store: st, WorkspaceID: ws.ID})
	f := fixtures{adminUser: "compat-admin", adminPassword: randomSecret(), memberUser: "compat-member", memberPassword: randomSecret()}
	admin, err := svc.CreateFirstAdmin(ctx, auth.NewUser{Username: f.adminUser, Password: f.adminPassword})
	if err != nil {
		return fixtures{}, err
	}
	// An ntfy user cannot create topics: access comes only from the ACL.
	member, err := svc.CreateUser(ctx, auth.NewUser{Username: f.memberUser, Password: f.memberPassword, NoTopicCreation: true})
	if err != nil {
		return fixtures{}, err
	}
	adminID := auth.Identity{User: &admin}
	grants := map[string]store.Grant{
		topicMemberRW: {CanRead: true, CanPublish: true}, topicMemberRO: {CanRead: true}, topicMemberWO: {CanPublish: true},
	}
	visibility := map[string]string{
		topicPublicRead: store.VisibilityPublicRead, topicPublicWrite: store.VisibilityPublicWrite, topicPublic: store.VisibilityPublic,
	}
	for _, name := range []string{topicPrivate, topicMemberRW, topicMemberRO, topicMemberWO, topicPublicRead, topicPublicWrite, topicPublic} {
		t, err := svc.CreateTopic(ctx, adminID, name)
		if err != nil {
			return fixtures{}, err
		}
		if g, ok := grants[name]; ok {
			if err := st.SetGrant(ctx, t.ID, member.ID, g); err != nil {
				return fixtures{}, err
			}
		}
		if v, ok := visibility[name]; ok {
			if _, err := st.UpdateTopic(ctx, ws.ID, t.ID, store.TopicChange{Visibility: &v}); err != nil {
				return fixtures{}, err
			}
		}
	}
	token := func(s *auth.Service, nt auth.NewToken) string {
		if err != nil {
			return ""
		}
		var tok string
		tok, _, err = s.CreateToken(ctx, nt)
		return tok
	}
	f.adminToken = token(svc, auth.NewToken{UserID: admin.ID, Name: "admin", Read: true, Publish: true})
	f.memberToken = token(svc, auth.NewToken{UserID: member.ID, Name: "member", Read: true, Publish: true})
	f.scopedToken = token(svc, auth.NewToken{UserID: admin.ID, Name: "scoped", Topic: topicPrivate, Publish: true})
	past := auth.NewService(auth.Config{Store: st, WorkspaceID: ws.ID, Now: func() time.Time { return time.Now().Add(-2 * time.Hour) }})
	f.expiredToken = token(past, auth.NewToken{UserID: member.ID, Name: "expired", Read: true, Publish: true, ExpiresIn: time.Hour})
	var revoked store.Token
	if err == nil {
		f.revokedToken, revoked, err = svc.CreateToken(ctx, auth.NewToken{UserID: member.ID, Name: "revoked", Read: true, Publish: true})
	}
	if err == nil {
		err = st.RevokeToken(ctx, ws.ID, revoked.ID, time.Now().Unix())
	}
	return f, err
}

// startSkirl serves a Skirl data dir on 127.0.0.1:0.
func startSkirl(dir string, noRateLimit bool) (url string, stop func() error, err error) {
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>skirl</title>")}}
	cfg := server.Config{DataDir: dir, Mode: server.ModeSelfHosted, NoRateLimit: noRateLimit}
	srv, err := server.New(cfg, web, slog.New(slog.DiscardHandler))
	if err != nil {
		return "", nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = srv.Close()
		return "", nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()
	return "http://" + ln.Addr().String(), func() error {
		cancel()
		err := <-served
		if cerr := srv.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	}, nil
}

// storeTemplates stores testdata/templates/*.yml as custom templates.
func storeTemplates(ctx context.Context, st store.Store, ws int64) error {
	files, err := filepath.Glob("testdata/templates/*.yml")
	if err != nil {
		return err
	}
	for _, p := range files {
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f, err := tmpl.ParseFile(string(src))
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		t := store.Template{Name: strings.TrimSuffix(filepath.Base(p), ".yml"), Title: f.Title, Message: f.Message, Priority: f.Priority,
			Actions: "[]", Events: "[]"}
		if _, err := st.PutTemplate(ctx, ws, t, 0, 1); err != nil {
			return err
		}
	}
	return nil
}
