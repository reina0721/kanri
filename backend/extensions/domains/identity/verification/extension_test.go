package verification

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitSink struct{ unit host.Unit }

func (s *unitSink) Add(u host.Unit) error { s.unit = u; return nil }

func TestTemplateUnitChecksEachInstance(t *testing.T) {
	sink := &unitSink{}
	first, err := RegisterTemplates(sink)
	if err != nil || sink.unit.ID != "domains.verification.templates" {
		t.Fatal(err)
	}
	if err := sink.unit.Init(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	second, err := RegisterTemplates(sink)
	if err != nil || first.library.Load() == second.library.Load() {
		t.Fatal("shared template instance", err)
	}
}

type resourceSink struct{ item expression.Resource }

func (s *resourceSink) AddResource(r expression.Resource) error { s.item = r; return nil }

type scoped struct {
	id    string
	view  expression.View
	fail  error
	calls int
}

func (s *scoped) Scope(id string) (expression.View, error) {
	s.id = id
	s.calls++
	return s.view, s.fail
}

func TestTemplateCapabilityUsesOnlyItsInitializedScope(t *testing.T) {
	resources := new(resourceSink)
	if err := RegisterResources(resources); err != nil || resources.item.ID != "verification.mail" {
		t.Fatal(resources, err)
	}
	opened := 0
	load := resources.item.Load
	resources.item.Load = func() (expression.Definition, error) { opened++; return load() }
	provider := new(scoped)
	sink := new(unitSink)
	port, err := BindTemplates(TemplateInputs{Units: sink, Renderer: provider})
	if err != nil || opened != 0 || provider.calls != 0 {
		t.Fatal("binding opened a resource", err)
	}
	if _, err := port.RenderVerificationEmail("en", "SendLoginVerificationCode", "001239"); err == nil || provider.calls != 0 {
		t.Fatal("rendered before initialization")
	}
	view, err := expression.Compile(resources.item)
	if err != nil {
		t.Fatal(err)
	}
	provider.view = view
	if err := sink.unit.Init(t.Context(), nil, nil); err != nil || provider.id != resources.item.ID || provider.calls != 1 {
		t.Fatal("incorrect scoped renderer", provider, err)
	}
	for _, locale := range []string{"en", "zh-Hans", "zh-Hant", "ja", "ko", "vi", "id", "fr", "yue"} {
		got, err := port.RenderVerificationEmail(locale, "SendLoginVerificationCode", "001239")
		if err != nil || got.Subject == "" || !strings.Contains(got.HTML, ">001239<") || !strings.Contains(got.Text, "001239") {
			t.Fatalf("render mismatch for %s: %+v err=%v", locale, got, err)
		}
	}
	if opened != 1 || provider.calls != 1 {
		t.Fatal("hot render reopened the resource", opened, provider.calls)
	}
	for _, tc := range []scoped{{fail: errors.New("missing resource")}, {}} {
		port, err := BindTemplates(TemplateInputs{Units: sink, Renderer: &tc})
		if err != nil {
			t.Fatal(err)
		}
		if err := sink.unit.Init(t.Context(), nil, nil); err == nil {
			t.Fatal("unavailable renderer selected local fallback")
		}
		if _, err := port.RenderVerificationEmail("en", "SendLoginVerificationCode", "private"); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("failed scope published a result", err)
		}
	}
}

func TestStandaloneTemplateViewIsInitializedOnceAndSafeForConcurrentMail(t *testing.T) {
	sink := new(unitSink)
	port, err := RegisterTemplates(sink)
	if err != nil {
		t.Fatal(err)
	}
	if err := sink.unit.Init(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "ja", "en-US", "zh-TW", "vi", "fr"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			for range 10 {
				m, err := port.RenderVerificationEmail(lang, "SendLoginVerificationCode", "<b>000001</b>")
				if err != nil || !strings.Contains(m.HTML, "&lt;b&gt;000001&lt;/b&gt;") || strings.Contains(m.Subject, "000001") || m.Text == "" {
					t.Fatal(lang, err)
				}
			}
		})
	}
}

var _ func(transport.Routes, State, *Runtime, *Sender, Guard, transport.Responder) error = RegisterHTTP
