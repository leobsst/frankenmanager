package node

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeFiles creates files under root, their directories included.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		files      map[string]string
		production bool
		want       string // "" for an error
	}{
		"reads PORT": {files: map[string]string{"app/package.json": `{"scripts":{"dev":"nuxt dev","start":"node ."}}`}, want: "npm run dev"},
		"production": {files: map[string]string{"app/package.json": `{"scripts":{"dev":"nuxt dev","start":"node ."}}`}, production: true, want: "npm run start"},
		"no dev":     {files: map[string]string{"app/package.json": `{"scripts":{"start":"node ."}}`}, want: "npm run start"},
		"vite": {files: map[string]string{"app/package.json": `{"scripts":{"dev":"vue-tsc && vite --open"}}`},
			want: `npm run dev -- --host 127.0.0.1 --port "$PORT" --strictPort`},
		"lock file of the projects root, which is no workspace": {files: map[string]string{"app/package.json": `{"scripts":{"dev":"vite"}}`, "pnpm-lock.yaml": ""},
			want: `npm run dev -- --host 127.0.0.1 --port "$PORT" --strictPort`},
		"pnpm":             {files: map[string]string{"app/package.json": `{"scripts":{"dev":"astro dev"}}`, "app/pnpm-lock.yaml": ""}, want: `pnpm run dev --host 127.0.0.1 --port "$PORT"`},
		"vite build":       {files: map[string]string{"app/package.json": `{"scripts":{"dev":"vite build --watch"}}`}, want: "npm run dev"},
		"nothing to start": {files: map[string]string{"app/package.json": `{"scripts":{"build":"tsc"}}`}},
		"no package.json":  {files: map[string]string{"app/server.js": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFiles(t, root, tc.files)
			got, err := DefaultCommand(root, "app", tc.production)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("got %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

// The start script installs the missing dependencies with the package manager
// of the project, then runs its command in its directory.
func TestStartScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs in a Linux container")
	}
	for name, tc := range map[string]struct {
		files map[string]string
		want  []string // in the output, in order
		not   string
	}{
		"npm, locked":      {map[string]string{"app/package.json": "{}", "app/package-lock.json": ""}, []string{"run: npm ci", "started in app on 13000"}, ""},
		"no lock file":     {map[string]string{"app/package.json": "{}"}, []string{"run: npm install", "started in"}, ""},
		"already there":    {map[string]string{"app/package.json": "{}", "app/node_modules/x/index.js": ""}, []string{"started in"}, "run:"},
		"no package.json":  {map[string]string{"app/server.js": ""}, []string{"started in"}, "run:"},
		"from macOS":       {map[string]string{"app/package.json": "{}", "app/node_modules/@esbuild/darwin-arm64/x": ""}, []string{"WARNING", "started in"}, "run:"},
		"from macOS, pnpm": {map[string]string{"app/package.json": "{}", "app/node_modules/.pnpm/@esbuild+darwin-arm64@0.2/x": ""}, []string{"WARNING"}, "run:"},
		"both systems": {map[string]string{"app/package.json": "{}", "app/node_modules/@esbuild/darwin-arm64/x": "", "app/node_modules/@esbuild/linux-arm64/x": ""},
			[]string{"started in"}, "WARNING"},
	} {
		t.Run(name, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			writeFiles(t, root, tc.files)
			// No package manager runs: they would download the packages
			for _, tool := range []string{"npm", "pnpm", "yarn"} {
				if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\necho \"run: "+tool+" $*\"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			out := runScript(t, root, bin, "app")
			rest := out
			for _, want := range tc.want {
				_, after, ok := strings.Cut(rest, want)
				if !ok {
					t.Fatalf("missing %q in:\n%s", want, out)
				}
				rest = after
			}
			if tc.not != "" && strings.Contains(out, tc.not) {
				t.Errorf("%q in:\n%s", tc.not, out)
			}
		})
	}
	t.Run("workspace", func(t *testing.T) {
		root, bin := t.TempDir(), t.TempDir()
		writeFiles(t, root, map[string]string{"mono/node_modules/x/index.js": "", "mono/apps/web/package.json": "{}"})
		if out := runScript(t, root, bin, "mono/apps/web"); strings.Contains(out, "Installing") || !strings.Contains(out, "started in web") {
			t.Errorf("out:\n%s", out)
		}
	})
}

func runScript(t *testing.T, root, bin, directory string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", startScript)
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "PORT=13000", "FRANKEN_ROOT=" + root, "FRANKEN_DIRECTORY=" + directory,
		`FRANKEN_COMMAND=echo "started in $(basename "$PWD") on $PORT"`}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	return string(out)
}
