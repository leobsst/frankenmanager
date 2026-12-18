package secrets

import (
	"slices"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/dotenv"
)

// Whatever a secret holds, the application reads it back from the .env file.
func TestRenderValues(t *testing.T) {
	ref := Ref{"blog", "KEY"}
	for _, secret := range []string{
		"simple", "base64:aGk+/w==", "with space", "a#b", " #not a comment", "pa$$word", "it's", `say "hi"`, `back\slash\n`,
		`it's "$HOME" \n`, "-----BEGIN KEY-----\nabc\n-----END KEY-----",
	} {
		for _, template := range []string{"KEY=" + ref.String(), `KEY="` + ref.String() + `"`, "KEY='" + ref.String() + "' # why"} {
			out, err := Render("A=1\n"+template+"\nB=2\n", map[Ref]string{ref: secret})
			if err != nil {
				t.Errorf("%s with %q: %v", template, secret, err)
				continue
			}
			list := dotenv.Parse(out).Assignments()
			if len(list) != 3 || list[1].Value() != secret || list[2].Key != "B" {
				t.Errorf("%s with %q gives\n%s", template, secret, out)
			}
			if strings.HasSuffix(template, "# why") && !strings.Contains(out, " # why\n") {
				t.Errorf("comment lost:\n%s", out)
			}
		}
	}
}

func TestRenderInsideValue(t *testing.T) {
	values := map[Ref]string{{"shared", "DB"}: "p@ss", {"shared", "HARD"}: `a"b c`}
	for template, want := range map[string]string{
		"URL=mysql://root:fkm://shared/DB@127.0.0.1/blog?x=1&y=2": "URL=mysql://root:p@ss@127.0.0.1/blog?x=1&y=2",
		`A="${USER}:fkm://shared/HARD"`:                           `A="${USER}:a\"b c"`,
		"A=x-fkm://shared/HARD":                                   `A='x-a"b c'`,
		"# fkm://shared/UNKNOWN":                                  "# fkm://shared/UNKNOWN",
	} {
		if got, err := Render(template, values); err != nil || got != want {
			t.Errorf("Render(%s) = %s, %v, want %s", template, got, err, want)
		}
	}
	if got, err := Render("A=$USER-fkm://shared/HARD", values); err == nil {
		t.Errorf("a secret that breaks its value is written: %s", got)
	}
}

func TestReferences(t *testing.T) {
	refs, err := References("A=fkm://blog/X\nB=\"fkm://blog/X:fkm://shared/Y\"\n#C=fkm://blog/Z\n")
	if err != nil || !slices.Equal(refs, []Ref{{"blog", "X"}, {"shared", "Y"}}) {
		t.Errorf("references %v, %v", refs, err)
	}
	for _, bad := range []string{"A=fkm://blog", "A=fkm://Blog/X", "A=fkm:///X", "A=fkm://blog/1"} {
		if _, err := References(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

const laravelEnv = `APP_NAME=Blog
APP_KEY=base64:c2VjcmV0c2VjcmV0
APP_URL=https://blog.test
# DB_PASSWORD=old-password
DB_PASSWORD="p#ss word" # local
DATABASE_URL=mysql://root:p4ssw0rd@127.0.0.1/blog
REDIS_PASSWORD=null
MAIL_PASSWORD=
PUSHER_APP_KEY=app-key
VITE_PUSHER_APP_KEY="${PUSHER_APP_KEY}"
VITE_API_KEY=public
JWT_PRIVATE="-----BEGIN KEY-----
MIIEabcdef
-----END KEY-----"
LOG_LEVEL=debug
`

// Importing then writing the file again changes nothing for the application,
// and the template holds none of the secrets.
func TestImportRoundTrip(t *testing.T) {
	var names, clear []string
	values := map[Ref]string{}
	for _, c := range Candidates(laravelEnv) {
		names, clear = append(names, c.Name), append(clear, c.Value)
		values[Ref{"blog", c.Name}] = c.Value
	}
	if want := []string{"APP_KEY", "DB_PASSWORD", "DATABASE_URL", "PUSHER_APP_KEY", "JWT_PRIVATE"}; !slices.Equal(names, want) {
		t.Errorf("candidates %v, want %v", names, want)
	}
	template := Template(laravelEnv, "blog", names)
	if lines := Leaks(template, clear); len(lines) != 0 {
		t.Errorf("secrets left, lines %v of\n%s", lines, template)
	}
	if !strings.Contains(template, "DB_PASSWORD=fkm://blog/DB_PASSWORD # local\n") || strings.Contains(template, "MIIE") {
		t.Errorf("template\n%s", template)
	}
	out, err := Render(template, values)
	if err != nil {
		t.Fatal(err)
	}
	if c := Compare(laravelEnv, out); !c.None() {
		t.Errorf("changes %+v\n%s", c, out)
	}
	if lines := Leaks("A=1\n# was p#ss word\n", clear); !slices.Equal(lines, []int{2}) {
		t.Errorf("leak in a comment: %v", lines)
	}
}
