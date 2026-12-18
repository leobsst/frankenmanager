// Package dotenv edits .env files in place: the comments, the order, the
// quotes and the line endings are kept.
package dotenv

import (
	"regexp"
	"slices"
	"strings"
)

// File is the content of a .env file.
type File struct{ lines []string }

// assignmentRe matches the start of `KEY=value`, export allowed.
var assignmentRe = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)[ \t]*=[ \t]*`)

// Assignment is a variable of a file.
type Assignment struct {
	Key string
	// Raw is the value as written, between its quotes when it has some (see
	// Value)
	Raw string
	// Quote is the quote around the value, 0 for none
	Quote byte
	// Multiline is a quoted value that goes on the next lines, closed or not
	Multiline bool
	closed    bool
	// line and end are its first and last lines; before and after are what
	// surrounds the value and its quotes on them
	line, end     int
	before, after string
}

// Parse reads the content of a .env file.
func Parse(content string) *File { return &File{strings.Split(content, "\n")} }

func (f *File) String() string { return strings.Join(f.lines, "\n") }

// Assignments returns the variables, in order. The lines a quoted value goes
// on are not read as variables.
func (f *File) Assignments() []Assignment {
	var out []Assignment
	for i := 0; i < len(f.lines); i++ {
		line := f.lines[i]
		m := assignmentRe.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		a := Assignment{line: i, end: i, Key: line[m[2]:m[3]], before: line[:m[1]], closed: true}
		rest := line[m[1]:]
		if rest == "" || rest[0] != '"' && rest[0] != '\'' {
			end := len(strings.TrimRight(rest, " \t\r"))
			if c := strings.Index(rest, " #"); c >= 0 {
				end = len(strings.TrimRight(rest[:c], " \t"))
			}
			if strings.HasPrefix(rest, "#") {
				end = 0
			}
			a.Raw, a.after = rest[:end], rest[end:]
			out = append(out, a)
			continue
		}
		a.Quote, rest = rest[0], rest[1:]
		end := closingQuote(rest, a.Quote)
		var raw strings.Builder
		for end < 0 && i+1 < len(f.lines) {
			raw.WriteString(rest + "\n")
			a.Multiline = true
			i++
			rest = f.lines[i]
			end = closingQuote(rest, a.Quote)
		}
		if a.end = i; end < 0 {
			a.closed, a.Multiline = false, true
			a.Raw = raw.String() + rest
		} else {
			a.Raw, a.after = raw.String()+rest[:end], rest[end+1:]
		}
		out = append(out, a)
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

// Value returns the value an application reads, variables it names left as
// they are.
func (a Assignment) Value() string {
	raw := strings.ReplaceAll(a.Raw, "\r\n", "\n")
	if a.Quote != '"' {
		return raw
	}
	return unescaper.Replace(raw)
}

var (
	unescaper = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`, `\n`, "\n", `\r`, "\r", `\t`, "\t")
	escaper   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`, "\r", `\r`)
	plainRe   = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=-]*$`)
)

// Plain reports whether a value can be written as it is anywhere, with or
// without quotes.
func Plain(value string) bool { return plainRe.MatchString(value) }

// Escape returns a value as written between double quotes.
func Escape(value string) string { return escaper.Replace(value) }

// Quote returns a value as written in a .env file, in the form the most
// libraries read the same way.
func Quote(value string) string {
	switch {
	case Plain(value):
		return value
	case !strings.ContainsAny(value, "'\n\r"):
		return "'" + value + "'" // nothing is special there
	}
	return `"` + Escape(value) + `"`
}

// Get returns a value as written and whether the file has it. The first one
// counts when it is there twice, as in the usual libraries.
func (f *File) Get(key string) (string, bool) {
	for _, a := range f.Assignments() {
		if a.Key == key && !a.Multiline {
			return a.Raw, true
		}
	}
	return "", false
}

// Rewrite replaces the values of the file, quotes included, with those fn
// returns; it leaves those it returns false for.
func (f *File) Rewrite(fn func(a Assignment) (string, bool)) {
	list := f.Assignments()
	for _, a := range slices.Backward(list) { // the lines of the others do not move
		if text, ok := fn(a); ok && a.closed {
			f.lines = slices.Replace(f.lines, a.line, a.end+1, a.before+text+a.after)
		}
	}
}

// Edit replaces the values of the file, as written, with those fn returns.
// The ones on several lines are left alone.
func (f *File) Edit(fn func(key, value string) string) {
	now := map[int]string{}
	for _, a := range f.Assignments() { // fn is called in order
		if !a.Multiline {
			now[a.line] = fn(a.Key, a.Raw)
		}
	}
	f.Rewrite(func(a Assignment) (string, bool) {
		v, ok := now[a.line]
		if a.Quote != 0 {
			v = string(a.Quote) + v + string(a.Quote)
		}
		return v, ok
	})
}

// Set changes a variable wherever the file sets it, and reports whether it
// does.
func (f *File) Set(key, value string) bool {
	_, found := f.Get(key)
	f.Edit(func(k, v string) string {
		if k == key {
			return value
		}
		return v
	})
	return found
}

// Add appends variables to the file, after title as a comment.
func (f *File) Add(title string, vars [][2]string) {
	if len(vars) == 0 {
		return
	}
	eol := ""
	if len(f.lines) > 1 && strings.HasSuffix(f.lines[0], "\r") {
		eol = "\r"
	}
	// The content ends with a new line: its last item is empty
	last := len(f.lines) - 1
	if f.lines[last] == "" {
		f.lines = f.lines[:last]
	} else {
		f.lines[last] += eol
	}
	if len(f.lines) > 0 {
		f.lines = append(f.lines, eol)
	}
	f.lines = append(f.lines, "# "+title+eol)
	for _, v := range vars {
		f.lines = append(f.lines, v[0]+"="+v[1]+eol)
	}
	f.lines = append(f.lines, "")
}
