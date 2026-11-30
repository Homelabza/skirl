// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// skirl template list|show|set|delete (docs/specs/M6c.md, section 3): the
// workspace's custom templates and the built-ins, so templates can live in
// a repository and be set from files.

func templateList(a *adminCmd, _ adminFlags) error {
	if err := a.want(0, "no arguments"); err != nil {
		return err
	}
	custom, err := a.st.Templates(a.ctx, a.ws)
	if err != nil {
		return err
	}
	byName := map[string]store.Template{}
	for _, t := range custom {
		byName[t.Name] = t
	}
	w := tabwriter.NewWriter(a.c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tKIND\tUPDATED\tBY")
	for _, n := range tmpl.BuiltinNames() {
		kind := "built in"
		if _, ok := byName[n]; ok {
			kind = "built in, replaced by a custom one"
		}
		fmt.Fprintf(w, "%s\t%s\t-\t-\n", n, kind)
	}
	for _, t := range custom {
		kind := "custom"
		if _, _, ok := tmpl.Builtin(t.Name); ok {
			kind = "custom, replaces the built-in"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", show(t.Name), kind, day(t.UpdatedAt), dash(t.UpdatedBy))
	}
	return w.Flush()
}

func templateShow(a *adminCmd, _ adminFlags) error {
	if err := a.want(1, "<name>"); err != nil {
		return err
	}
	st, err := a.st.TemplateByName(a.ctx, a.ws, a.args[0])
	switch {
	case err == nil:
		f, err := templateFromStore(st)
		if err != nil {
			return err
		}
		fmt.Fprint(a.c.stdout, tmpl.FormatFile(f))
		return nil
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	if _, src, ok := tmpl.Builtin(a.args[0]); ok {
		fmt.Fprint(a.c.stdout, src)
		return nil
	}
	return fmt.Errorf("no template %q (see skirl template list)", a.args[0])
}

func templateSet(a *adminCmd, f adminFlags) error {
	if err := a.want(1, "<name>"); err != nil {
		return err
	}
	name := a.args[0]
	if err := tmpl.ValidName(name); err != nil {
		return usageErr("%v", err)
	}
	var file *tmpl.File
	if f.file != "" {
		if f.title != "" || f.message != "" || f.priority != "" {
			return usageErr("give --file, or the parts (--title, --message, --priority), not both")
		}
		src, err := os.ReadFile(f.file)
		if err != nil {
			return err
		}
		if file, err = tmpl.ParseFile(string(src)); err != nil {
			return fmt.Errorf("%s: %w", f.file, err)
		}
	} else {
		file = &tmpl.File{}
		for _, p := range []struct {
			path string
			dst  **string
		}{{f.title, &file.Title}, {f.message, &file.Message}, {f.priority, &file.Priority}} {
			if p.path == "" {
				continue
			}
			b, err := os.ReadFile(p.path)
			if err != nil {
				return err
			}
			s := string(b)
			*p.dst = &s
		}
		if file.Title == nil && file.Message == nil && file.Priority == nil {
			return usageErr("give --file, or at least one of --title, --message, --priority (each a file)")
		}
	}
	if part, err := server.TemplateEngine().CheckFile(file); err != nil {
		if part != "" {
			return fmt.Errorf("%s: %w", part, err)
		}
		return err
	}
	st, err := templateToStore(name, file)
	if err != nil {
		return err
	}
	if err := a.mayReplaceTemplate(name, f.force); err != nil {
		return err
	}
	created, err := a.st.PutTemplate(a.ctx, a.ws, st, 0, time.Now().Unix())
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(a.c.stdout, "template %s created\n", show(name))
	} else {
		fmt.Fprintf(a.c.stdout, "template %s replaced\n", show(name))
	}
	return nil
}

// errNotReplaced: one of the workspace's templates has the name, and
// replacing it was not confirmed.
var errNotReplaced = errors.New("not replaced")

// mayReplaceTemplate asks before set replaces one of the workspace's own
// templates, which is then gone (docs/specs/SEC3.md, E): yes on the terminal,
// or --force. With nobody to ask (stdin is not a terminal: a script, a pipe,
// a file), it refuses unless --force was given: a script cannot answer, a
// line it happens to pipe in must not count as a yes, and waiting for an
// answer would hang it. A built-in of that name is not asked about: it stays,
// and deleting the custom one brings it back.
func (a *adminCmd) mayReplaceTemplate(name string, force bool) error {
	old, err := a.st.TemplateByName(a.ctx, a.ws, name)
	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && force:
		return nil
	case err != nil:
		return err
	}
	changed := "changed " + day(old.UpdatedAt)
	if old.UpdatedBy != "" {
		changed += " by " + show(old.UpdatedBy)
	}
	if a.c.confirm == nil {
		return fmt.Errorf("%w: you have a template %s already (%s); give --force to replace it (with no terminal to ask on, skirl does not ask)",
			errNotReplaced, show(name), changed)
	}
	yes, err := a.c.confirm(fmt.Sprintf("Replace your template %s (%s)?", show(name), changed))
	if err != nil {
		return err
	}
	if !yes {
		return fmt.Errorf("%w: template %s is as it was", errNotReplaced, show(name))
	}
	return nil
}

func templateDelete(a *adminCmd, _ adminFlags) error {
	if err := a.want(1, "<name>"); err != nil {
		return err
	}
	ok, err := a.st.DeleteTemplate(a.ctx, a.ws, a.args[0])
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no custom template %q", a.args[0])
	}
	if _, _, builtin := tmpl.Builtin(a.args[0]); builtin {
		fmt.Fprintf(a.c.stdout, "template %s deleted; the built-in one is back\n", show(a.args[0]))
	} else {
		fmt.Fprintf(a.c.stdout, "template %s deleted\n", show(a.args[0]))
	}
	return nil
}

func templateFromStore(st store.Template) (*tmpl.File, error) {
	f := &tmpl.File{Title: st.Title, Message: st.Message, Priority: st.Priority, Tags: st.Tags, Click: st.Click,
		SequenceID: st.SequenceID, Event: st.Event, Reply: st.Reply}
	if err := json.Unmarshal([]byte(st.Actions), &f.Actions); err != nil {
		return nil, err
	}
	return f, json.Unmarshal([]byte(st.Events), &f.Events)
}

func templateToStore(name string, f *tmpl.File) (store.Template, error) {
	actions, err := json.Marshal(nonNil(f.Actions))
	if err != nil {
		return store.Template{}, err
	}
	events, err := json.Marshal(nonNil(f.Events))
	if err != nil {
		return store.Template{}, err
	}
	return store.Template{Name: name, Title: f.Title, Message: f.Message, Priority: f.Priority, Tags: f.Tags, Click: f.Click,
		SequenceID: f.SequenceID, Event: f.Event, Actions: string(actions), Events: string(events), Reply: f.Reply}, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
