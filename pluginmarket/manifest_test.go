package pluginmarket

import "testing"

func validManifestJSON() string {
	return `{
  "id": "ollamax/syntax-lint",
  "name": "Syntax Lint",
  "version": "0.1.0",
  "description": "Check code syntax offline.",
  "capabilities": ["tool"],
  "permissions": ["fs:readonly"],
  "entry": "bin/lint",
  "engines": { "ollamax": ">=0.0.0.1" },
  "license": "MIT"
}`
}

func TestParseManifestValid(t *testing.T) {
	m, err := ParseManifest([]byte(validManifestJSON()))
	if err != nil {
		t.Fatalf("ParseManifest failed: %v", err)
	}
	if m.ID != "ollamax/syntax-lint" || m.Capabilities[0] != "tool" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	ok, err := m.Compatible("0.0.0.1")
	if err != nil || !ok {
		t.Fatalf("expected compatible with 0.0.0.1, got %v (%v)", ok, err)
	}
	ok, err = m.Compatible("0.0.0.0")
	if err != nil || ok {
		t.Fatalf("expected incompatible with 0.0.0.0, got %v (%v)", ok, err)
	}
}

func TestParseManifestRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"unknown field", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":"*"},"permisssions":["fs:readonly"]}`},
		{"traversal id", `{"id":"../../evil","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":"*"}}`},
		{"bad semver", `{"id":"a","name":"A","version":"latest","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":"*"}}`},
		{"v prefix version", `{"id":"a","name":"A","version":"v1.0.0","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":"*"}}`},
		{"unknown capability", `{"id":"a","name":"A","version":"1.0.0","capabilities":["root"],"entry":"bin/x","engines":{"ollamax":"*"}}`},
		{"empty capability", `{"id":"a","name":"A","version":"1.0.0","capabilities":[],"entry":"bin/x","engines":{"ollamax":"*"}}`},
		{"unknown permission", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"permissions":["sudo"],"entry":"bin/x","engines":{"ollamax":"*"}}`},
		{"entry traversal", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"../evil.exe","engines":{"ollamax":"*"}}`},
		{"entry absolute", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"/bin/sh","engines":{"ollamax":"*"}}`},
		{"entry windows abs", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"C:/evil.exe","engines":{"ollamax":"*"}}`},
		{"entry backslash", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"bin\\lint.exe","engines":{"ollamax":"*"}}`},
		{"empty engines", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":""}}`},
		{"bad range", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":">=not-a-version"}}`},
		{"javascript homepage", `{"id":"a","name":"A","version":"1.0.0","capabilities":["tool"],"entry":"bin/x","engines":{"ollamax":"*"},"homepage":"javascript:alert(1)"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(tc.in)); err == nil {
				t.Errorf("expected error, got nil")
			}
		})
	}
}

func TestMatchVersionRange(t *testing.T) {
	cases := []struct {
		v, expr string
		want    bool
		wantErr bool
	}{
		{"0.0.0.1", "*", true, false},
		{"0.0.0.1", ">=0.0.0.1 <1.0.0", true, false},
		{"1.1.0", ">=0.1.0, <2.0.0", true, false},
		{"2.0.0", ">=0.1.0 <2.0.0 || =2.0.0", true, false},
		{"0.0.0.1", ">=1.0.0", false, false},
		{"0.0.0.1", ">=1.0.0 || >=garbage", false, true},
		{"0.0.0.1", ">=bad", false, true},
	}
	for _, tc := range cases {
		got, err := MatchVersionRange(tc.v, tc.expr)
		if (err != nil) != tc.wantErr {
			t.Errorf("(%q,%q) err=%v wantErr=%v", tc.v, tc.expr, err, tc.wantErr)
			continue
		}
		if err == nil && got != tc.want {
			t.Errorf("(%q,%q) = %v, want %v", tc.v, tc.expr, got, tc.want)
		}
	}
}
