// Package s3policy reads, checks and evaluates the S3 bucket policies of
// FrankenManager: the JSON format of AWS, for the anonymous requests only
// (the signed ones are Garage's to allow, with its access keys).
//
// The supported subset: Effect Allow or Deny, Principal "*" (or
// {"AWS": "*"}), Action and Resource with the * and ? wildcards. The
// elements FrankenManager cannot evaluate (Condition, NotPrincipal,
// NotAction, NotResource, another principal) are refused rather than
// ignored, so that a policy never grants more than it says.
//
// It only uses the standard library: the S3 ACL gateway (cmd/s3gateway)
// is built from its embedded sources.
package s3policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// FileName is the policy of a bucket, in its directory of the ACL store.
// The leading dot keeps it apart from the public object markers.
const FileName = ".policy.json"

// MaxSize is the largest policy, as on AWS.
const MaxSize = 20 << 10

// Version is the policy language version written by FrankenManager.
const Version = "2012-10-17"

// arnPrefix starts the resources of S3.
const arnPrefix = "arn:aws:s3:::"

// The actions FrankenManager evaluates for the anonymous requests: the
// other ones (writes, configuration) stay denied to them.
const (
	GetObject  = "s3:GetObject"
	ListBucket = "s3:ListBucket"
)

// Effect is the outcome of a policy for a request.
type Effect int

const (
	// None: no statement applies, the ACLs decide.
	None Effect = iota
	Allow
	Deny
)

// Policy is a bucket policy.
type Policy struct {
	Version   string      `json:"Version,omitempty"`
	ID        string      `json:"Id,omitempty"`
	Statement []Statement `json:"Statement"`
}

// Statement is a statement of a policy. Its principal is always "*".
type Statement struct {
	Sid       string `json:"Sid,omitempty"`
	Effect    string `json:"Effect"`
	Principal string `json:"Principal"`
	Action    List   `json:"Action"`
	Resource  List   `json:"Resource"`
}

// List is a string or an array of strings in the JSON; a single value is
// written as a string.
type List []string

// UnmarshalJSON reads a string or an array of strings.
func (l *List) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*l = List{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return errors.New("expected a string or an array of strings")
	}
	*l = many
	return nil
}

// MarshalJSON writes one value as a string, several as an array.
func (l List) MarshalJSON() ([]byte, error) {
	if len(l) == 1 {
		return json.Marshal(l[0])
	}
	return json.Marshal([]string(l))
}

// Error is a policy FrankenManager refuses.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errorf(format string, args ...any) error { return &Error{Msg: fmt.Sprintf(format, args...)} }

// rawStatement is a statement as written, with the elements refused.
type rawStatement struct {
	Sid          string          `json:"Sid"`
	Effect       string          `json:"Effect"`
	Principal    json.RawMessage `json:"Principal"`
	NotPrincipal json.RawMessage `json:"NotPrincipal"`
	Action       List            `json:"Action"`
	NotAction    json.RawMessage `json:"NotAction"`
	Resource     List            `json:"Resource"`
	NotResource  json.RawMessage `json:"NotResource"`
	Condition    json.RawMessage `json:"Condition"`
}

// Parse reads and checks the policy of bucket.
func Parse(data []byte, bucket string) (Policy, error) {
	if len(data) > MaxSize {
		return Policy{}, errorf("the policy exceeds %d bytes", MaxSize)
	}
	var raw struct {
		Version   string          `json:"Version"`
		ID        string          `json:"Id"`
		Statement json.RawMessage `json:"Statement"`
	}
	if err := decode(data, &raw); err != nil {
		return Policy{}, err
	}
	switch raw.Version {
	case "", "2012-10-17", "2008-10-17":
	default:
		return Policy{}, errorf("unknown policy Version %q (2012-10-17 expected)", raw.Version)
	}
	var statements []rawStatement
	body := bytes.TrimSpace(raw.Statement)
	switch {
	case len(body) == 0 || bytes.Equal(body, []byte("null")):
	case body[0] == '{':
		var s rawStatement
		if err := decode(body, &s); err != nil {
			return Policy{}, err
		}
		statements = []rawStatement{s}
	default:
		var list []json.RawMessage
		if err := json.Unmarshal(body, &list); err != nil {
			return Policy{}, errorf("Statement must be an object or an array of objects")
		}
		for _, item := range list {
			var s rawStatement
			if err := decode(item, &s); err != nil {
				return Policy{}, err
			}
			statements = append(statements, s)
		}
	}
	if len(statements) == 0 {
		return Policy{}, errorf("the policy has no Statement")
	}
	p := Policy{Version: raw.Version, ID: raw.ID}
	for i, s := range statements {
		st, err := check(s, bucket)
		if err != nil {
			return Policy{}, errorf("statement %d: %s", i+1, err)
		}
		p.Statement = append(p.Statement, st)
	}
	return p, nil
}

