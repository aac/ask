package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aac/ask/internal/core"
)

// hostileItem has an escape sequence, a direction override and a C1 control
// in every free-text field, and a newline and tab in each as well, as a
// hand-written item file can.
func hostileItem() *core.Item {
	bad := func(name string) string { return name + "\x1b[2J\u202e\u009b\r\n\tFORGED-" + name }
	it := core.NewItem("ask-3c89", bad("title"), core.UrgencyNormal, core.StatusResolved,
		time.Date(2026, 5, 15, 10, 0, 0, 0, time.UTC))
	it.Body = bad("body")
	it.FiledBy = ptrString(bad("filedby"))
	it.Recipient = ptrString(bad("recipient"))
	it.TrackerRef = ptrString(bad("tracker"))
	it.Verifier = &core.Verifier{Type: core.VerifierType(bad("vtype")), Command: bad("command"), TimeoutSeconds: 60}
	it.Links = []core.Link{{Label: bad("label"), URL: bad("url")}}
	it.Blocks = []string{bad("blocks")}
	it.VerificationOutput = ptrString(bad("output"))
	it.ResolutionNote = ptrString(bad("note"))
	return it
}

func assertNoControls(t *testing.T, out string) {
	t.Helper()
	if strings.ContainsAny(out, "\x1b\u202e\u009b\r") {
		t.Errorf("text output carries a control character: %q", out)
	}
}

func TestListTextCleansTitle(t *testing.T) {
	dir := t.TempDir()
	seedStore(t, dir, hostileItem())
	inDir(t, dir)

	out := captureStdout(t, func() { Run([]string{"list"}) })
	assertNoControls(t, out)
	if strings.Count(out, "\n") != 1 || strings.Count(out, "\t") != 4 {
		t.Errorf("want one row of five columns, got %q", out)
	}
	if !strings.Contains(out, "FORGED-title") {
		t.Errorf("title text lost: %q", out)
	}
}

func TestShowTextCleansEveryField(t *testing.T) {
	dir := t.TempDir()
	seedStore(t, dir, hostileItem())
	inDir(t, dir)

	out := captureStdout(t, func() { Run([]string{"show", "ask-3c89"}) })
	assertNoControls(t, out)
	for _, name := range []string{"title", "filedby", "recipient", "tracker", "vtype", "label", "url", "blocks"} {
		if !strings.Contains(out, "FORGED-"+name) || strings.Contains(out, "\tFORGED-"+name) {
			t.Errorf("%s: want its text kept on its own line, got %q", name, out)
		}
	}
	for _, name := range []string{"body", "command", "output", "note"} {
		if !strings.Contains(out, "\n\tFORGED-"+name) {
			t.Errorf("%s: want its newline and tab kept, got %q", name, out)
		}
	}
}

// TestJSONCarriesItemTextAsStored: only the text form is cleaned.
func TestJSONCarriesItemTextAsStored(t *testing.T) {
	dir := t.TempDir()
	want := hostileItem()
	seedStore(t, dir, want)
	inDir(t, dir)

	var shown core.Item
	if err := json.Unmarshal([]byte(captureStdout(t, func() { Run([]string{"show", "--json", "ask-3c89"}) })), &shown); err != nil {
		t.Fatal(err)
	}
	var listed []core.Item
	if err := json.Unmarshal([]byte(captureStdout(t, func() { Run([]string{"list", "--json"}) })), &listed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&shown, want) {
		t.Errorf("show --json = %+v, want %+v", shown, *want)
	}
	if len(listed) != 1 || !reflect.DeepEqual(&listed[0], want) {
		t.Errorf("list --json = %+v, want %+v", listed, *want)
	}
}

// TestItemTextKeepsOrdinaryUnicode: accents (composed and combining), CJK,
// joined emoji and a Persian non-joiner print as stored, and a long title is
// not cut.
func TestItemTextKeepsOrdinaryUnicode(t *testing.T) {
	const text = "café cafe\u0301 日本語 🎉 👩\u200d💻 ❤\ufe0f می\u200cخواهم"
	title := text + " " + strings.Repeat("界", 150)
	body := "one\n\ttwo " + text + "\n\nthree"
	dir := t.TempDir()
	it := core.NewItem("ask-3c89", title, core.UrgencyNormal, core.StatusOpen, time.Date(2026, 5, 15, 10, 0, 0, 0, time.UTC))
	it.Body = body
	seedStore(t, dir, it)
	inDir(t, dir)

	if out := captureStdout(t, func() { Run([]string{"list"}) }); !strings.HasSuffix(out, "\t"+title+"\n") {
		t.Errorf("list changed the title: %q", out)
	}
	out := captureStdout(t, func() { Run([]string{"show", "ask-3c89"}) })
	if !strings.Contains(out, "Title:    "+title+"\n") || !strings.Contains(out, "\n"+body+"\n") {
		t.Errorf("show changed the title or body: %q", out)
	}
}

// TestStrayNameErrorPrintsWithoutControls: a prefix that matches only a
// stray file names the file on stderr without its control characters, in
// every verb that takes an id, and keeps an ordinary name as it is.
func TestStrayNameErrorPrintsWithoutControls(t *testing.T) {
	subsInstall(t, subsHome(t), "h")
	dir, _ := subsSeed(t, core.StatusOpen)
	for _, name := range []string{"zz\x1b[2J\u202e\nFORGED.json", "yy café 日本.json"} {
		if err := os.WriteFile(filepath.Join(dir, ".ask", "items", name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"show"}, {"show", "--json"}, {"resolve"}, {"close"}, {"reopen"}, {"fires"},
		{"update", "--title", "x"},
		{"subscribe", "--on", "close", "--handler", "h"},
		{"unsubscribe"},
	} {
		for prefix, file := range map[string]string{
			"zz": "zz [2J  FORGED.json",
			"yy": "yy café 日本.json",
		} {
			full := append(append([]string{}, args...), prefix)
			if args[0] == "unsubscribe" {
				full = append(full, "ab")
			}
			code, stdout, stderr := subsRun(t, full...)
			want := "ask " + args[0] + ": invalid ask id: no item matches \"" + prefix +
				"\", only stray file(s) in .ask/items/ not named for an id: " + file + "\n"
			if code != 5 || stdout != "" || stderr != want {
				t.Errorf("%q: exit %d, stdout %q, stderr %q; want exit 5, stderr %q", full, code, stdout, stderr, want)
			}
		}
	}
}
