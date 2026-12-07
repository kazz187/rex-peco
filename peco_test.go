package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	rex "github.com/kazz187/rex-sdk-go"
)

// fakeUI answers prompts from a script and records what it was asked.
type fakeUI struct {
	picks  []func(rex.PickOptions) (rex.PickItem, error)
	inputs []func(rex.InputOptions) (string, error)
	asked  []any
}

func (f *fakeUI) Pick(_ context.Context, o rex.PickOptions) (rex.PickItem, error) {
	f.asked = append(f.asked, o)
	if len(f.picks) == 0 {
		return rex.PickItem{}, &rex.PromptError{Reason: "cancelled"}
	}
	h := f.picks[0]
	f.picks = f.picks[1:]
	return h(o)
}

func (f *fakeUI) Input(_ context.Context, o rex.InputOptions) (string, error) {
	f.asked = append(f.asked, o)
	if len(f.inputs) == 0 {
		return "", &rex.PromptError{Reason: "cancelled"}
	}
	h := f.inputs[0]
	f.inputs = f.inputs[1:]
	return h(o)
}

// choose picks the first item whose title contains s.
func choose(s string) func(rex.PickOptions) (rex.PickItem, error) {
	return func(o rex.PickOptions) (rex.PickItem, error) {
		for _, it := range o.Items {
			if strings.Contains(it.Title, s) {
				return it, nil
			}
		}
		return rex.PickItem{}, fmt.Errorf("no item %q", s)
	}
}

func typed(s string) func(rex.PickOptions) (rex.PickItem, error) {
	return func(o rex.PickOptions) (rex.PickItem, error) {
		if !o.AllowOther {
			return rex.PickItem{}, fmt.Errorf("typed text not allowed")
		}
		return rex.PickItem{Title: s}, nil
	}
}

// runCLI runs rex-peco with input on stdin.
func runCLI(t *testing.T, ui *fakeUI, input string, args ...string) (int, string, string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "in")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(input)
	f.Seek(0, 0)
	defer f.Close()
	var stdout, stderr bytes.Buffer
	code := cli(args, f, &stdout, &stderr, ui)
	return code, stdout.String(), stderr.String()
}

func TestPick(t *testing.T) {
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){choose("banana")}}
	code, out, errOut := runCLI(t, ui, "apple\nbanana\n\x1b[31mcherry\x1b[0m\n", "--query", "an", "--prompt", "Fruit>")
	if code != 0 || out != "banana\n" {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	o := ui.asked[0].(rex.PickOptions)
	if o.Title != "Fruit>" || o.Value != "an" || len(o.Items) != 3 || o.Items[2].Title != "cherry" || o.AllowOther {
		t.Errorf("pick options = %+v", o)
	}
}

func TestOutputKeepsANSIAndNullSeparator(t *testing.T) {
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){choose("two")}}
	code, out, _ := runCLI(t, ui, "one\x00/path/1\n\x1b[1mtwo\x1b[0m\x00/path/2\n", "--null")
	if code != 0 || out != "/path/2\n" {
		t.Fatalf("code %d, out %q", code, out)
	}
	ui = &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){choose("two")}}
	if _, out, _ := runCLI(t, ui, "\x1b[1mtwo\x1b[0m\n"); out != "\x1b[1mtwo\x1b[0m\n" {
		t.Errorf("ANSI line output = %q", out)
	}
}

func TestCancel(t *testing.T) {
	if code, out, _ := runCLI(t, &fakeUI{}, "a\nb\n"); code != 0 || out != "" {
		t.Errorf("on-cancel success: code %d, out %q", code, out)
	}
	if code, out, errOut := runCLI(t, &fakeUI{}, "a\nb\n", "--on-cancel", "error"); code != 1 || out != "" || errOut != "" {
		t.Errorf("on-cancel error: code %d, out %q, err %q", code, out, errOut)
	}
}

func TestEarlyExits(t *testing.T) {
	ui := &fakeUI{}
	if code, out, _ := runCLI(t, ui, "foo\nbar\n", "--select-1", "--query", "fo"); code != 0 || out != "foo\n" || len(ui.asked) != 0 {
		t.Errorf("select-1: code %d, out %q", code, out)
	}
	if code, out, _ := runCLI(t, ui, "foo\nbar\nbaz\n", "--select-all", "--query", "-foo", "--print-query"); code != 0 || out != "-foo\nbar\nbaz\n" {
		t.Errorf("select-all: code %d, out %q", code, out)
	}
	if code, out, _ := runCLI(t, ui, "", "--exit-0"); code != 1 || out != "" {
		t.Errorf("exit-0: code %d, out %q", code, out)
	}
	if code, _, _ := runCLI(t, ui, "foo\n", "--exit-0", "--query", "zzz"); code != 1 {
		t.Errorf("exit-0 with query: code %d", code)
	}
	if len(ui.asked) != 0 {
		t.Errorf("asked %v", ui.asked)
	}
}

