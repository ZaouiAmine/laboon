package build

import (
	"fmt"
	"strings"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
)

func TestExpandVars(t *testing.T) {
	scope := map[string]string{"FOO": "bar", "EMPTY": "", "V": "1.2"}
	cases := []struct{ in, want string }{
		{"$FOO", "bar"},
		{"${FOO}", "bar"},
		{"x$FOO/y", "xbar/y"},
		{"x${FOO}y", "xbary"},
		{"$MISSING", ""},
		{"${MISSING}", ""},
		{"${MISSING:-def}", "def"},
		{"${FOO:-def}", "bar"},
		{"${EMPTY:-def}", "def"},
		{"${FOO:+set}", "set"},
		{"${MISSING:+set}", ""},
		{"${EMPTY:+set}", ""},
		{`\$FOO`, "$FOO"},
		{"app-${V}", "app-1.2"},
		{"$", "$"},
		{"${unterminated", "${unterminated"},
		{"a$b_c", "a"}, // $b_c is one name, unset -> empty
		{`SQ='$FOO'`, `SQ='$FOO'`},
		{`'${FOO}'x$FOO`, `'${FOO}'xbar`},
		{`DQ="$FOO"`, `DQ="bar"`},
		{`"it's $FOO"`, `"it's bar"`},
		{`"say \"$FOO\""`, `"say \"bar\""`},
	}
	for _, c := range cases {
		if got := expandVars(c.in, scope); got != c.want {
			t.Errorf("expandVars(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseArg(t *testing.T) {
	n, d, ok := parseArg("NAME=val")
	if n != "NAME" || d != "val" || !ok {
		t.Errorf("parseArg(NAME=val) = %q,%q,%v", n, d, ok)
	}
	n, d, ok = parseArg("NAME")
	if n != "NAME" || d != "" || ok {
		t.Errorf("parseArg(NAME) = %q,%q,%v", n, d, ok)
	}
	n, d, ok = parseArg("NAME=")
	if n != "NAME" || d != "" || !ok {
		t.Errorf("parseArg(NAME=) = %q,%q,%v (empty default is still a default)", n, d, ok)
	}
}

func TestArgScope(t *testing.T) {
	global := []Instruction{
		{Cmd: "ARG", Args: []string{"BASE=alpine:3.20"}},
		{Cmd: "ARG", Args: []string{"UNSET"}},
	}
	s := argScope(global, map[string]string{"UNSET": "overridden", "UNDECLARED": "ignored"}, nil)
	if s["BASE"] != "alpine:3.20" {
		t.Errorf("BASE = %q, want the default", s["BASE"])
	}
	if s["UNSET"] != "overridden" {
		t.Errorf("UNSET = %q, want the --build-arg value", s["UNSET"])
	}
	if _, ok := s["UNDECLARED"]; ok {
		t.Error("an undeclared --build-arg leaked into the scope")
	}
	s = argScope(global, nil, nil)
	if v, ok := s["UNSET"]; ok {
		t.Errorf("UNSET = %q; an arg with no default and no --build-arg stays unset", v)
	}
}

// TestPairsQuoting covers a quoted LABEL key, a single-quoted value kept
// literal, and the legacy ENV form, whose value keeps its inner whitespace.
func TestPairsQuoting(t *testing.T) {
	ins, err := Parse(strings.NewReader("FROM scratch\n" +
		`LABEL "com.example.vendor"="ACME Inc" plain=v` + "\n" +
		"ENV LEG a   b\n" +
		`ENV SQ='$Y' DQ="x y"` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	b := &builder{cfg: &v1.Config{}, args: map[string]string{"Y": "yy"}}
	for i, want := range [][][2]string{
		{{"com.example.vendor", "ACME Inc"}, {"plain", "v"}},
		{{"LEG", "a   b"}},
		{{"SQ", "$Y"}, {"DQ", "x y"}},
	} {
		got := pairs(b.expand(ins[i+1]).Args)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s %q: pairs = %q, want %q", ins[i+1].Cmd, ins[i+1].Args, got, want)
		}
	}
	if n, d, _ := parseArg(expandVars(`SQ='$Y'`, b.scope())); n != "SQ" || d != "$Y" {
		t.Errorf("ARG SQ='$Y' = %q=%q, want SQ=$Y", n, d)
	}
}

// TestArgScopeForms covers several args in one ARG, a default built from an
// earlier arg, an explicitly empty --build-arg, and a predefined arg
// re-declared without a default.
func TestArgScopeForms(t *testing.T) {
	global := []Instruction{
		{Cmd: "ARG", Args: []string{"A=1", `B="two words"`}},
		{Cmd: "ARG", Args: []string{"C=${A}-x", "EMPTIED=default"}},
		{Cmd: "ARG", Args: []string{"TARGETARCH"}},
	}
	s := argScope(global, map[string]string{"EMPTIED": ""}, map[string]string{"TARGETARCH": "arm64"})
	want := map[string]string{"A": "1", "B": "two words", "C": "1-x", "EMPTIED": "", "TARGETARCH": "arm64"}
	for k, v := range want {
		if got, ok := s[k]; !ok || got != v {
			t.Errorf("%s = %q (set %v), want %q", k, got, ok, v)
		}
	}
}

func TestSplitWords(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{`A=1 B=2`, []string{"A=1", "B=2"}},
		{`MSG="hello  world" X='a b'`, []string{`MSG="hello  world"`, `X='a b'`}},
		{`Q="say \"hi\" now"`, []string{`Q="say \"hi\" now"`}},
		{`K a\ b c`, []string{"K", `a\ b`, "c"}},
	} {
		if got := splitWords(c.in); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("splitWords(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestParseArgQuotedSpaces checks that an ARG/ENV/LABEL value quoted around
// spaces stays one word, where it used to split into two (and the ARG was
// dropped).
func TestParseArgQuotedSpaces(t *testing.T) {
	ins, err := Parse(strings.NewReader("FROM scratch\nARG MSG=\"hello world\" N=2\nENV GREETING \"hi there\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := ins[1].Args; len(got) != 2 || got[0] != `MSG="hello world"` || got[1] != "N=2" {
		t.Errorf("ARG args = %q", got)
	}
	if p := pairs(ins[2].Args); len(p) != 1 || p[0] != [2]string{"GREETING", "hi there"} {
		t.Errorf("ENV pairs = %q", p)
	}
}

// TestSplitStagesGlobalArg proves a pre-FROM ARG is accepted and returned as a
// global, and a non-ARG before FROM is rejected.
func TestSplitStagesGlobalArg(t *testing.T) {
	ins := []Instruction{
		{Cmd: "ARG", Args: []string{"BASE=alpine"}, Line: 1},
		{Cmd: "FROM", Args: []string{"${BASE}"}, Line: 2},
		{Cmd: "RUN", Args: []string{"true"}, Line: 3},
	}
	global, stages, err := splitStages(ins)
	if err != nil {
		t.Fatal(err)
	}
	if len(global) != 1 || global[0].Args[0] != "BASE=alpine" {
		t.Fatalf("global = %+v", global)
	}
	if len(stages) != 1 || len(stages[0].instr) != 1 {
		t.Fatalf("stages = %+v", stages)
	}
	bad := []Instruction{{Cmd: "RUN", Args: []string{"true"}, Line: 1}}
	if _, _, err := splitStages(bad); err == nil {
		t.Error("a non-ARG before FROM was accepted; want an error")
	}
}

func TestUnquote(t *testing.T) {
	cases := map[string]string{
		`"1.27"`:   "1.27",
		`'alpine'`: "alpine",
		`plain`:    "plain",
		`"x`:       `"x`,    // unbalanced: left as-is
		`K="v"`:    `K="v"`, // inner quotes (not surrounding) left for the value parser
		`""`:       "",
	}
	for in, want := range cases {
		if got := unquote(in); got != want {
			t.Errorf("unquote(%q) = %q, want %q", in, got, want)
		}
	}
}
