package pluginmarket

import (
	"errors"
	"strings"
	"testing"
)

func sampleIndexJSON() string {
	return `{
  "format": 1,
  "title": { "en": "Ollamax Market", "zh": "Ollamax 插件商城" },
  "metadata": {
    "categories": { "tool": { "title": "Tools" } },
    "labels": { "featured": { "title": "Featured" } }
  },
  "plugins": [
    {
      "name": "ollamax-syntax-lint",
      "title": { "en": "Syntax Lint", "zh": "语法校验" },
      "icon": "icons/lint.svg",
      "homepage": "https://github.com/ollamax/ollamax",
      "metadata": { "category": "tool", "labels": ["featured"] },
      "versions": [
        { "version": "0.1.0", "publishTimestamp": 1700000000,
          "source": { "type": "https", "url": "https://example.com/lint-0.1.0.zip", "sha256": "` + strings.Repeat("a", 64) + `" } },
        { "version": "0.2.0-beta1", "publishTimestamp": 1700000100,
          "source": { "type": "https", "url": "https://example.com/lint-0.2.0-beta1.zip", "sha256": "` + strings.Repeat("b", 64) + `" } }
      ]
    }
  ]
}`
}

func TestParseIndexValidAndSortsVersions(t *testing.T) {
	idx, err := ParseIndex([]byte(sampleIndexJSON()), "https://example.com/index.json")
	if err != nil {
		t.Fatalf("ParseIndex failed: %v", err)
	}
	if idx.Title.Text("zh") != "Ollamax 插件商城" || idx.Title.Text("fr") != "Ollamax Market" {
		t.Fatalf("unexpected localized title: %+v", idx.Title)
	}
	// 0.2.0-beta1 outranks 0.1.0.
	if idx.Plugins[0].Versions[0].Version != "0.2.0-beta1" {
		t.Errorf("expected versions sorted descending, got %+v", idx.Plugins[0].Versions)
	}
	spec, err := InstallTarget(idx.Plugins[0].Name, idx.Plugins[0].Versions[1])
	if err != nil || spec.Kind != "https" || spec.SHA256 != strings.Repeat("a", 64) {
		t.Errorf("unexpected https install target: %+v (%v)", spec, err)
	}

	gv := MarketVersion{Version: "1.0.0", Source: MarketSource{
		Type: "git", URL: "https://github.com/ollamax/plugin-demo", Commit: strings.Repeat("c", 40), Path: "plugins/demo",
	}}
	gspec, err := InstallTarget("ollamax/demo", gv)
	if err != nil || gspec.URL != "https://github.com/ollamax/plugin-demo.git#"+strings.Repeat("c", 40) || gspec.SubPath != "plugins/demo" {
		t.Errorf("unexpected git install target: %+v (%v)", gspec, err)
	}
}

func TestValidateIndexRejectsViolations(t *testing.T) {
	base := func() MarketIndex {
		idx, err := ParseIndex([]byte(sampleIndexJSON()), "https://example.com/index.json")
		if err != nil {
			t.Fatal(err)
		}
		return idx
	}
	cases := []struct {
		name   string
		mutate func(*MarketIndex)
		wantIn string
	}{
		{"wrong format", func(i *MarketIndex) { i.Format = 2 }, "format"},
		{"empty title", func(i *MarketIndex) { i.Title = LocalizedText{"zh": "只有中文"} }, "title"},
		{"no plugins", func(i *MarketIndex) { i.Plugins = nil }, "plugins"},
		{"duplicate name", func(i *MarketIndex) { i.Plugins = append(i.Plugins, i.Plugins[0]) }, "plugins[1].name"},
		{"unparseable name", func(i *MarketIndex) { i.Plugins[0].Name = "../evil" }, "plugins[0].name"},
		{"undeclared category", func(i *MarketIndex) { i.Plugins[0].Metadata.Category = "nonexistent" }, "metadata.category"},
		{"undeclared label", func(i *MarketIndex) { i.Plugins[0].Metadata.Labels = []string{"nope"} }, "metadata.labels"},
		{"http source url", func(i *MarketIndex) { i.Plugins[0].Versions[0].Source.URL = "http://example.com/a.zip" }, "source.url"},
		{"url with credentials", func(i *MarketIndex) { i.Plugins[0].Versions[0].Source.URL = "https://user:pw@example.com/a.zip" }, "source.url"},
		{"url with fragment", func(i *MarketIndex) { i.Plugins[0].Versions[0].Source.URL = "https://example.com/a.zip#x" }, "source.url"},
		{"missing sha256", func(i *MarketIndex) { i.Plugins[0].Versions[0].Source.SHA256 = "" }, "source.sha256"},
		{"uppercase sha256", func(i *MarketIndex) { i.Plugins[0].Versions[0].Source.SHA256 = strings.Repeat("A", 64) }, "source.sha256"},
		{"short git commit", func(i *MarketIndex) {
			i.Plugins[0].Versions[0].Source = MarketSource{Type: "git", URL: "https://github.com/a/b", Commit: "abc123"}
		}, "source.commit"},
		{"git http url", func(i *MarketIndex) {
			i.Plugins[0].Versions[0].Source = MarketSource{Type: "git", URL: "http://github.com/a/b", Commit: strings.Repeat("c", 40)}
		}, "source.url"},
		{"unknown source type", func(i *MarketIndex) { i.Plugins[0].Versions[0].Source.Type = "npm" }, "source.type"},
		{"duplicate version", func(i *MarketIndex) {
			i.Plugins[0].Versions = append(i.Plugins[0].Versions, i.Plugins[0].Versions[0])
		}, "version"},
		{"zero timestamp", func(i *MarketIndex) { i.Plugins[0].Versions[0].PublishTimestamp = 0 }, "publishTimestamp"},
		{"traversal relative icon", func(i *MarketIndex) { i.Plugins[0].Icon = "../secret.svg" }, "icon"},
		{"http absolute icon", func(i *MarketIndex) { i.Plugins[0].Icon = "http://example.com/a.png" }, "icon"},
		{"svg data icon mime", func(i *MarketIndex) { i.Plugins[0].Icon = "data:text/html;base64,PHNjcmlwdD4=" }, "icon"},
		{"bad version range", func(i *MarketIndex) { i.Plugins[0].Versions[0].Engines.Ollamax = ">=garbage" }, "engines.ollamax"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx := base()
			tc.mutate(&idx)
			err := ValidateIndex(idx, "https://example.com/index.json")
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			var iErr *MarketIndexError
			if !errors.As(err, &iErr) {
				t.Fatalf("expected *MarketIndexError, got %T: %v", err, err)
			}
			if !strings.Contains(iErr.Path, tc.wantIn) {
				t.Errorf("error path %q should contain %q", iErr.Path, tc.wantIn)
			}
		})
	}
}

func TestInlineIconSizeLimit(t *testing.T) {
	// A payload just over the 32 KiB limit must be rejected.
	big := make([]byte, MaxInlineIconBytes+1)
	data := "data:image/png;base64," + strings.Repeat("A", len(big)*4/3+4)
	err := validateIcon(data, "https://example.com/index.json")
	if err == nil {
		t.Fatal("expected oversized inline icon to be rejected")
	}
	_ = big
}
