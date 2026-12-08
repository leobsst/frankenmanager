package caddyfile

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/soketi"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

// memLog records the messages.
type memLog struct{ lines []string }

func (l *memLog) Info(msg string)    { l.lines = append(l.lines, "info: "+msg) }
func (l *memLog) Success(msg string) { l.lines = append(l.lines, "success: "+msg) }
func (l *memLog) Warning(msg string) { l.lines = append(l.lines, "warning: "+msg) }

func golden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newCaddyDir returns a data directory whose caddy/ holds the real template.
func newCaddyDir(t *testing.T) (dataDir, caddyDir string) {
	t.Helper()
	dataDir = t.TempDir()
	caddyDir = filepath.Join(dataDir, "caddy")
	write(t, filepath.Join(caddyDir, TemplateName), read(t, "../../../caddy/"+TemplateName))
	return dataDir, caddyDir
}

// The testdata files are the reference outputs of earlier releases: the
// generated Caddyfiles must stay identical to them.
func TestWriteMainMatchesReference(t *testing.T) {
	caddyDir := t.TempDir()
	domains := []store.Domain{{Name: "app.test", PHPVersion: "8.3"}, {Name: "my.shop.test", PHPVersion: "8.5"},
		{Name: "localhost", PHPVersion: "8.2"}}
	aliases := []store.AliasEntry{{Alias: "alias.test", PHPVersion: "8.3", Target: "app.test"}}
	proxies := []store.Proxy{{Domain: "api.test", Target: "127.0.0.1:8006"}, {Domain: "ext.test", Target: "http://host:9000"}}
	main := filepath.Join(caddyDir, MainName)

	// A localhost registered by an earlier release is still served; no
	// admin UI or ws certificate: no admin or ws block
	err := WriteMain(caddyDir, Main{Domains: domains, Aliases: aliases, Proxies: proxies,
		DBAdmins:        []Upstream{{Domain: "pgadmin.frankenmanager.test", Target: "127.0.0.1:8081"}},
		WebsocketTarget: "127.0.0.1:6001"})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, main); got != golden(t, "main") {
		t.Errorf("main Caddyfile differs from the reference:\n%s", got)
	}

	write(t, filepath.Join(caddyDir, "certs", soketi.Domain+".pem"), "")
	write(t, filepath.Join(caddyDir, "certs", "pgadmin.frankenmanager.test.pem"), "")
	err = WriteMain(caddyDir, Main{Domains: domains[:2], Aliases: aliases, Proxies: proxies,
		DBAdmins:        []Upstream{{Domain: "pgadmin.frankenmanager.test", Target: "127.0.0.1:8081"}},
		WebsocketTarget: "127.0.0.1:6002"})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, main); got != golden(t, "main_ws") {
		t.Errorf("main Caddyfile with ws differs from the reference:\n%s", got)
	}
}

func TestWriteMainSkipsRegisteredWebsocketHost(t *testing.T) {
	caddyDir := t.TempDir()
	write(t, filepath.Join(caddyDir, "certs", soketi.Domain+".pem"), "")
	err := WriteMain(caddyDir, Main{Proxies: []store.Proxy{{Domain: soketi.Domain, Target: "127.0.0.1:9999"}},
		WebsocketTarget: "127.0.0.1:6001"})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(caddyDir, MainName)); strings.Count(got, soketi.Domain+" {") != 1 ||
		strings.Contains(got, "6001") {
		t.Errorf("ws host served twice:\n%s", got)
	}
}

// The dashboard names serve the daemon's pages once their certificate
// exists, as asked at the daemon's own address, and never its API.
func TestWriteMainDashboard(t *testing.T) {
	caddyDir := t.TempDir()
	write(t, filepath.Join(caddyDir, "certs", "frankenmanager.test.pem"), "")
	err := WriteMain(caddyDir, Main{DashboardDomains: []string{"frankenmanager.test", "fkm.test"}, DashboardTarget: "127.0.0.1:9081"})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(caddyDir, MainName))
	for _, want := range []string{"frankenmanager.test {", "\t@api path /api /api/*", "\trespond @api 404",
		"\treverse_proxy 127.0.0.1:9081 {", "\t\theader_up Host 127.0.0.1:9081"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	// fkm.test has no certificate yet: Caddy would refuse the whole file
	if strings.Contains(got, "fkm.test {") {
		t.Errorf("block without its certificate:\n%s", got)
	}
}

