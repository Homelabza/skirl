// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"testing"
)

func TestTemplates(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	if _, err := f.s.TemplateByName(ctx, f.ws, "grafana"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none: %v", err)
	}
	title, msg := "{{ .title }}", "{{ .message }}"
	created, err := f.s.PutTemplate(ctx, f.ws, Template{Name: "grafana", Title: &title, Message: &msg, Actions: `[{"label":"Open","url":"x"}]`, Events: "[]"}, f.u.ID, 100)
	if err != nil || !created {
		t.Fatalf("put: %v %v", created, err)
	}
	got, err := f.s.TemplateByName(ctx, f.ws, "grafana")
	if err != nil || *got.Title != title || *got.Message != msg || got.Priority != nil || got.UpdatedBy != "ann" || got.UpdatedAt != 100 || got.Actions != `[{"label":"Open","url":"x"}]` {
		t.Fatalf("%+v %v", got, err)
	}
	// Replaced, with an empty part kept as empty (not unset).
	empty := ""
	if created, err := f.s.PutTemplate(ctx, f.ws, Template{Name: "grafana", Message: &empty, Actions: "[]", Events: "[]", Reply: "ok"}, 0, 200); err != nil || created {
		t.Fatalf("replace: %v %v", created, err)
	}
	got, _ = f.s.TemplateByName(ctx, f.ws, "grafana")
	if got.Title != nil || got.Message == nil || *got.Message != "" || got.Reply != "ok" || got.UpdatedBy != "" {
		t.Fatalf("%+v", got)
	}
	_, _ = f.s.PutTemplate(ctx, f.ws, Template{Name: "alpha", Actions: "[]", Events: "[]"}, f.u.ID, 300)
	if list, err := f.s.Templates(ctx, f.ws); err != nil || len(list) != 2 || list[0].Name != "alpha" {
		t.Fatalf("list %+v %v", list, err)
	}
	if ok, err := f.s.DeleteTemplate(ctx, f.ws, "grafana"); err != nil || !ok {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if ok, _ := f.s.DeleteTemplate(ctx, f.ws, "grafana"); ok {
		t.Fatal("deleted twice")
	}
}
