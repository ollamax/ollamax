package ml

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindLibOllamaxPath(t *testing.T) {
	root := t.TempDir()

	tests := []struct {
		name   string
		search libOllamaxPathSearch
		dirs   []string
		want   string
	}{
		{
			name: "darwin release layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "darwin-app", "Ollamax.app", "Contents", "Resources", "ollamax"),
				goos:       "darwin",
				goarch:     "arm64",
			},
			dirs: []string{filepath.Join(root, "darwin-app", "Ollamax.app", "Contents", "Resources")},
			want: filepath.Join(root, "darwin-app", "Ollamax.app", "Contents", "Resources"),
		},
		{
			name: "darwin standard install layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "darwin-install", "bin", "ollamax"),
				goos:       "darwin",
				goarch:     "arm64",
			},
			dirs: []string{filepath.Join(root, "darwin-install", "lib", "ollamax")},
			want: filepath.Join(root, "darwin-install", "lib", "ollamax"),
		},
		{
			name: "windows release layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "windows-release", "ollamax.exe"),
				goos:       "windows",
				goarch:     "amd64",
			},
			dirs: []string{filepath.Join(root, "windows-release", "lib", "ollamax")},
			want: filepath.Join(root, "windows-release", "lib", "ollamax"),
		},
		{
			name: "windows standard install layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "windows-install", "bin", "ollamax.exe"),
				goos:       "windows",
				goarch:     "amd64",
			},
			dirs: []string{filepath.Join(root, "windows-install", "lib", "ollamax")},
			want: filepath.Join(root, "windows-install", "lib", "ollamax"),
		},
		{
			name: "linux standard install layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "linux-install", "bin", "ollamax"),
				goos:       "linux",
				goarch:     "amd64",
			},
			dirs: []string{filepath.Join(root, "linux-install", "lib", "ollamax")},
			want: filepath.Join(root, "linux-install", "lib", "ollamax"),
		},
		{
			name: "local linux underscore dist layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "linux-dev", "ollamax"),
				workingDir: filepath.Join(root, "linux-dev"),
				goos:       "linux",
				goarch:     "amd64",
			},
			dirs: []string{filepath.Join(root, "linux-dev", "dist", "linux_amd64", "lib", "ollamax")},
			want: filepath.Join(root, "linux-dev", "dist", "linux_amd64", "lib", "ollamax"),
		},
		{
			name: "mlx-only standard install layout",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "mlx-install", "bin", "ollamax"),
				goos:       "linux",
				goarch:     "amd64",
			},
			dirs: []string{filepath.Join(root, "mlx-install", "lib", "ollamax")},
			want: filepath.Join(root, "mlx-install", "lib", "ollamax"),
		},
		{
			name: "darwin local build layout before executable directory fallback",
			search: libOllamaxPathSearch{
				executable: filepath.Join(root, "darwin-dev", "ollamax"),
				workingDir: filepath.Join(root, "darwin-dev"),
				goos:       "darwin",
				goarch:     "arm64",
			},
			dirs: []string{filepath.Join(root, "darwin-dev", "build", "lib", "ollamax")},
			want: filepath.Join(root, "darwin-dev", "build", "lib", "ollamax"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, dir := range tt.dirs {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			got := findLibOllamaxPath(tt.search)
			if got != tt.want {
				t.Fatalf("findLibOllamaxPath() = %q, want %q; candidates: %v", got, tt.want, libOllamaxPathCandidates(tt.search))
			}
		})
	}
}
