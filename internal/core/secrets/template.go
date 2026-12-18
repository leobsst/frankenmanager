package secrets

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/dotenv"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// TemplateSuffix ends the name of a template: .env.fkm gives .env.
const TemplateSuffix = ".fkm"

// refRe matches a reference, the whole value or a part of it
// (mysql://root:fkm://shared/DB_PASSWORD@127.0.0.1/blog).
var refRe = regexp.MustCompile(scheme + `(` + projectPattern + `)/(` + namePattern + `)`)

// References returns the secrets a template names, without duplicates. One
// that is malformed is an error rather than a value left as it is.
func References(template string) ([]Ref, error) {
	var refs []Ref
	for _, a := range dotenv.Parse(template).Assignments() {
		if strings.Contains(refRe.ReplaceAllString(a.Raw, ""), scheme) {
			return nil, i18n.Errorf("Invalid reference in %s: expected %s<project>/<NAME>.", a.Key, scheme)
		}
		for _, m := range refRe.FindAllStringSubmatch(a.Raw, -1) {
			if ref := (Ref{m[1], m[2]}); !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
	}
	return refs, nil
}

// Named returns the variables of a template whose value names a secret.
func Named(template string) []string {
	var names []string
	for _, a := range dotenv.Parse(template).Assignments() {
		if refRe.MatchString(a.Raw) {
			names = append(names, a.Key)
		}
	}
	return names
}

// Render returns the .env file of a template, values holding every secret it
// names.
func Render(template string, values map[Ref]string) (string, error) {
	f := dotenv.Parse(template)
	var failed error
	f.Rewrite(func(a dotenv.Assignment) (string, bool) {
		if !refRe.MatchString(a.Raw) {
			return "", false
		}
		text, err := render(a, values)
		if err != nil {
			failed = err
		}
		return text, err == nil
	})
	return f.String(), failed
}

// render returns the value of a, with its quotes.
func render(a dotenv.Assignment, values map[Ref]string) (string, error) {
	value := func(ref string) string {
		m := refRe.FindStringSubmatch(ref)
		return values[Ref{m[1], m[2]}]
	}
	quote := ""
	if a.Quote != 0 {
		quote = string(a.Quote)
	}
	plain, quotable := true, true
	for _, ref := range refRe.FindAllString(a.Raw, -1) {
		plain = plain && dotenv.Plain(value(ref))
		quotable = quotable && !strings.ContainsAny(value(ref), "'\n\r")
	}
	around := refRe.ReplaceAllString(a.Raw, "")
	switch {
	case plain || a.Quote == '\'' && quotable:
		return quote + refRe.ReplaceAllStringFunc(a.Raw, value) + quote, nil
	case !strings.ContainsAny(around, "$\\'\"`"):
		// Nothing else to interpret: the quotes are up to the secret
		return dotenv.Quote(refRe.ReplaceAllStringFunc(a.Raw, value)), nil
	case a.Quote == '"':
		return quote + refRe.ReplaceAllStringFunc(a.Raw, func(ref string) string { return dotenv.Escape(value(ref)) }) + quote, nil
	}
	return "", i18n.Errorf("The secret in %s needs quotes: put its value between double quotes in the template.", a.Key)
}

// Candidate is a variable of a .env file that may be a secret.
type Candidate struct{ Name, Value string }

// secretNameRe matches the names that usually are those of secrets, and
// urlPasswordRe the addresses that hold a password.
var (
	secretNameRe  = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|PASSPHRASE|SECRET|TOKEN|PRIVATE|CREDENTIAL|DSN|WEBHOOK|(^|_)(PASS|PWD|KEY|SALT|AUTH)$)`)
	publicNameRe  = regexp.MustCompile(`(?i)(^(VITE|MIX|NEXT_PUBLIC|NUXT_PUBLIC|REACT_APP|EXPO_PUBLIC)_|PUBLIC_KEY$)`)
	urlPasswordRe = regexp.MustCompile(`://[^/@\s]*:[^/@\s]+@`)
)

