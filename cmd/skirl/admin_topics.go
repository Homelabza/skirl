// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/durations"
	"github.com/homelabza/skirl/internal/store"
)

func tokenCreate(a *adminCmd, f adminFlags) error {
	if err := a.want(1, "<username>"); err != nil {
		return err
	}
	if f.name == "" {
		return usageErr("--name is required")
	}
	if !f.read && !f.publish {
		return usageErr("give --read, --publish or both")
	}
	u, err := a.user(a.args[0])
	if err != nil {
		return err
	}
	var expires time.Duration
	if f.expires != "" {
		if expires, err = auth.ParseExpiry(f.expires); err != nil {
			return err
		}
	}
	if f.topic != "" {
		if _, err := a.topic(f.topic); err != nil {
			return err
		}
	}
	secret, _, err := a.svc.CreateToken(a.ctx, auth.NewToken{
		UserID: u.ID, Name: f.name, Topic: f.topic, Read: f.read, Publish: f.publish, ExpiresIn: expires,
		MadeBy: store.TokenMadeByCommand,
	})
	if err != nil {
		return err
	}
	// The token and nothing else on stdout, so a script can capture it.
	fmt.Fprintln(a.c.stdout, secret)
	return nil
}

func tokenList(a *adminCmd, _ adminFlags) error {
	if len(a.args) > 1 {
		return usageErr("want at most one <username>")
	}
	var userID int64
	if len(a.args) == 1 {
		u, err := a.user(a.args[0])
		if err != nil {
			return err
		}
		userID = u.ID
	}
	tokens, err := a.st.ListTokens(a.ctx, a.ws, userID)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	w := tabwriter.NewWriter(a.c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tUSER\tNAME\tTOKEN\tTOPIC\tRIGHTS\tEXPIRES\tLAST USED\tSTATUS")
	for _, t := range tokens {
		status := "active"
		switch {
		case t.RevokedAt != 0:
			status = "revoked " + day(t.RevokedAt)
		case t.ExpiresAt != 0 && t.ExpiresAt <= now:
			status = "expired"
		}
		expires := "never"
		if t.ExpiresAt != 0 {
			expires = day(t.ExpiresAt)
		}
		topic := t.ScopeTopic
		if topic == "" {
			topic = "(any)"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, show(t.Username), dash(t.Name), show(auth.DisplayToken(t.DisplayPrefix)),
			show(topic), rights(t.CanRead, t.CanPublish), expires, day(t.LastUsedAt), status)
	}
	return w.Flush()
}

func rights(read, publish bool) string {
	switch {
	case read && publish:
		return "read, publish"
	case read:
		return "read"
	case publish:
		return "publish"
	}
	return "none"
}

func tokenRevoke(a *adminCmd, _ adminFlags) error {
	if err := a.want(1, "<id>"); err != nil {
		return err
	}
	id, err := strconv.ParseInt(a.args[0], 10, 64)
	if err != nil || id <= 0 {
		return usageErr("token id %q is not a number (see skirl token list)", a.args[0])
	}
	err = a.st.RevokeToken(a.ctx, a.ws, id, time.Now().Unix())
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no token %d", id)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.c.stdout, "token %d revoked\n", id)
	return nil
}

func topicList(a *adminCmd, _ adminFlags) error {
	if err := a.want(0, "no arguments"); err != nil {
		return err
	}
	topics, err := a.st.ListTopics(a.ctx, a.ws)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(a.c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TOPIC\tVISIBILITY\tRETENTION\tCREATED BY\tCREATED")
	for _, t := range topics {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", show(t.Name), show(t.Visibility), retention(t.RetentionDays), dash(t.CreatedByName), day(t.CreatedAt))
	}
	return w.Flush()
}

func topicSet(a *adminCmd, f adminFlags) error {
	if err := a.want(1, "<topic>"); err != nil {
		return err
	}
	var c store.TopicChange
	if f.visibility != "" {
		c.Visibility = &f.visibility
	}
	if f.retentionDays.set { // 0 given is refused below, not taken for "not given"
		c.RetentionDays = &f.retentionDays.v
	}
	if c.Visibility == nil && c.RetentionDays == nil {
		return usageErr("give --visibility, --retention-days or both")
	}
	if err := auth.CheckTopicChange(c); err != nil {
		return err
	}
	t, err := a.topic(a.args[0])
	if err != nil {
		return err
	}
	if t, err = a.st.UpdateTopic(a.ctx, a.ws, t.ID, c); err != nil {
		return err
	}
	fmt.Fprintf(a.c.stdout, "topic %s: visibility %s, retention %s\n", show(t.Name), show(t.Visibility), retention(t.RetentionDays))
	return nil
}

// retention is a topic's days as people write them: "30 days", "1 day".
func retention(days int) string { return durations.Format(time.Duration(days) * 24 * time.Hour) }

func topicGrant(a *adminCmd, f adminFlags) error {
	if err := a.want(2, "<topic> <username>"); err != nil {
		return err
	}
	if !f.read && !f.publish {
		return usageErr("give --read, --publish or both")
	}
	t, err := a.topic(a.args[0])
	if err != nil {
		return err
	}
	u, err := a.user(a.args[1])
	if err != nil {
		return err
	}
	if err := a.st.SetGrant(a.ctx, t.ID, u.ID, store.Grant{CanRead: f.read, CanPublish: f.publish}); err != nil {
		return err
	}
	fmt.Fprintf(a.c.stdout, "%s may now %s on %s\n", show(u.Username), strings.ReplaceAll(rights(f.read, f.publish), ", ", " and "), show(t.Name))
	return nil
}

func topicRevoke(a *adminCmd, _ adminFlags) error {
	if err := a.want(2, "<topic> <username>"); err != nil {
		return err
	}
	t, err := a.topic(a.args[0])
	if err != nil {
		return err
	}
	u, err := a.user(a.args[1])
	if err != nil {
		return err
	}
	// Taking access from the person who made and runs the topic takes the
	// topic from them too (SEC3, AUTHZ5): from then on only admins run it,
	// and what capture caught is forgotten. A running server may go on
	// listening until its 15 minutes end; only admins can read that.
	takeOver := t.RunBy != 0 && t.RunBy == u.ID && !t.RunByAdmin
	if takeOver {
		if err := a.st.TakeTopic(a.ctx, t.ID, 0, time.Now().Unix()); err != nil {
			return err
		}
		if err := a.st.ForgetCapture(a.ctx, t.ID); err != nil {
			return err
		}
	}
	err = a.st.DeleteGrant(a.ctx, t.ID, u.ID)
	if errors.Is(err, store.ErrNotFound) && !takeOver {
		return fmt.Errorf("%s has no access entry on %s", show(u.Username), show(t.Name))
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if takeOver {
		fmt.Fprintf(a.c.stdout, "%s no longer has access to %s, and no longer runs it\n", show(u.Username), show(t.Name))
		return nil
	}
	fmt.Fprintf(a.c.stdout, "%s no longer has access to %s\n", show(u.Username), show(t.Name))
	return nil
}
