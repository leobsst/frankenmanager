package s3policy

import (
	"strings"
	"testing"
)

func mustParse(t *testing.T, text string) Policy {
	t.Helper()
	p, err := Parse([]byte(text), "media")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseAcceptsTheAWSForms(t *testing.T) {
	p := mustParse(t, `{
		"Version": "2012-10-17",
		"Statement": {"Effect": "Allow", "Principal": {"AWS": ["*"]}, "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/*"}
	}`)
	if len(p.Statement) != 1 || p.Statement[0].Principal != "*" || p.Statement[0].Action[0] != GetObject {
		t.Fatalf("statement = %+v", p.Statement)
	}
}

func TestParseRefusesWhatItCannotEvaluate(t *testing.T) {
	stmt := func(fields string) string {
		return `{"Statement": [{"Effect": "Allow", "Principal": "*", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/*"` + fields + `}]}`
	}
	for name, text := range map[string]string{
		"condition":     stmt(`, "Condition": {"IpAddress": {"aws:SourceIp": "10.0.0.0/8"}}`),
		"not principal": `{"Statement": [{"Effect": "Allow", "NotPrincipal": "*", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/*"}]}`,
		"principal":     `{"Statement": [{"Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::1:root"}, "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/*"}]}`,
		"other bucket":  `{"Statement": [{"Effect": "Allow", "Principal": "*", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::other/*"}]}`,
		"effect":        `{"Statement": [{"Effect": "allow", "Principal": "*", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/*"}]}`,
		"action":        `{"Statement": [{"Effect": "Allow", "Principal": "*", "Action": "iam:PassRole", "Resource": "arn:aws:s3:::media/*"}]}`,
		"unknown field": stmt(`, "Extra": 1`),
		"no statement":  `{"Version": "2012-10-17", "Statement": []}`,
		"trailing data": stmt(``) + `{}`,
	} {
		if _, err := Parse([]byte(text), "media"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestEvalDenyWins(t *testing.T) {
	p := mustParse(t, `{"Statement": [
		{"Effect": "Allow", "Principal": "*", "Action": "s3:Get*", "Resource": "arn:aws:s3:::media/*"},
		{"Effect": "Deny", "Principal": "*", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/private/*"}
	]}`)
	for key, want := range map[string]Effect{"a.jpg": Allow, "img/a.jpg": Allow, "private/a.jpg": Deny} {
		if got := p.Eval(GetObject, ObjectARN("media", key)); got != want {
			t.Errorf("%s: %v, want %v", key, got, want)
		}
	}
	if got := p.Eval(ListBucket, BucketARN("media")); got != None {
		t.Errorf("ListBucket: %v, want None", got)
	}
}

func TestFolderRule(t *testing.T) {
	var p Policy
	p.SetFolderPublic("media", "avatars/", true)
	p.SetFolderPublic("media", "avatars/", true)
	if len(p.Statement) != 1 || !p.HasFolderRule("media", "avatars/") || !p.FolderPublic("media", "avatars/") {
		t.Fatalf("after public: %+v", p.Statement)
	}
	if !p.FolderPublic("media", "avatars/2024/") || p.FolderPublic("media", "docs/") {
		t.Fatal("the rule must cover the subfolders only")
	}
	data, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Parse(data, "media"); err != nil || !again.HasFolderRule("media", "avatars/") {
		t.Fatalf("round trip: %v %s", err, data)
	}
	p.SetFolderPublic("media", "avatars/", false)
	if len(p.Statement) != 0 {
		t.Fatalf("after private: %+v", p.Statement)
	}
}

func TestFolderRuleKeepsTheOtherResources(t *testing.T) {
	p := mustParse(t, `{"Statement": [{"Effect": "Allow", "Principal": "*", "Action": "s3:GetObject",
		"Resource": ["arn:aws:s3:::media/avatars/*", "arn:aws:s3:::media/logo.png"]}]}`)
	p.SetFolderPublic("media", "avatars/", false)
	if len(p.Statement) != 1 || strings.Join(p.Statement[0].Resource, ",") != "arn:aws:s3:::media/logo.png" {
		t.Fatalf("statement = %+v", p.Statement)
	}
}

func TestFolderPublicWithBroaderRulesAndDenies(t *testing.T) {
	p := mustParse(t, `{"Statement": [
		{"Effect": "Allow", "Principal": "*", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::media/img*"},
		{"Effect": "Deny", "Principal": "*", "Action": "*", "Resource": "arn:aws:s3:::media/img/*/raw/*"}
	]}`)
	if !p.FolderPublic("media", "img2/") {
		t.Error("img2/ is covered by img*")
	}
	if p.FolderPublic("media", "img/") {
		t.Error("img/ has denied objects")
	}
	// * spans the slashes: img/2024/thumbs/raw/x is denied too
	if p.FolderPublic("media", "img/2024/thumbs/") {
		t.Error("img/2024/thumbs/ may hold denied objects")
	}
	if p.Eval(GetObject, ObjectARN("media", "img/2024/thumbs/a.jpg")) != Allow {
		t.Error("img/2024/thumbs/a.jpg is allowed")
	}
	if p.HasFolderRule("media", "img2/") {
		t.Error("img2/ has no rule of its own")
	}
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, s string
		want       bool
	}{
		{"*", "", true}, {"a*c", "abbbc", true}, {"a?c", "abc", true}, {"a?c", "ac", false},
		{"a*", "b", false}, {"abc", "abcd", false}, {"*.jpg", "x/y.jpg", true},
	} {
		if got := match(c.pattern, c.s); got != c.want {
			t.Errorf("match(%q, %q) = %v", c.pattern, c.s, got)
		}
	}
}