// decode reads JSON into v, refusing the unknown fields and what follows
// the value.
func decode(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errorf("malformed policy: %s", strings.TrimPrefix(err.Error(), "json: "))
	}
	if d.More() {
		return errorf("malformed policy: data after the JSON value")
	}
	return nil
}

// check checks a statement and returns it normalized.
func check(s rawStatement, bucket string) (Statement, error) {
	for name, v := range map[string]json.RawMessage{
		"Condition": s.Condition, "NotPrincipal": s.NotPrincipal, "NotAction": s.NotAction, "NotResource": s.NotResource,
	} {
		if v != nil {
			return Statement{}, fmt.Errorf("%s is not supported", name)
		}
	}
	if s.Effect != "Allow" && s.Effect != "Deny" {
		return Statement{}, fmt.Errorf("Effect must be Allow or Deny, not %q", s.Effect)
	}
	if !anonymous(s.Principal) {
		return Statement{}, errors.New(`only the anonymous principal "*" is supported`)
	}
	if len(s.Action) == 0 {
		return Statement{}, errors.New("no Action")
	}
	for _, a := range s.Action {
		if a != "*" && !validAction(a) {
			return Statement{}, fmt.Errorf("invalid Action %q (s3:<action> expected)", a)
		}
	}
	if len(s.Resource) == 0 {
		return Statement{}, errors.New("no Resource")
	}
	for _, r := range s.Resource {
		rest, ok := strings.CutPrefix(r, arnPrefix)
		name, _, _ := strings.Cut(rest, "/")
		if !ok || name != bucket {
			return Statement{}, fmt.Errorf("invalid Resource %q (%s%s or %s%s/<key> expected)", r, arnPrefix, bucket, arnPrefix, bucket)
		}
	}
	return Statement{Sid: s.Sid, Effect: s.Effect, Principal: "*", Action: s.Action, Resource: s.Resource}, nil
}

// anonymous reports whether a principal is everyone: "*", {"AWS": "*"}
// or {"AWS": ["*"]}.
func anonymous(raw json.RawMessage) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == "*"
	}
	var m map[string]List
	if json.Unmarshal(raw, &m) != nil || len(m) != 1 {
		return false
	}
	aws, ok := m["AWS"]
	return ok && len(aws) == 1 && aws[0] == "*"
}

// validAction reports whether a is s3:<name>, wildcards allowed.
func validAction(a string) bool {
	name, ok := strings.CutPrefix(strings.ToLower(a), "s3:")
	if !ok || name == "" {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && c != '*' && c != '?' {
			return false
		}
	}
	return true
}

// Marshal writes the policy as indented JSON.
func (p Policy) Marshal() ([]byte, error) {
	if p.Version == "" {
		p.Version = Version
	}
	return json.MarshalIndent(p, "", "  ")
}

// BucketARN is the resource of a bucket (s3:ListBucket).
func BucketARN(bucket string) string { return arnPrefix + bucket }

// ObjectARN is the resource of an object (s3:GetObject).
func ObjectARN(bucket, key string) string { return arnPrefix + bucket + "/" + key }

// FolderResource is the resource of every object under prefix.
func FolderResource(bucket, prefix string) string { return ObjectARN(bucket, prefix) + "*" }

// Eval returns the effect of the policy on an anonymous request: Deny
// when a Deny statement matches, else Allow when an Allow one does.
func (p Policy) Eval(action, resource string) Effect {
	effect := None
	for _, s := range p.Statement {
		if !s.matchesAction(action) || !anyMatch(s.Resource, resource, match) {
			continue
		}
		if s.Effect == "Deny" {
			return Deny
		}
		effect = Allow
	}
	return effect
}

// matchesAction reports whether the statement names action, case
// ignored.
func (s Statement) matchesAction(action string) bool {
	action = strings.ToLower(action)
	for _, a := range s.Action {
		if match(strings.ToLower(a), action) {
			return true
		}
	}
	return false
}

