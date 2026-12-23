package cli

import (
	"encoding/json"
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