// An alias of a proxy host forwards to its upstream with the target as Host.
func TestWriteMainProxyAlias(t *testing.T) {
	caddyDir := t.TempDir()
	err := WriteMain(caddyDir, Main{
		Aliases: []store.AliasEntry{{Alias: "alt.test", Upstream: "127.0.0.1:8006", Target: "api.test"}},
		Proxies: []store.Proxy{{Domain: "api.test", Target: "127.0.0.1:8006"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "alt.test {\n" +
		"\ttls /certs/alt.test.pem /certs/alt.test-key.pem\n" +
		"\treverse_proxy 127.0.0.1:8006 {\n" +
		"\t\theader_up Host \"api.test\"\n" +
		"\t}\n"
	if got := read(t, filepath.Join(caddyDir, MainName)); !strings.Contains(got, want) {
		t.Errorf("proxy alias block missing, want:\n%s\ngot:\n%s", want, got)
	}
}

// The admin UIs are served at their own name once their certificate
// exists, to loopback clients only, unless the user registered that name;
// localhost never gets a block of its own.
func TestWriteMainDBAdminBlocks(t *testing.T) {
	pma := Upstream{Domain: "phpmyadmin.frankenmanager.test", Target: "127.0.0.1:8080"}
	pg := Upstream{Domain: "pgadmin.frankenmanager.test", Target: "127.0.0.1:8081"}
	for name, tc := range map[string]struct {
		m         Main
		certs     bool
		pma, pg   bool
		loopbacks int
	}{
		"no admin UI":           {Main{}, true, false, false, 0},
		"both":                  {Main{DBAdmins: []Upstream{pma, pg}}, true, true, true, 2},
		"no certificate yet":    {Main{DBAdmins: []Upstream{pma, pg}}, false, false, false, 0},
		"name taken by a proxy": {Main{DBAdmins: []Upstream{pma}, Proxies: []store.Proxy{{Domain: pma.Domain, Target: "127.0.0.1:3000"}}}, true, false, false, 0},
	} {
		caddyDir := t.TempDir()
		if tc.certs {
			write(t, filepath.Join(caddyDir, "certs", pma.Domain+".pem"), "")
			write(t, filepath.Join(caddyDir, "certs", pg.Domain+".pem"), "")
		}
		if err := WriteMain(caddyDir, tc.m); err != nil {
			t.Fatal(err)
		}
		got := read(t, filepath.Join(caddyDir, MainName))
		if strings.Contains(got, "reverse_proxy 127.0.0.1:8080") != tc.pma || strings.Contains(got, "reverse_proxy 127.0.0.1:8081") != tc.pg ||
			strings.Count(got, "abort @notloopback") != tc.loopbacks || strings.Contains(got, "localhost {") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

func TestWriteMainRejectsUnknownVersion(t *testing.T) {
	if err := WriteMain(t.TempDir(), Main{Domains: []store.Domain{{Name: "a.test", PHPVersion: "7.4"}}}); err == nil {
		t.Error("no error for PHP 7.4")
	}
}

func TestGenerateForVersionFromTemplate(t *testing.T) {
	dataDir, caddyDir := newCaddyDir(t)
	log := &memLog{}
	g := New(caddyDir, dataDir, log)
	if err := g.GenerateForVersion([]string{"my.shop.test"}, "8.4"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(caddyDir, "sites", "php-8.4", "my.shop_Caddyfile")
	if got := read(t, path); got != golden(t, "site") {
		t.Errorf("site Caddyfile differs from the reference:\n%s", got)
	}
	want := []string{"info: Creating my.shop_Caddyfile (PHP 8.4)...", "success: Caddyfile configurations generated"}
	if !slices.Equal(log.lines, want) {
		t.Errorf("log = %v", log.lines)
	}

	// Existing files are left alone
	write(t, path, "edited")
	if err := g.GenerateForVersion([]string{"my.shop.test"}, "8.4"); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "edited" {
		t.Error("existing site file overwritten")
	}
}

// The built-in site must use single braces, which Caddy accepts.
func TestFallbackSiteWithoutTemplate(t *testing.T) {
	dir := t.TempDir()
	g := New(filepath.Join(dir, "caddy"), dir, &memLog{})
	if err := g.GenerateForVersion([]string{"app.test"}, "8.3"); err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(dir, "caddy", "sites", "php-8.3", "app_Caddyfile"))
	if strings.Contains(got, "{{") || strings.Count(got, "{") != strings.Count(got, "}") ||
		!strings.HasPrefix(got, "http://app.test {\n\troot * /{$CUSTOM_PATH}/app/public/\n") {
		t.Errorf("fallback site:\n%s", got)
	}
}

// The template is read from CADDY_DIR when it has one.
func TestTemplateFollowsCaddyDir(t *testing.T) {
	dataDir := t.TempDir()
	caddyDir := filepath.Join(dataDir, "custom-caddy")
	if g := New(caddyDir, dataDir, nil); g.TemplatePath != filepath.Join(dataDir, "caddy", TemplateName) {
		t.Errorf("without its own template: %s", g.TemplatePath)
	}
	write(t, filepath.Join(caddyDir, TemplateName), "")
	if g := New(caddyDir, dataDir, nil); g.TemplatePath != filepath.Join(caddyDir, TemplateName) {
		t.Errorf("with its own template: %s", g.TemplatePath)
	}
}

func TestMoveArchiveRestore(t *testing.T) {
	caddyDir := t.TempDir()
	sites := filepath.Join(caddyDir, "sites")
	log := &memLog{}
	g := New(caddyDir, caddyDir, log)
	write(t, filepath.Join(sites, "php-8.3", "my.app_Caddyfile"), "http://my.app.test {\n}\n")
	write(t, filepath.Join(sites, "php-8.3", "blog_Caddyfile"), "http://blog.test {\n}\n")

	if err := g.MoveToVersion("my.app.test", "8.3", "8.4"); err != nil {
		t.Fatal(err)
	}
	if err := g.MoveToVersion("blog.test", "8.3", "8.4"); err != nil {
		t.Fatal(err)
	}
	if err := g.MoveToVersion("none.test", "8.3", "8.4"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"my.app_Caddyfile", "blog_Caddyfile"} {
		if !exists(filepath.Join(sites, "php-8.4", name)) {
			t.Errorf("%s not moved", name)
		}
	}

	write(t, filepath.Join(sites, "archive", "php-8.4", "my.app_Caddyfile"), "older archive")
	// Left at the root by earlier releases: neither listed nor restored
	write(t, filepath.Join(sites, "archive", "blog_Caddyfile"), "http://legacy.test {\n}\n")
	if err := g.Archive([]string{"my.app.test", "blog.test", "none.test"}); err != nil {
		t.Fatal(err)
	}
	archived, err := g.ListArchived()
	if err != nil {
		t.Fatal(err)
	}
	// In the directory of their version; only the _Caddyfile suffix is
	// cut: "my.app", not "my"
	want := []Archived{{"blog", "blog.test", ArchivedPHP, "8.4"}, {"my.app", "my.app.test", ArchivedPHP, "8.4"}}
	if !slices.Equal(archived, want) {
		t.Errorf("archived = %v", archived)
	}

	restored, err := g.RestoreToVersion([]string{"my.app.test", "blog", "none"}, "8.5")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(restored, []string{"my.app.test", "blog.test"}) {
		t.Errorf("restored = %v", restored)
	}
	if read(t, filepath.Join(sites, "php-8.5", "my.app_Caddyfile")) != "http://my.app.test {\n}\n" {
		t.Error("archive not replaced on archive")
	}
	if !exists(filepath.Join(sites, "archive", "blog_Caddyfile")) {
		t.Error("the archive of an earlier release was touched")
	}

	want2 := []string{
		"info: Moved my.app_Caddyfile from PHP 8.3 to PHP 8.4",
		"info: Moved blog_Caddyfile from PHP 8.3 to PHP 8.4",
		"warning: Caddyfile for none.test not found",
		"info: Archived my.app_Caddyfile",
		"info: Archived blog_Caddyfile",
		"warning: Caddyfile for none.test not found, skipping archive",
		"info: Restored my.app_Caddyfile (PHP 8.5)",
		"info: Restored blog_Caddyfile (PHP 8.5)",
		"warning: Archived Caddyfile for 'none' not found, skipping",
	}
	if !slices.Equal(log.lines, want2) {
		t.Errorf("log =\n%s", strings.Join(log.lines, "\n"))
	}
}

func TestExtractDomain(t *testing.T) {
	dir := t.TempDir()
	for content, want := range map[string]string{
		"https://a.test {\n":    "a.test",
		"  b.test{\n":           "b.test",
		"# comment\nc.test {\n": "",
		"":                      "",
	} {
		p := filepath.Join(dir, "f")
		write(t, p, content)
		if got := extractDomain(p); got != want {
			t.Errorf("extractDomain(%q) = %q, want %q", content, got, want)
		}
	}
	if got := extractDomain(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("missing file: %q", got)
	}
}

// A static host's site file is imported by the main Caddyfile, unless it
// is missing: Caddy would refuse to start.
func TestStaticSitesImportedByMain(t *testing.T) {
	dataDir, caddyDir := newCaddyDir(t)
	g := New(caddyDir, dataDir, &memLog{})
	if HasStaticSites(caddyDir) {
		t.Error("static sites before any")
	}
	site := store.StaticHost{Domain: "site.test", Root: "site"}
	if err := g.GenerateStatic([]store.StaticHost{site}); err != nil {
		t.Fatal(err)
	}
	if !HasStaticSites(caddyDir) {
		t.Error("static site not found")
	}
	err := WriteMain(caddyDir, Main{Statics: []store.StaticHost{site, {Domain: "gone.test", Root: "gone"}}})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(caddyDir, MainName))
	if !strings.Contains(got, "import "+StaticMount+"/site_Caddyfile\n") || strings.Contains(got, "gone") {
		t.Errorf("main Caddyfile:\n%s", got)
	}
	if err := g.ArchiveStatic([]string{"site.test"}); err != nil {
		t.Fatal(err)
	}
	if HasStaticSites(caddyDir) || !exists(filepath.Join(g.StaticArchiveDir(), "site_Caddyfile")) {
		t.Error("static site not archived")
	}
}

// A static site keeps its TLS line (the reverse proxy serves it) and has
// the SPA fallback only with --spa.
func TestStaticSite(t *testing.T) {
	spa := staticSite(store.StaticHost{Domain: "front.test", Root: "front/dist", SPA: true})
	for _, line := range []string{
		"front.test {\n", "\ttls /certs/front.test.pem /certs/front.test-key.pem\n",
		"\troot * /{$CUSTOM_PATH}/front/dist/\n", "\ttry_files {path} /index.html\n\tfile_server\n}\n",
	} {
		if !strings.Contains(spa, line) {
			t.Errorf("missing %q in:\n%s", line, spa)
		}
	}
	plain := staticSite(store.StaticHost{Domain: "site.test", Root: "."})
	if !strings.Contains(plain, "\troot * /{$CUSTOM_PATH}/\n") || !strings.Contains(plain, "\t# try_files") ||
		strings.Contains(plain, "\ttry_files") {
		t.Errorf("plain site:\n%s", plain)
	}
}

// The reverse proxy's standard Caddy image has no Brotli encoder: a static
// site with "encode br" makes Caddy refuse to start. New files never have
// it, and existing ones lose it on the next generation, the rest kept.
func TestStaticSiteWithoutBrotli(t *testing.T) {
	if site := staticSite(store.StaticHost{Domain: "site.test"}); !strings.Contains(site, "\tencode zstd gzip\n") {
		t.Errorf("new static site:\n%s", site)
	}

	dataDir, caddyDir := newCaddyDir(t)
	g := New(caddyDir, dataDir, &memLog{})
	path := filepath.Join(g.StaticDir(), "site_Caddyfile")
	if err := os.MkdirAll(g.StaticDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, path, "site.test {\n\troot * /srv/\n\tencode br gzip\n\t# kept: br\n\tfile_server\n}\n")
	if err := g.GenerateStatic([]store.StaticHost{{Domain: "site.test"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, path), "site.test {\n\troot * /srv/\n\tencode gzip\n\t# kept: br\n\tfile_server\n}\n"; got != want {
		t.Errorf("repaired static site:\n%s\nwant:\n%s", got, want)
	}
}

// --root replaces the template's root in a new PHP site file only.
func TestGenerateForVersionRoot(t *testing.T) {
	dataDir, caddyDir := newCaddyDir(t)
	log := &memLog{}
	g := New(caddyDir, dataDir, log)
	if err := g.GenerateForVersionRoot([]string{"api.test"}, "8.4", "mono/apps/api/public"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(caddyDir, "sites", "php-8.4", "api_Caddyfile")
	got := read(t, path)
	if !strings.Contains(got, "\troot * /{$CUSTOM_PATH}/mono/apps/api/public/\n") || strings.Contains(got, "api/public/\n\troot") {
		t.Errorf("site file:\n%s", got)
	}
	if want := golden(t, "site"); strings.Count(got, "\n") != strings.Count(want, "\n") {
		t.Error("more than the root line changed")
	}
	if err := g.GenerateForVersionRoot([]string{"api.test"}, "8.4", "other"); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != got || !strings.HasPrefix(log.lines[len(log.lines)-2], "warning: ") {
		t.Errorf("existing site file changed or no warning: %v", log.lines)
	}
}

// A static host comes back with the root and fallback of its site file.
func TestRestoreStatic(t *testing.T) {
	caddyDir := t.TempDir()
	g := New(caddyDir, caddyDir, &memLog{})
	hosts := []store.StaticHost{{Domain: "front.test", Root: "front/dist", SPA: true}, {Domain: "site.test", Root: "."}}
	if err := g.GenerateStatic(hosts); err != nil {
		t.Fatal(err)
	}
	if err := g.ArchiveStatic([]string{"front.test", "site.test"}); err != nil {
		t.Fatal(err)
	}
	archived, err := g.ListArchived()
	if err != nil {
		t.Fatal(err)
	}
	if want := []Archived{{"front", "front.test", ArchivedStatic, ""}, {"site", "site.test", ArchivedStatic, ""}}; !slices.Equal(archived, want) {
		t.Errorf("archived = %v", archived)
	}
	if peek := g.ArchivedStatic([]string{"front.test"}); !slices.Equal(peek, hosts[:1]) || !exists(filepath.Join(g.StaticArchiveDir(), "front_Caddyfile")) {
		t.Errorf("peek = %v, or the file moved", peek)
	}
	restored, err := g.RestoreStatic([]string{"front.test", "site", "none.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(restored, hosts) {
		t.Errorf("restored = %v", restored)
	}
	if !exists(filepath.Join(g.StaticDir(), "front_Caddyfile")) || exists(filepath.Join(g.StaticArchiveDir(), "front_Caddyfile")) {
		t.Error("site file not moved back")
	}
}

// The PHP container mounts its sites directory read-write: a link planted
// there, even dangling, is replaced by the new site file, never written
// through.
func TestGenerateForVersionReplacesPlantedLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	dataDir, caddyDir := newCaddyDir(t)
	log := &memLog{}
	g := New(caddyDir, dataDir, log)
	target := filepath.Join(t.TempDir(), "created")
	path := filepath.Join(g.SitesDir, "php-8.4", "app_Caddyfile")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := g.GenerateForVersion([]string{"app.test"}, "8.4"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("written through the link")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || !strings.HasPrefix(read(t, path), "http://app.test {") {
		t.Errorf("link not replaced by the site file: %v", err)
	}
	if !strings.HasPrefix(log.lines[0], "warning: ") {
		t.Errorf("no warning: %v", log.lines)
	}
}

// Site code can rewrite an archived site file through the container's
// mount: a restore registers the name asked, or <simple>.test, never an
// address that is not a domain of that simple name.
func TestRestoreIgnoresRewrittenAddress(t *testing.T) {
	caddyDir := t.TempDir()
	log := &memLog{}
	g := New(caddyDir, caddyDir, log)
	archive := filepath.Join(g.ArchiveDir(), "php-8.4")
	for name, address := range map[string]string{
		"blog": "-cert-file=/x", "shop": "other.test", "app": "evil.test", "good": "good.dev",
	} {
		write(t, filepath.Join(archive, name+suffix), "http://"+address+" {\n}\n")
	}
	restored, err := g.RestoreToVersion([]string{"blog", "shop", "app.test", "good", "*", "../php-8.4/x"}, "8.5")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"blog.test", "shop.test", "app.test", "good.dev"}; !slices.Equal(restored, want) {
		t.Errorf("restored = %v, want %v", restored, want)
	}

	// A static host's root is checked too
	write(t, filepath.Join(g.StaticArchiveDir(), "front"+suffix), "front.test {\n\troot * /{$CUSTOM_PATH}/../../etc/\n}\n")
	if hosts := g.ArchivedStatic([]string{"front"}); len(hosts) != 0 {
		t.Errorf("static hosts = %v", hosts)
	}
}

// A proxy host refusing WebSocket answers the upgrade requests 403; the
// others forward them (Caddy does by default).
func TestWriteMainNoWebsocket(t *testing.T) {
	caddyDir := t.TempDir()
	err := WriteMain(caddyDir, Main{Proxies: []store.Proxy{
		{Domain: "api.test", Target: "127.0.0.1:8006", NoWebsocket: true}, {Domain: "ws.test", Target: "127.0.0.1:7000"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(caddyDir, MainName))
	want := "api.test {\n" +
		"\ttls /certs/api.test.pem /certs/api.test-key.pem\n" +
		"\t@websocket {\n\t\theader Connection *Upgrade*\n\t\theader Upgrade websocket\n\t}\n" +
		"\trespond @websocket \"WebSocket connections are disabled for this host\" 403\n" +
		"\treverse_proxy 127.0.0.1:8006\n"
	if !strings.Contains(got, want) || strings.Count(got, "@websocket {") != 1 {
		t.Errorf("got:\n%s", got)
	}
}
