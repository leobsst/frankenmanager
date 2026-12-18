package clones

import (
	"regexp"
	"strings"
)

// dotenv is the content of a .env file, edited in place: the comments, the
// order, the quotes and the line endings are kept.
type dotenv struct{ lines []string }

// assignmentRe matches the start of `KEY=value`, export allowed.
var assignmentRe = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)[ \t]*=[ \t]*`)

// assignment is a variable of a file: before and after are what surrounds
// its value on its line (key, quotes, comment).
type assignment struct {
	line          int
	key, value    string
	before, after string
	// multiline is a quoted value that goes on the next lines: left alone
	multiline bool
}

func parseDotenv(content string) *dotenv { return &dotenv{strings.Split(content, "\n")} }

func (d *dotenv) String() string { return strings.Join(d.lines, "\n") }

// assignments returns the variables, in order. The lines a quoted value goes
// on are not read as variables.
func (d *dotenv) assignments() []assignment {
	var out []assignment
	for i := 0; i < len(d.lines); i++ {
		line := d.lines[i]
		m := assignmentRe.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		a := assignment{line: i, key: line[m[2]:m[3]], before: line[:m[1]]}
		rest := line[m[1]:]
		if rest == "" || rest[0] != '"' && rest[0] != '\'' {
			end := len(strings.TrimRight(rest, " \t\r"))
			if c := strings.Index(rest, " #"); c >= 0 {
				end = len(strings.TrimRight(rest[:c], " \t"))
			}
			if strings.HasPrefix(rest, "#") {
				end = 0
			}
			a.value, a.after = rest[:end], rest[end:]
			out = append(out, a)
			continue
		}
		quote := rest[0]
		if end := closingQuote(rest[1:], quote); end >= 0 {
			a.before += rest[:1]
			a.value, a.after = rest[1:1+end], rest[1+end:]
			out = append(out, a)
			continue
		}
		a.multiline = true
		out = append(out, a)
		for i++; i < len(d.lines) && closingQuote(d.lines[i], quote) < 0; i++ {
		}
	}
	return out
}

// closingQuote returns the index of the quote that ends s, -1 when none does.
func closingQuote(s string, quote byte) int {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && quote == '"':
			i++
		case s[i] == quote:
			return i
		}
	}
	return -1
}

// get returns the value of a variable and whether the file has it. The first
// one counts when it is there twice, as in the usual libraries.
func (d *dotenv) get(key string) (string, bool) {
	for _, a := range d.assignments() {
		if a.key == key && !a.multiline {
			return a.value, true
		}
	}
	return "", false
}

// edit replaces the values of the file with those fn returns.
func (d *dotenv) edit(fn func(key, value string) string) {
	for _, a := range d.assignments() {
		if a.multiline {
			continue
		}
		if v := fn(a.key, a.value); v != a.value {
			d.lines[a.line] = a.before + v + a.after
		}
	}
}

// set changes a variable wherever the file sets it, and reports whether it
// does.
func (d *dotenv) set(key, value string) bool {
	_, found := d.get(key)
	d.edit(func(k, v string) string {
		if k == key {
			return value
		}
		return v
	})
	return found
}

// add appends variables to the file, after title as a comment.
func (d *dotenv) add(title string, vars [][2]string) {
	if len(vars) == 0 {
		return
	}
	eol := ""
	if len(d.lines) > 1 && strings.HasSuffix(d.lines[0], "\r") {
		eol = "\r"
	}
	// The content ends with a new line: its last item is empty
	last := len(d.lines) - 1
	if d.lines[last] == "" {
		d.lines = d.lines[:last]
	} else {
		d.lines[last] += eol
	}
	if len(d.lines) > 0 {
		d.lines = append(d.lines, eol)
	}
	d.lines = append(d.lines, "# "+title+eol)
	for _, v := range vars {
		d.lines = append(d.lines, v[0]+"="+v[1]+eol)
	}
	d.lines = append(d.lines, "")
}