func anyMatch(patterns []string, s string, fn func(pattern, s string) bool) bool {
	for _, p := range patterns {
		if fn(p, s) {
			return true
		}
	}
	return false
}

// FolderPublic reports whether everyone reads every object under prefix
// (its own rule or a broader one), no Deny reaching into it.
func (p Policy) FolderPublic(bucket, prefix string) bool {
	under := ObjectARN(bucket, prefix)
	allowed := false
	for _, s := range p.Statement {
		if !s.matchesAction(GetObject) {
			continue
		}
		if s.Effect == "Deny" && anyMatch(s.Resource, under, mayMatchUnder) {
			return false
		}
		if s.Effect == "Allow" && anyMatch(s.Resource, under, coversUnder) {
			allowed = true
		}
	}
	return allowed
}

// HasFolderRule reports whether the policy has the rule of
// SetFolderPublic for prefix: an Allow of s3:GetObject on prefix*.
func (p Policy) HasFolderRule(bucket, prefix string) bool {
	resource := FolderResource(bucket, prefix)
	for _, s := range p.Statement {
		if s.Effect == "Allow" && s.matchesAction(GetObject) && anyMatch(s.Resource, resource, equal) {
			return true
		}
	}
	return false
}

func equal(a, b string) bool { return a == b }

// SetFolderPublic adds the rule that lets everyone read the objects under
// prefix, or removes it (the resource prefix* from the Allow statements
// of s3:GetObject, the statements left without resource with it). A
// broader rule may still make the folder public: see FolderPublic.
func (p *Policy) SetFolderPublic(bucket, prefix string, public bool) {
	resource := FolderResource(bucket, prefix)
	if public {
		if !p.HasFolderRule(bucket, prefix) {
			p.Statement = append(p.Statement, Statement{
				Effect: "Allow", Principal: "*", Action: List{GetObject}, Resource: List{resource},
			})
		}
		return
	}
	kept := p.Statement[:0]
	for _, s := range p.Statement {
		if s.Effect == "Allow" && s.matchesAction(GetObject) {
			var resources List
			for _, r := range s.Resource {
				if r != resource {
					resources = append(resources, r)
				}
			}
			if len(resources) == 0 {
				continue
			}
			s.Resource = resources
		}
		kept = append(kept, s)
	}
	p.Statement = kept
}

// match reports whether s matches pattern, where * matches any run of
// characters and ? any one character.
func match(pattern, s string) bool {
	states := closure(pattern, []int{0})
	for i := 0; i < len(s) && len(states) > 0; i++ {
		states = step(pattern, states, s[i])
	}
	for _, j := range states {
		if j == len(pattern) {
			return true
		}
	}
	return false
}

// coversUnder reports whether pattern matches every string that starts
// with prefix: once some start of prefix is read, only stars are left.
func coversUnder(pattern, prefix string) bool {
	states := closure(pattern, []int{0})
	for i := 0; ; i++ {
		for _, j := range states {
			if j < len(pattern) && strings.Trim(pattern[j:], "*") == "" {
				return true
			}
		}
		if i == len(prefix) || len(states) == 0 {
			return false
		}
		states = step(pattern, states, prefix[i])
	}
}

// mayMatchUnder reports whether pattern matches some string that starts
// with prefix: prefix can be read through it.
func mayMatchUnder(pattern, prefix string) bool {
	states := closure(pattern, []int{0})
	for i := 0; i < len(prefix) && len(states) > 0; i++ {
		states = step(pattern, states, prefix[i])
	}
	return len(states) > 0
}

// step reads c from the positions states of pattern.
func step(pattern string, states []int, c byte) []int {
	var next []int
	for _, j := range states {
		if j == len(pattern) {
			continue
		}
		switch pattern[j] {
		case '*':
			next = append(next, j)
		case '?':
			next = append(next, j+1)
		default:
			if pattern[j] == c {
				next = append(next, j+1)
			}
		}
	}
	return closure(pattern, next)
}

// closure adds to states the positions reached by skipping stars, without
// duplicates.
func closure(pattern string, states []int) []int {
	seen := map[int]bool{}
	var out []int
	for len(states) > 0 {
		j := states[len(states)-1]
		states = states[:len(states)-1]
		if seen[j] {
			continue
		}
		seen[j] = true
		out = append(out, j)
		if j < len(pattern) && pattern[j] == '*' {
			states = append(states, j+1)
		}
	}
	return out
}
