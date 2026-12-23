package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aac/ask/internal/core"
)

// argsStore is a store holding ask-aaaa (open, with one subscription) and
// ask-bbbb (resolved), as the current directory, with one handler, `ok`,
// installed under a temp HOME. It returns the directory that holds both and
// the subscription's id.
func argsStore(t *testing.T) (root, sub string) {
	t.Helper()
	root = t.TempDir()
	home, dir := filepath.Join(root, "home"), filepath.Join(root, "p")
	callbacks := filepath.Join(home, ".config", "ask", "callbacks")
	for _, d := range []string{callbacks, dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(callbacks, "ok"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	inDir(t, dir)
	argsRun(t, 0, "init")
	for _, id := range []string{"ask-aaaa", "ask-bbbb"} {
		item := `{"id":"` + id + `","title":"t","body":"","status":"open","urgency":"normal",` +
			`"created_at":"2026-05-15T10:00:00Z","schema_version":"1"}`
		if err := os.WriteFile(filepath.Join(".ask", "items", id+".json"), []byte(item), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	argsRun(t, 0, "resolve", "ask-bbbb")
	var got subscribeJSONOutput
	out, _ := argsRun(t, 0, "subscribe", "ask-aaaa", "--on", "close", "--handler", "ok", "--json")
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	return root, got.Subscription.ID
}

func argsRun(t *testing.T, want int, args ...string) (stdout, stderr string) {
	t.Helper()
	code, stdout, stderr := idguardRun(t, args...)
	if code != want {
		t.Fatalf("ask %q: exit %d, want %d (stdout %q, stderr %q)", args, code, want, stdout, stderr)
	}
	return stdout, stderr
}

// TestExtraArgsRefused covers every verb: an argument it does not take
// exits 2 naming that argument, prints nothing on stdout and changes no
// file. A verb added without a row here fails the test.
func TestExtraArgsRefused(t *testing.T) {
	root, sub := argsStore(t)
	const jsonHint = ` (write --json=true)`
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"new", "t", "--json", "true", "--urgency", "blocker"}, `"true"` + jsonHint},
		{[]string{"new", "--json", "true", "t"}, `"true"` + jsonHint},
		{[]string{"new", "t", "-json", "false"}, `"false" (write -json=false)`},
		{[]string{"new", "a", "b"}, `"b"`},
		{[]string{"new", "a", "--body", "b", "c", "--json"}, `"c"`},
		{[]string{"new", "a", "--", "--json"}, `"--json"`},
		{[]string{"new", "a", "x\x1b[2Jy"}, `"x [2Jy"`},
		{[]string{"new", "a", "--body", "--json", "true"}, `"true"`},
		{[]string{"list", "--strict", "true", "--json"}, `"true" (write --strict=true)`},
		{[]string{"list", "open"}, `"open"`},
		{[]string{"show", "ask-aaaa", "ask-bbbb"}, `"ask-bbbb"`},
		{[]string{"show", "--json", "true", "ask-aaaa"}, `"true"` + jsonHint},
		{[]string{"fires", "ask-aaaa", "ask-bbbb"}, `"ask-bbbb"`},
		{[]string{"update", "ask-aaaa", "stray", "--title", "new"}, `"stray"`},
		{[]string{"update", "ask-aaaa", "new body"}, `"new body"`},
		{[]string{"subscribe", "ask-aaaa", "stray", "--on", "reopen", "--handler", "ok"}, `"stray"`},
		{[]string{"unsubscribe", "ask-aaaa", sub, "stray"}, `"stray"`},
		{[]string{"resolve", "ask-aaaa", "done"}, `"done"`},
		{[]string{"reopen", "ask-bbbb", "why"}, `"why"`},
		{[]string{"close", "ask-aaaa", "ask-bbbb"}, `"ask-bbbb"`},
		{[]string{"harvest", "--from", root, "stray"}, `"stray"`},
		{[]string{"init", "stray", "--name", "renamed"}, `"stray"`},
		{[]string{"mcp", "stray"}, `"stray"`},
		{[]string{"help", "workflow", "stray"}, `"stray"`},
		{[]string{"version", "stray"}, `"stray"`},
	}
	covered := map[string]bool{"-h": true, "--help": true, core.RunnerVerb: true}
	before := idguardTree(t, root)
	for _, tc := range cases {
		covered[tc.args[0]] = true
		out, errOut := argsRun(t, 2, tc.args...)
		if want := "ask " + tc.args[0] + ": unexpected argument " + tc.want + "\n"; out != "" || errOut != want {
			t.Errorf("%q: stdout %q, stderr %q, want stderr %q", tc.args, out, errOut, want)
		}
		idguardSameTree(t, before, idguardTree(t, root))
	}
	for verb := range commands {
		if !covered[verb] {
			t.Errorf("no row for ask %s", verb)
		}
	}
}

// TestExtraArgInitCreatesNothing: a refused `ask init` leaves no store.
func TestExtraArgInitCreatesNothing(t *testing.T) {
	inDir(t, t.TempDir())
	argsRun(t, 2, "init", "myproject")
	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 0 {
		t.Errorf("a refused init left %v (%v)", entries, err)
	}
}

// TestFlagValuesAndDashes: what stays accepted. A title after `--` and a
// flag value may start with a dash, and a boolean flag before the title or
// id does not swallow it or the flags after it.
func TestFlagValuesAndDashes(t *testing.T) {
	argsStore(t)
	for _, tc := range []struct {
		args        []string
		title, body string
		urgency     core.Urgency
	}{
		{[]string{"--json", "--", "-t"}, "-t", "", "normal"},
		{[]string{"--json", "--body", "b", "--", "--title"}, "--title", "b", "normal"},
		{[]string{"t", "--body", "- item", "--json"}, "t", "- item", "normal"},
		{[]string{"--body", "- item", "t", "--urgency", "fyi", "--json"}, "t", "- item", "fyi"},
		{[]string{"t", "--body=--b", "--json=true"}, "t", "--b", "normal"},
		{[]string{"--json", "t", "--body", "b", "--urgency", "blocker"}, "t", "b", "blocker"},
		{[]string{"t", "--json", "--"}, "t", "", "normal"},
		{[]string{"true", "--json"}, "true", "", "normal"},
	} {
		out, _ := argsRun(t, 0, append([]string{"new"}, tc.args...)...)
		var it core.Item
		if err := json.Unmarshal([]byte(out), &it); err != nil {
			t.Fatalf("%q: %v in %q", tc.args, err, out)
		}
		if it.Title != tc.title || it.Body != tc.body || it.Urgency != tc.urgency {
			t.Errorf("%q: stored title %q, body %q, urgency %q", tc.args, it.Title, it.Body, it.Urgency)
		}
	}
	argsRun(t, 0, "update", "--json", "ask-aaaa", "--body-append", "- note")
	argsRun(t, 0, "show", "--json", "ask-aaaa")
	// A flag with no value says so and does not take the title for one.
	if _, errOut := argsRun(t, 2, "new", "t", "--body"); !strings.Contains(errOut, "flag needs an argument") {
		t.Errorf("new t --body: stderr %q", errOut)
	}
	for _, args := range [][]string{{"help"}, {"help", "workflow"}, {"version"}, {"version", "--help"}, {"fires"}} {
		argsRun(t, 0, args...)
	}
}
