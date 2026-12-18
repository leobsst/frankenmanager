package clones

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/dotenv"
	"github.com/leobsst/frankenmanager/internal/core/env"
)

func testProject() project {
	return project{
		env:        env.FromMap(map[string]string{"DB_ENGINES": "mariadb,mysql,postgresql"}),
		sourceHost: "blog.test", host: "blog-x.test", suffix: "x",
		sourceTop: filepath.FromSlash("/p/blog"), top: filepath.FromSlash("/p/blog-x"), dir: filepath.FromSlash("/p/blog-x"),
		served: true,
	}
}

func adaptOne(p project, content string) (string, adapted) {
	f := dotenv.Parse(content)
	res := p.adapt(map[string]*dotenv.File{envFile: f})
	return f.String(), res
}

func TestReplaceHost(t *testing.T) {
	for in, want := range map[string]string{
		"https://blog.test":             "https://blog-x.test",
		"https://blog.test:8443/a?b=c":  "https://blog-x.test:8443/a?b=c",
		"blog.test,localhost,blog.test": "blog-x.test,localhost,blog-x.test",
		".blog.test":                    ".blog-x.test",
		// Other hosts, and e-mail addresses
		"https://api.blog.test": "https://api.blog.test",
		"https://myblog.test":   "https://myblog.test",
		"my-blog.test":          "my-blog.test",
		"blog.test.example.com": "blog.test.example.com",
		"hello@blog.test":       "hello@blog.test",
	} {
		if got := replaceHost(in, "blog.test", "blog-x.test"); got != want {
			t.Errorf("replaceHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// Only what tells the clone from its source changes: the comments, quotes,
// order and multi-line values stay.
func TestAdaptLaravel(t *testing.T) {
	p := testProject()
	p.laravel = true
	got, res := adaptOne(p, `# App
APP_NAME="My Blog"
APP_URL="https://blog.test" # public
export SESSION_DOMAIN=.blog.test

DB_CONNECTION=mariadb
DB_HOST=127.0.0.1
DB_DATABASE=blog
DB_USERNAME=blogger
DB_PASSWORD='p#ss=blog'
KEY="-----BEGIN
DB_DATABASE=not-a-variable
-----END"
CACHE_PREFIX=
`)
	want := `# App
APP_NAME="My Blog"
APP_URL="https://blog-x.test" # public
export SESSION_DOMAIN=.blog-x.test

DB_CONNECTION=mariadb
DB_HOST=127.0.0.1
DB_DATABASE=blog_x
DB_USERNAME=blogger
DB_PASSWORD='p#ss=blog'
KEY="-----BEGIN
DB_DATABASE=not-a-variable
-----END"
CACHE_PREFIX=blog_x_cache_

# Added by FrankenManager for this clone
REDIS_PREFIX=blog_x_database_
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if !slices.Equal(res.databases, []database{{"mariadb", "blog_x", "blogger"}}) || len(res.warnings) != 0 {
		t.Errorf("%+v", res)
	}
}

func TestAdaptDatabase(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
		db       database
	}{
		"container":    {"DB_CONNECTION=mysql\nDB_HOST=franken_mysql\nDB_DATABASE=a", "DB_DATABASE=a_x", database{"mysql", "a_x", ""}},
		"port":         {"DB_CONNECTION=mysql\nDB_PORT=3307\nDB_DATABASE=a", "DB_DATABASE=a_x", database{"mysql", "a_x", ""}},
		"default port": {"DB_CONNECTION=pgsql\nDB_DATABASE=my-app", "DB_DATABASE=my_app_x", database{"postgresql", "my_app_x", ""}},
		"address": {`DATABASE_URL="postgresql://me:p%40ss@127.0.0.1:5432/app?schema=public"`,
			`DATABASE_URL="postgresql://me:p%40ss@127.0.0.1:5432/app_x?schema=public"`, database{"postgresql", "app_x", "me"}},
	} {
		got, res := adaptOne(testProject(), tc.in)
		if !strings.Contains(got, tc.want) || !slices.Equal(res.databases, []database{tc.db}) {
			t.Errorf("%s: %+v\n%s", name, res, got)
		}
	}
}

// The clone never keeps the database of its source by mistake: on a server
// FrankenManager does not run, it gets a name that does not exist yet.
func TestAdaptRemoteDatabase(t *testing.T) {
	for _, in := range []string{
		"DB_CONNECTION=mysql\nDB_HOST=db.example.com\nDB_DATABASE=app",
		"DATABASE_URL=mysql://u:p@db.example.com/app",
		"DB_CONNECTION=mysql\nDB_PORT=4406\nDB_DATABASE=app",
	} {
		got, res := adaptOne(testProject(), in)
		if !strings.HasSuffix(got, "app_x") || len(res.databases) != 0 || len(res.warnings) != 1 {
			t.Errorf("%+v\n%s", res, got)
		}
	}

	p := testProject()
	p.sameDatabase = true
	const in = "DB_CONNECTION=mysql\nDB_HOST=db.example.com\nDB_DATABASE=app"
	if got, res := adaptOne(p, in); got != in || len(res.warnings) != 0 {
		t.Errorf("--same-database: %+v\n%s", res, got)
	}
}

func TestAdaptSQLite(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("POSIX paths")
	}
	p := testProject()
	p.laravel = true
	if _, res := adaptOne(p, "DB_CONNECTION=sqlite\n"); !slices.Equal(res.files, []string{"/p/blog-x/database/database.sqlite"}) {
		t.Errorf("default file: %+v", res)
	}
	got, res := adaptOne(p, "DB_CONNECTION=sqlite\nDB_DATABASE=/p/blog/storage/db.sqlite\n")
	if !strings.Contains(got, "DB_DATABASE=/p/blog-x/storage/db.sqlite\n") || !slices.Equal(res.files, []string{"/p/blog-x/storage/db.sqlite"}) {
		t.Errorf("file of the source: %+v\n%s", res, got)
	}
	if _, res := adaptOne(p, "DB_CONNECTION=sqlite\nDB_DATABASE=/elsewhere/db.sqlite\n"); len(res.files) != 0 || len(res.warnings) != 1 {
		t.Errorf("shared file: %+v", res)
	}
}
