package store

import (
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"testing"
)

func TestShareWatermarkUsesRequestingViewerAndEffectivePolicy(t *testing.T) {
	s := &Store{}
	space := spaceDoc{Name: "Design", WatermarkTemplate: "{{user}} · {{ip}} · {spaceName}/{fileName}"}
	node := nodeDoc{Name: "guide.pdf"}
	for _, tc := range []struct {
		viewer   api.Actor
		expected string
	}{
		{api.Actor{ClientIP: "2001:db8::5"}, "Shared Preview · 2001:db8::5 · Design/guide.pdf"},
		{api.Actor{DisplayName: "Mao", ClientIP: "192.0.2.8"}, "Mao · 192.0.2.8 · Design/guide.pdf"},
	} {
		if on, text := s.renderShareWatermark(space, node, shareDoc{Mode: api.ShareModePreviewOnly}, tc.viewer); !on || text != tc.expected {
			t.Errorf("forced share %v %q", on, text)
		}
		if on, text := s.renderShareWatermark(space, node, shareDoc{}, tc.viewer); on || text != "" {
			t.Errorf("plain share %v %q", on, text)
		}
		sp := space
		sp.WatermarkEnabled = true
		if text := s.watermarkText(sp, node.Name, tc.viewer, false); text != tc.expected {
			t.Errorf("private preview %q", text)
		}
		sp.WatermarkTemplate = "{fileName}"
		if text := s.watermarkText(sp, node.Name, tc.viewer, false); text != node.Name {
			t.Errorf("opt-out %q", text)
		}
		sp.WatermarkTemplate = ""
		blank := tc.viewer.DisplayName
		if blank == "" {
			blank = "Shared Preview"
		}
		if text := s.watermarkText(sp, node.Name, tc.viewer, false); text != blank {
			t.Errorf("legacy empty %q", text)
		}
	}
}
