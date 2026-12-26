package pluginmarket

import (
	"strings"
	"testing"
)

func TestManifestContributesValid(t *testing.T) {
	m := Manifest{
		ID:           "ollamax/ui-demo",
		Name:         "UI Demo",
		Version:      "1.0.0",
		Capabilities: []string{CapabilityUI},
		Entry:        "bin/run",
		Engines:      Engines{Ollamax: "*"},
		Contributes: &Contributions{
			UI: &UIContribution{
				Pages:  []UIPage{{ID: "home", Title: LocalizedText{"en": "Home", "zh": "主页"}, Icon: "H", Entry: "ui/home.html"}},
				Styles: []UIStyle{{ID: "theme", Path: "styles/theme.css"}},
			},
			Settings: []SettingsContribution{{
				ID: "panel", Title: LocalizedText{"en": "Panel"}, Description: LocalizedText{"en": "Demo"}, Entry: "ui/panel.html",
			}},
		},
	}
	if err := ValidateManifest(m); err != nil {
		t.Fatalf("valid contributes rejected: %v", err)
	}
}

func TestManifestContributesRequiresUICapability(t *testing.T) {
	m := Manifest{
		ID:           "ollamax/no-cap",
		Name:         "No Cap",
		Version:      "1.0.0",
		Capabilities: []string{CapabilityTool},
		Entry:        "bin/run",
		Engines:      Engines{Ollamax: "*"},
		Contributes:  &Contributions{UI: &UIContribution{Pages: []UIPage{{ID: "home", Title: LocalizedText{"en": "Home"}, Entry: "ui/home.html"}}}},
	}
	if err := ValidateManifest(m); err == nil || !strings.Contains(err.Error(), "requires capability") {
		t.Fatalf("expected capability error, got %v", err)
	}
}

func TestManifestContributesRejectsBadEntries(t *testing.T) {
	base := func(c *Contributions) Manifest {
		return Manifest{
			ID: "ollamax/bad", Name: "Bad", Version: "1.0.0",
			Capabilities: []string{CapabilityUI}, Entry: "bin/run",
			Engines: Engines{Ollamax: "*"}, Contributes: c,
		}
	}
	cases := map[string]*Contributions{
		"empty contributes":  {},
		"traversal entry":    {UI: &UIContribution{Pages: []UIPage{{ID: "p", Title: LocalizedText{"en": "P"}, Entry: "../escape.html"}}}},
		"absolute entry":     {Settings: []SettingsContribution{{ID: "s", Title: LocalizedText{"en": "S"}, Entry: "/etc/passwd"}}},
		"backslash entry":    {UI: &UIContribution{Styles: []UIStyle{{Path: `styles\theme.css`}}}},
		"bad page id":        {UI: &UIContribution{Pages: []UIPage{{ID: "Bad ID", Title: LocalizedText{"en": "P"}, Entry: "ui/p.html"}}}},
		"duplicate page id":  {UI: &UIContribution{Pages: []UIPage{{ID: "p", Title: LocalizedText{"en": "P"}, Entry: "ui/a.html"}, {ID: "p", Title: LocalizedText{"en": "Q"}, Entry: "ui/b.html"}}}},
		"missing title":      {Settings: []SettingsContribution{{ID: "s", Entry: "ui/s.html"}}},
		"title without en":   {Settings: []SettingsContribution{{ID: "s", Title: LocalizedText{"zh": "设置"}, Entry: "ui/s.html"}}},
		"bad settings id":    {Settings: []SettingsContribution{{ID: "x/y", Title: LocalizedText{"en": "S"}, Entry: "ui/s.html"}}},
		"duplicate settings": {Settings: []SettingsContribution{{ID: "s", Title: LocalizedText{"en": "S"}, Entry: "ui/a.html"}, {ID: "s", Title: LocalizedText{"en": "T"}, Entry: "ui/b.html"}}},
	}
	for name, c := range cases {
		if err := ValidateManifest(base(c)); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}