func TestPrintQuery(t *testing.T) {
	// Typing a query and using it behaves like Enter in peco: the query and
	// the first line it matches.
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){typed("ba")}}
	if code, out, _ := runCLI(t, ui, "foo\nbar\nbaz\n", "--print-query"); code != 0 || out != "ba\nbar\n" {
		t.Errorf("code %d, out %q", code, out)
	}
	ui = &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){typed("new-branch")}}
	if _, out, _ := runCLI(t, ui, "main\ndev\n", "--print-query"); out != "new-branch\n" {
		t.Errorf("no match: out %q", out)
	}
}

func TestLargeInput(t *testing.T) {
	var in strings.Builder
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&in, "line %d\n", i)
	}
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){typed("4321"), choose("line 4321")}}
	code, out, errOut := runCLI(t, ui, in.String())
	if code != 0 || out != "line 4321\n" {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	first, second := ui.asked[0].(rex.PickOptions), ui.asked[1].(rex.PickOptions)
	if len(first.Items) != maxItems || !first.AllowOther || !strings.Contains(first.Title, "2000 of 5000") {
		t.Errorf("first pick: %d items, title %q", len(first.Items), first.Title)
	}
	if len(second.Items) != 1 || second.Value != "4321" {
		t.Errorf("second pick: %+v", second)
	}

	// A query that matches nothing asks for another.
	ui = &fakeUI{
		picks:  []func(rex.PickOptions) (rex.PickItem, error){typed("nope")},
		inputs: []func(rex.InputOptions) (string, error){func(rex.InputOptions) (string, error) { return "line 7", nil }},
	}
	ui.picks = append(ui.picks, choose("line 77"))
	if code, out, _ := runCLI(t, ui, in.String()); code != 0 || out != "line 77\n" {
		t.Errorf("refine after no match: code %d, out %q", code, out)
	}
}

func TestExec(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){choose("b"), choose("c")}}
	code, out, errOut := runCLI(t, ui, "a\nb\nc\n", "--exec", `cat >> `+log+`; echo "$PECO_LINE_COUNT $PECO_MATCHED_LINE_COUNT" >> `+log)
	if code != 0 || out != "" {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	data, _ := os.ReadFile(log)
	if string(data) != "b\n3 1\nc\n3 1\n" {
		t.Errorf("exec log = %q", data)
	}
	if len(ui.asked) != 3 { // two choices, then cancelled
		t.Errorf("asked %d times", len(ui.asked))
	}
}

func TestArgs(t *testing.T) {
	f := filepath.Join(t.TempDir(), "in.txt")
	os.WriteFile(f, []byte("x\ny\n"), 0o644)
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){choose("y")}}
	code, out, errOut := runCLI(t, ui, "", f, "--query=y", "-b", "1")
	if code != 0 || out != "y\n" {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	if o := ui.asked[0].(rex.PickOptions); len(o.Items) != 1 || o.Value != "y" {
		t.Errorf("options = %+v", o)
	}
	if code, _, errOut := runCLI(t, ui, "", "--layout", "sideways"); code != 1 || !strings.Contains(errOut, "unknown layout") {
		t.Errorf("bad layout: code %d, err %q", code, errOut)
	}
	if code, out, _ := runCLI(t, ui, "", "--version"); code != 0 || !strings.HasPrefix(out, "rex-peco version") {
		t.Errorf("version: %q", out)
	}
	if code, out, _ := runCLI(t, ui, "", "-h"); code != 0 || !strings.Contains(out, "--select-1") {
		t.Errorf("help: %q", out)
	}
}

func TestMatcher(t *testing.T) {
	tests := []struct {
		query, line string
		want        bool
	}{
		{"", "anything", true},
		{"FOO bar", "xx foo yy BAR", true},
		{"foo baz", "foo bar", false},
		{"foo -bar", "foo bar", false},
		{"foo -bar", "foo baz", true},
		{`\-bar`, "x -bar", true},
		{"-", "a - b", true},
	}
	for _, tt := range tests {
		if got := newMatcher(tt.query, "-").match(tt.line); got != tt.want {
			t.Errorf("match(%q, %q) = %v", tt.query, tt.line, got)
		}
	}
	if !newMatcher("-bar", "").match("x -bar") {
		t.Error("empty negation prefix should match terms as typed")
	}
}

func TestPickItemIDs(t *testing.T) {
	// Duplicate and empty lines stay distinct.
	ui := &fakeUI{picks: []func(rex.PickOptions) (rex.PickItem, error){func(o rex.PickOptions) (rex.PickItem, error) {
		for i, it := range o.Items {
			if it.ID != strconv.Itoa(i) {
				return rex.PickItem{}, fmt.Errorf("item %d has ID %q", i, it.ID)
			}
		}
		if o.Items[1].Title != " " {
			return rex.PickItem{}, fmt.Errorf("empty line title %q", o.Items[1].Title)
		}
		return o.Items[2], nil
	}}}
	if code, out, errOut := runCLI(t, ui, "dup\n\ndup\n"); code != 0 || out != "dup\n" {
		t.Errorf("code %d, out %q, err %q", code, out, errOut)
	}
}