// Candidates returns the variables of a .env file that look like secrets.
func Candidates(content string) []Candidate {
	return pick(content, func(a dotenv.Assignment, value string) bool {
		return !publicNameRe.MatchString(a.Key) && secretNameRe.MatchString(a.Key) || urlPasswordRe.MatchString(value)
	})
}

// Pick returns variables of a .env file by name, and the names that have no
// value there.
func Pick(content string, names []string) (found []Candidate, missing []string) {
	found = pick(content, func(a dotenv.Assignment, _ string) bool { return slices.Contains(names, a.Key) })
	for _, n := range names {
		if !slices.ContainsFunc(found, func(c Candidate) bool { return c.Name == n }) {
			missing = append(missing, n)
		}
	}
	return found, missing
}

func pick(content string, keep func(a dotenv.Assignment, value string) bool) []Candidate {
	var out []Candidate
	for _, a := range dotenv.Parse(content).Assignments() {
		value := a.Value()
		switch strings.ToLower(value) {
		case "", "null", "true", "false":
			continue
		}
		if a.Quote != '\'' && strings.Contains(a.Raw, "${") || strings.Contains(a.Raw, scheme) {
			continue // the value of another variable, or a secret already
		}
		if slices.ContainsFunc(out, func(c Candidate) bool { return c.Name == a.Key }) {
			continue // twice: the first one counts
		}
		if keep(a, value) {
			out = append(out, Candidate{a.Key, value})
		}
	}
	return out
}

// Template returns content, a .env file or a template, with the variables
// names replaced by references to the secrets of project. Those it does not
// have are added.
func Template(content, project string, names []string) string {
	f := dotenv.Parse(content)
	found := map[string]bool{}
	f.Rewrite(func(a dotenv.Assignment) (string, bool) {
		if !slices.Contains(names, a.Key) {
			return "", false
		}
		found[a.Key] = true
		return Ref{project, a.Key}.String(), true
	})
	var added [][2]string
	for _, n := range names {
		if !found[n] {
			added = append(added, [2]string{n, Ref{project, n}.String()})
		}
	}
	f.Add(i18n.T("Secrets kept by FrankenManager"), added)
	return f.String()
}

// Changes is what a new .env file changes, by variable.
type Changes struct{ Added, Changed, Removed []string }

// None reports whether nothing changes.
func (c Changes) None() bool { return len(c.Added)+len(c.Changed)+len(c.Removed) == 0 }

// Compare returns what changes from a .env file to another.
func Compare(old, now string) Changes {
	read := func(content string) map[string]string {
		out := map[string]string{}
		for _, a := range dotenv.Parse(content).Assignments() {
			if _, ok := out[a.Key]; !ok {
				out[a.Key] = a.Value()
			}
		}
		return out
	}
	before, after := read(old), read(now)
	var c Changes
	for _, key := range slices.Sorted(maps.Keys(after)) {
		if v, ok := before[key]; !ok {
			c.Added = append(c.Added, key)
		} else if v != after[key] {
			c.Changed = append(c.Changed, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[key]; !ok {
			c.Removed = append(c.Removed, key)
		}
	}
	return c
}

// Leaks returns the lines of a template, from 1, where one of values is still
// in clear: in a comment, or in another variable. The short ones, which could
// be anything, are not looked for.
func Leaks(template string, values []string) []int {
	const minLen = 8
	var parts []string
	for _, v := range values {
		for part := range strings.SplitSeq(v, "\n") {
			if part = strings.TrimSpace(part); len(part) >= minLen {
				parts = append(parts, part)
			}
		}
	}
	var lines []int
	for i, line := range strings.Split(template, "\n") {
		if slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(line, p) }) {
			lines = append(lines, i+1)
		}
	}
	return lines
}
