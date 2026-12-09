package cli

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/aac/ask/internal/core"
)

// mentionsFile files one item through `ask new` and returns its id.
func mentionsFile(t *testing.T, args ...string) string {
	t.Helper()
	var code int
	out := captureStdout(t, func() { code = Run(append([]string{"new"}, args...)) })
	if code != 0 {
		t.Fatalf("ask new %v: exit %d", args, code)
	}
	return strings.TrimSpace(out)
}

// mentionsList runs `ask list --json` with extra args and returns the ids,
// sorted.
func mentionsList(t *testing.T, args ...string) []string {
	t.Helper()
	var code int
	out := captureStdout(t, func() { code = Run(append([]string{"list", "--json"}, args...)) })
	if code != 0 {
		t.Fatalf("ask list %v: exit %d", args, code)
	}
	var items []core.Item
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("ask list %v: not a JSON array: %v\n%s", args, err, out)
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	sort.Strings(ids)
	return ids
}

func sortedIDs(ids ...string) []string {
	out := append([]string{}, ids...)
	sort.Strings(out)
	return out
}

func sameIDs(a, b []string) bool {
	return strings.Join(a, ",") == strings.Join(b, ",")
}

// TestListMentionsFourWays is the ticket's acceptance test: tracker_ref,
// blocks, and a whole token in the body match; the ref inside a longer
// token does not.
func TestListMentionsFourWays(t *testing.T) {
	dir := t.TempDir()
	inDir(t, dir)
	if code := Run([]string{"init"}); code != 0 {
		t.Fatalf("init: exit %d", code)
	}
	byRef := mentionsFile(t, "by tracker ref", "--tracker-ref", "act-x1")
	byBlocks := mentionsFile(t, "by blocks", "--blocks", "act-x1")
	byBody := mentionsFile(t, "by body", "--body", "see act-x1, then reply")
	inLonger := mentionsFile(t, "inside a longer token", "--body", "see act-x1a and act-x1_b and xact-x1")

	got := mentionsList(t, "--mentions=act-x1")
	want := sortedIDs(byRef, byBlocks, byBody)
	if !sameIDs(got, want) {
		t.Fatalf("--mentions=act-x1: got %v, want %v (not %s)", got, want, inLonger)
	}
}

// TestListMentionsEdges covers the rest of the rule: title tokens,
// boundaries at the ends and against punctuation and non-ASCII letters,
// a padded tracker_ref, never matching the item's own id, OR across
// repeats, and AND with --status.
func TestListMentionsEdges(t *testing.T) {
	dir := t.TempDir()
	inDir(t, dir)
	if code := Run([]string{"init"}); code != 0 {
		t.Fatalf("init: exit %d", code)
	}
	title := mentionsFile(t, "act-t1")
	padded := mentionsFile(t, "padded ref", "--tracker-ref", "  act-t2 ")
	punct := mentionsFile(t, "punct", "--body", "(act-t3)")
	unicodeAdj := mentionsFile(t, "unicode adjoining", "--body", "éact-t3")
	other := mentionsFile(t, "other", "--body", "names "+title)

	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"--mentions=act-t1"}, []string{title}},
		{[]string{"--mentions=act-t2"}, []string{padded}},
		{[]string{"--mentions=act-t3"}, []string{punct}},
		{[]string{"--mentions=act-t1", "--mentions=act-t3"}, []string{title, punct}},
		// An item never matches on its own id: only the one naming it does.
		{[]string{"--mentions=" + title}, []string{other}},
		{[]string{"--mentions=act-t"}, nil},
	}
	for _, c := range cases {
		got := mentionsList(t, c.args...)
		want := sortedIDs(c.want...)
		if !sameIDs(got, want) {
			t.Errorf("%v: got %v, want %v (unicode-adjoining item %s must never match)", c.args, got, want, unicodeAdj)
		}
	}

	if code := Run([]string{"resolve", punct, "--note", "done"}); code != 0 {
		t.Fatalf("resolve: exit %d", code)
	}
	if got := mentionsList(t, "--status=open", "--mentions=act-t3"); len(got) != 0 {
		t.Fatalf("--status=open AND --mentions: got %v, want none", got)
	}
}

// TestListMentionsValidation: the --blocks rule, exit 2.
func TestListMentionsValidation(t *testing.T) {
	dir := t.TempDir()
	inDir(t, dir)
	if code := Run([]string{"init"}); code != 0 {
		t.Fatalf("init: exit %d", code)
	}
	for _, bad := range []string{"", "  ", strings.Repeat("é", 1025)} {
		if code := Run([]string{"list", "--mentions=" + bad}); code != 2 {
			t.Errorf("--mentions=%.20q: exit %d, want 2", bad, code)
		}
	}
	if code := Run([]string{"list", "--mentions=" + strings.Repeat("é", 1024)}); code != 0 {
		t.Errorf("--mentions of 1024 characters: exit %d, want 0", code)
	}
}
