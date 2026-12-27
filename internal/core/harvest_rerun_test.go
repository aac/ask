package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests pin act-01176a: a second harvest of one source is a no-op,
// a harvest that failed part-way is finished by running it again, and
// --clean never deletes a source file the target does not account for.

const rerunID = "ask-3c89"

var rerunFiled = time.Date(2026, 5, 15, 10, 0, 0, 123456789, time.UTC)

// The two lines of one fire, long finished by harvestNow's real clock.
const (
	rerunStarted = `{"v":1,"fire":"cafbd927","sub":"6d69ca27","handler":"h","event":"resolve","from":"open","to":"resolved","at":"2026-05-15T10:29:59.9Z","phase":"started","ts":"2026-05-15T10:30:00Z"}` + "\n"
	rerunResult  = `{"v":1,"fire":"cafbd927","sub":"6d69ca27","phase":"result","state":"ok","exit_code":0,"detail":null,"duration_ms":2000,"ts":"2026-05-15T10:30:02Z","output":"done\n"}` + "\n"
)

// rerunStores returns an empty target and a source holding one item with
// a subscription and a started line of a fire that died.
func rerunStores(t *testing.T) (tgt, src *FileStore) {
	t.Helper()
	tgt = harvestSeed(t, t.TempDir(), "01HXTARGET000000000000000B")
	it := NewItem(rerunID, "Rotate the key", UrgencyNormal, StatusOpen, rerunFiled)
	it.Body = "b"
	src = harvestSeed(t, t.TempDir(), "01HXSOURCE000000000000000A", it)
	substraySubscribe(t, src, rerunID)
	rerunWrite(t, src, "fires/"+rerunID+".jsonl", rerunStarted)
	return tgt, src
}

func rerunWrite(t *testing.T, s *FileStore, rel, content string) {
	t.Helper()
	p := filepath.Join(s.Root(), rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rerunHarvest(t *testing.T, tgt, src *FileStore, clean bool) *HarvestResult {
	t.Helper()
	res, err := harvestFull(t, tgt, src, clean)
	if err != nil {
		t.Fatalf("Harvest(clean=%v): %v", clean, err)
	}
	if res.Harvested == nil || res.AlreadyDelivered == nil || res.Differs == nil {
		t.Errorf("a nil list in %+v", res)
	}
	return res
}

func rerunEdit(t *testing.T, s *FileStore, edit func(*Item)) {
	t.Helper()
	it, err := s.Load(rerunID)
	if err != nil {
		t.Fatal(err)
	}
	edit(it)
	if err := s.Save(it); err != nil {
		t.Fatal(err)
	}
}

// Nothing is written to either store by a re-run, and one with --clean
// then removes all three source files, because the target has them. What
// the person did in the target in between does not matter.
func TestHarvestRerunIsNoop(t *testing.T) {
	tgt, src := rerunStores(t)
	if res := rerunHarvest(t, tgt, src, false); !equalStrings(res.Harvested, []string{rerunID}) || len(res.AlreadyDelivered) != 0 {
		t.Fatalf("first run: %+v", res)
	}
	rerunEdit(t, tgt, func(it *Item) { it.Status = StatusResolved; it.ResolvedAt = &rerunFiled })
	if _, err := tgt.Subscribe(rerunID, []string{EventClose}, "other", nil, rerunFiled); err != nil {
		t.Fatal(err)
	}
	rerunWrite(t, tgt, "fires/"+rerunID+".jsonl", rerunStarted+strings.ReplaceAll(rerunStarted, "cafbd927", "00000001"))

	tgtBefore, srcBefore := substrayTree(t, tgt), substrayTree(t, src)
	res := rerunHarvest(t, tgt, src, false)
	if len(res.Harvested) != 0 || !equalStrings(res.AlreadyDelivered, []string{rerunID}) || len(res.Differs) != 0 {
		t.Fatalf("re-run: %+v", res)
	}
	substraySame(t, "target", tgtBefore, substrayTree(t, tgt))
	substraySame(t, "source", srcBefore, substrayTree(t, src))

	res = rerunHarvest(t, tgt, src, true)
	if !equalStrings(res.AlreadyDelivered, []string{rerunID}) || len(res.Differs) != 0 || !res.Cleaned {
		t.Fatalf("re-run with clean: %+v", res)
	}
	substraySame(t, "target", tgtBefore, substrayTree(t, tgt))
	for name := range substrayTree(t, src) {
		if name != configFile {
			t.Errorf("clean left %s in the source", name)
		}
	}
}

// A new item beside a delivered one is copied; the delivered one is not.
func TestHarvestRerunCopiesOnlyWhatIsNew(t *testing.T) {
	tgt, src := rerunStores(t)
	rerunHarvest(t, tgt, src, false)
	if err := src.Save(NewItem("ask-bbbb", "later", UrgencyNormal, StatusOpen, rerunFiled)); err != nil {
		t.Fatal(err)
	}
	res := rerunHarvest(t, tgt, src, true)
	if !equalStrings(res.Harvested, []string{"ask-bbbb"}) || !equalStrings(res.AlreadyDelivered, []string{rerunID}) {
		t.Fatalf("got %+v", res)
	}
	if ids, _ := src.ListIDs(); len(ids) != 0 {
		t.Errorf("clean left %v in the source", ids)
	}
}

// Whatever the source holds that the target does not account for keeps
// all of the item's source files under --clean, names the item under
// Differs, and is not carried. An unrelated new item still goes through.
func TestHarvestCleanKeepsWhatTheTargetLacks(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, tgt, src *FileStore)
		reason string
	}{
		{"source title edited", func(t *testing.T, tgt, src *FileStore) {
			rerunEdit(t, src, func(it *Item) { it.Title = "Rotate both keys" })
		}, "title"},
		{"source body edited", func(t *testing.T, tgt, src *FileStore) {
			rerunEdit(t, src, func(it *Item) { it.Body += "\n\nx" })
		}, "body"},
		{"target body edited", func(t *testing.T, tgt, src *FileStore) {
			rerunEdit(t, tgt, func(it *Item) { it.Body = "corrected" })
		}, "body"},
		{"source gained a subscription", func(t *testing.T, tgt, src *FileStore) {
			if _, err := src.Subscribe(rerunID, []string{EventClose}, "late", nil, rerunFiled); err != nil {
				t.Fatal(err)
			}
		}, "1 subscription(s) not in the target"},
		{"target copy arrived without its subscriptions", func(t *testing.T, tgt, src *FileStore) {
			if err := os.Remove(filepath.Join(tgt.Root(), "subs", rerunID+".json")); err != nil {
				t.Fatal(err)
			}
		}, "1 subscription(s) not in the target"},
		{"target subscriptions unreadable", func(t *testing.T, tgt, src *FileStore) {
			rerunWrite(t, tgt, "subs/"+rerunID+".json", "{not json")
		}, "subscriptions unreadable in the target"},
		{"source fire gained its result", func(t *testing.T, tgt, src *FileStore) {
			rerunWrite(t, src, "fires/"+rerunID+".jsonl", rerunStarted+rerunResult)
		}, "1 fire record line(s) not in the target"},
		{"target copy arrived without its fire record", func(t *testing.T, tgt, src *FileStore) {
			if err := os.Remove(filepath.Join(tgt.Root(), "fires", rerunID+".jsonl")); err != nil {
				t.Fatal(err)
			}
		}, "1 fire record line(s) not in the target"},
		{"target fire record unreadable", func(t *testing.T, tgt, src *FileStore) {
			p := filepath.Join(tgt.Root(), "fires", rerunID+".jsonl")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}, "fire record unreadable in the target"},
		{"source fire still running", func(t *testing.T, tgt, src *FileStore) {
			// The target holds the same line, so only the clock says the
			// result is still to come.
			old := harvestNow
			t.Cleanup(func() { harvestNow = old })
			harvestNow = func() time.Time { return time.Date(2026, 5, 15, 10, 30, 10, 0, time.UTC) }
		}, "a handler may still be running"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tgt, src := rerunStores(t)
			rerunHarvest(t, tgt, src, false)
			tc.change(t, tgt, src)
			tgtItem, srcBefore := hstrayFiles(t, tgt)[rerunID+".json"], substrayTree(t, src)
			if err := src.Save(NewItem("ask-bbbb", "later", UrgencyNormal, StatusOpen, rerunFiled)); err != nil {
				t.Fatal(err)
			}

			res := rerunHarvest(t, tgt, src, true)
			if !equalStrings(res.Harvested, []string{"ask-bbbb"}) || !equalStrings(res.AlreadyDelivered, []string{rerunID}) {
				t.Errorf("got %+v", res)
			}
			if len(res.Differs) != 1 || res.Differs[0].ID != rerunID || !strings.Contains(strings.Join(res.Differs[0].Reasons, ", "), tc.reason) {
				t.Fatalf("Differs = %+v, want %s for %q", res.Differs, rerunID, tc.reason)
			}
			// ask-bbbb is gone again; every file of the kept item is as it was.
			substraySame(t, "source", srcBefore, substrayTree(t, src))
			if got := hstrayFiles(t, tgt)[rerunID+".json"]; got != tgtItem {
				t.Errorf("the target item was rewritten:\n%s", got)
			}
		})
	}
}

// A running fire on a delivered item does not refuse the run either way:
// nothing of that item is copied.
func TestHarvestRunningFireOnDeliveredItemDoesNotRefuse(t *testing.T) {
	tgt, src := rerunStores(t)
	rerunHarvest(t, tgt, src, false)
	live := strings.NewReplacer("cafbd927", "00000002", "2026-05-15T10:30:00Z", time.Now().UTC().Format(time.RFC3339)).Replace(rerunStarted)
	rerunWrite(t, src, "fires/"+rerunID+".jsonl", rerunStarted+live)
	before := substrayTree(t, src)
	for _, clean := range []bool{false, true} {
		if res := rerunHarvest(t, tgt, src, clean); len(res.Differs) != 1 {
			t.Errorf("clean=%v: Differs = %+v, want the item", clean, res.Differs)
		}
		substraySame(t, "source", before, substrayTree(t, src))
	}
}

// A source id the target holds in a file nobody can read is neither
// assumed delivered nor assumed another item: the run is refused.
func TestHarvestRefusesUnreadableTargetItem(t *testing.T) {
	tgt, src := rerunStores(t)
	rerunHarvest(t, tgt, src, false)
	if err := src.Save(NewItem("ask-bbbb", "later", UrgencyNormal, StatusOpen, rerunFiled)); err != nil {
		t.Fatal(err)
	}
	rerunWrite(t, tgt, "items/"+rerunID+".json", "{not json")
	tgtBefore, srcBefore := substrayTree(t, tgt), substrayTree(t, src)
	for _, clean := range []bool{false, true} {
		_, err := harvestFull(t, tgt, src, clean)
		if !errors.Is(err, ErrUnreadableTarget) || !strings.Contains(err.Error(), rerunID) {
			t.Fatalf("clean=%v: got %v, want ErrUnreadableTarget naming %s", clean, err, rerunID)
		}
		substraySame(t, "target", tgtBefore, substrayTree(t, tgt))
		substraySame(t, "source", srcBefore, substrayTree(t, src))
	}
}

// A copy that fails on the subs file or the fire record leaves no item in
// the target, removes nothing from the source, and is finished by a retry.
// The directory in the way fails the write whatever user runs the test.
func TestHarvestFailedCopyLeavesNoItemAndRetries(t *testing.T) {
	for _, blocked := range []string{"subs/" + rerunID + ".json", "fires/" + rerunID + ".jsonl"} {
		t.Run(blocked, func(t *testing.T) {
			tgt, src := rerunStores(t)
			want := substrayTree(t, src)
			dir := filepath.Join(tgt.Root(), blocked)
			if err := os.MkdirAll(filepath.Join(dir, "x"), 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := harvestFull(t, tgt, src, true); err == nil {
				t.Fatal("the harvest went through a directory in the way")
			}
			if ids, err := tgt.ListIDs(); err != nil || len(ids) != 0 {
				t.Errorf("the failed copy left items %v (%v)", ids, err)
			}
			substraySame(t, "source", want, substrayTree(t, src))

			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			if res := rerunHarvest(t, tgt, src, true); !equalStrings(res.Harvested, []string{rerunID}) {
				t.Fatalf("retry: %+v", res)
			}
			got := substrayTree(t, tgt)
			for name, b := range want {
				if name != configFile && got[name] != b {
					t.Errorf("target %s = %q, want the source's %q", name, got[name], b)
				}
			}
		})
	}
}

// Subs and fires files already in the target under an id it has no item
// for are replaced by the source's, or removed when the source has none:
// the item must not take on a subscription that is not its own.
func TestHarvestLeftoverTargetFilesDoNotAttach(t *testing.T) {
	leftoverSubs := `{"schema_version":"1","item":"` + rerunID + `","subscriptions":[{"id":"deadbeef","events":["resolve"],"handler":"planted","args":{},"added_at":"2026-05-15T11:00:00Z"}]}`
	for _, bare := range []bool{false, true} {
		tgt, src := rerunStores(t)
		if bare {
			for _, d := range []string{"subs", "fires"} {
				if err := os.RemoveAll(filepath.Join(src.Root(), d)); err != nil {
					t.Fatal(err)
				}
			}
		}
		rerunWrite(t, tgt, "subs/"+rerunID+".json", leftoverSubs)
		rerunWrite(t, tgt, "fires/"+rerunID+".jsonl", strings.ReplaceAll(rerunStarted, "cafbd927", "00000003"))
		// Another id's files are nobody's business here.
		rerunWrite(t, tgt, "subs/ask-dddd.json", "other")
		want := substrayTree(t, src)

		rerunHarvest(t, tgt, src, false)
		got := substrayTree(t, tgt)
		for _, name := range []string{"subs/" + rerunID + ".json", "fires/" + rerunID + ".jsonl"} {
			if got[name] != want[name] {
				t.Errorf("source without files %v: target %s = %q, want %q", bare, name, got[name], want[name])
			}
			if _, there := got[name]; there == bare {
				t.Errorf("source without files %v: target %s present: %v", bare, name, there)
			}
		}
		if got["subs/ask-dddd.json"] != "other" {
			t.Errorf("another id's subs file was touched")
		}
	}
}

// A fires directory that is a symlink is never followed to delete.
func TestHarvestLeftoverRemovalDoesNotFollowFiresSymlink(t *testing.T) {
	tgt, src := rerunStores(t)
	for _, d := range []string{"subs", "fires"} {
		if err := os.RemoveAll(filepath.Join(src.Root(), d)); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	victim := filepath.Join(outside, rerunID+".jsonl")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tgt.Root(), "fires")); err != nil {
		t.Fatal(err)
	}
	rerunHarvest(t, tgt, src, false)
	if _, err := os.Stat(victim); err != nil {
		t.Errorf("a file outside the store was removed: %v", err)
	}
}

// A delete that fails part-way leaves the source item, so the next run
// finds it and finishes.
func TestHarvestFailedCleanIsFinishedByRerun(t *testing.T) {
	tgt, src := rerunStores(t)
	rerunHarvest(t, tgt, src, false)
	fires := filepath.Join(src.Root(), "fires")
	if err := os.Chmod(fires, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(fires, 0o755) })
	if os.Geteuid() == 0 {
		t.Skip("root removes files from a read-only directory")
	}
	if _, err := harvestFull(t, tgt, src, true); err == nil {
		t.Fatal("the clean went through a read-only directory")
	}
	if ids, _ := src.ListIDs(); !equalStrings(ids, []string{rerunID}) {
		t.Fatalf("the failed clean left source items %v, want %s", ids, rerunID)
	}
	if err := os.Chmod(fires, 0o755); err != nil {
		t.Fatal(err)
	}
	if res := rerunHarvest(t, tgt, src, true); len(res.Differs) != 0 {
		t.Fatalf("re-run: %+v", res)
	}
	for name := range substrayTree(t, src) {
		if name != configFile {
			t.Errorf("the re-run left %s in the source", name)
		}
	}
}

// TestHarvestRefusesSharedDirectories: a source whose items/ is the
// target's own items/ through a symlink has every item "delivered", and
// --clean would remove the only copy. A source directory that is a symlink
// or no directory, and one the target's path leads to, each refuse the run
// before anything is written or removed.
func TestHarvestRefusesSharedDirectories(t *testing.T) {
	link := func(t *testing.T, from, to string) {
		t.Helper()
		if err := os.RemoveAll(from); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"items", "subs", "fires"} {
		for _, tc := range []struct {
			name  string
			setup func(t *testing.T, tgt, src *FileStore)
			want  string
		}{
			{"source is a symlink to the target's", func(t *testing.T, tgt, src *FileStore) {
				link(t, filepath.Join(src.Root(), d), filepath.Join(tgt.Root(), d))
			}, "source .ask/" + d + " is a symlink"},
			{"target is a symlink to the source's", func(t *testing.T, tgt, src *FileStore) {
				link(t, filepath.Join(tgt.Root(), d), filepath.Join(src.Root(), d))
			}, "source .ask/" + d + " and target .ask/" + d + " are the same directory"},
			{"source is a symlink elsewhere", func(t *testing.T, tgt, src *FileStore) {
				link(t, filepath.Join(src.Root(), d), t.TempDir())
			}, "source .ask/" + d + " is a symlink"},
			{"source is a file", func(t *testing.T, tgt, src *FileStore) {
				if err := os.RemoveAll(filepath.Join(src.Root(), d)); err != nil {
					t.Fatal(err)
				}
				rerunWrite(t, src, d, "")
			}, "source .ask/" + d + " is not a directory"},
		} {
			t.Run(d+": "+tc.name, func(t *testing.T) {
				tgt, src := rerunStores(t)
				rerunHarvest(t, tgt, src, false)
				tc.setup(t, tgt, src)
				tgtBefore, srcBefore := rerunRead(t, tgt), rerunRead(t, src)
				for _, clean := range []bool{false, true} {
					_, err := harvestFull(t, tgt, src, clean)
					if !errors.Is(err, ErrSharedDirs) || !strings.Contains(err.Error(), tc.want) {
						t.Errorf("clean=%v: got %v, want ErrSharedDirs saying %q", clean, err, tc.want)
					}
					if got := rerunRead(t, tgt); got != tgtBefore {
						t.Fatalf("clean=%v: target now %q, was %q", clean, got, tgtBefore)
					}
					if got := rerunRead(t, src); got != srcBefore {
						t.Fatalf("clean=%v: source now %q, was %q", clean, got, srcBefore)
					}
				}
			})
		}
	}
}

// rerunRead returns what the item's three files hold, read through any
// symlink on the way.
func rerunRead(t *testing.T, s *FileStore) [3]string {
	t.Helper()
	var out [3]string
	for i, rel := range []string{"items/" + rerunID + ".json", "subs/" + rerunID + ".json", "fires/" + rerunID + ".jsonl"} {
		b, err := os.ReadFile(filepath.Join(s.Root(), rel))
		if err != nil {
			out[i] = "unreadable"
			continue
		}
		out[i] = string(b)
	}
	return out
}

// A single source file that is a hard link to the target's: --clean removes
// the link and the target keeps its data. One that is a symlink refuses the
// run. The other way round, a target file that is a
// symlink to the source's, removing the source would leave the target
// nothing, so the source is kept.
func TestHarvestCleanLinkedFiles(t *testing.T) {
	files := []string{"items/" + rerunID + ".json", "subs/" + rerunID + ".json", "fires/" + rerunID + ".jsonl"}
	for _, rel := range files {
		for _, tc := range []struct {
			name            string
			link            func(old, new string) error
			fromTarget      bool // the target's file is the link
			refused, differ bool
		}{
			{name: "source hard link", link: os.Link},
			{name: "source symlink", link: os.Symlink, refused: true},
			{name: "target hard link", link: os.Link, fromTarget: true},
			{name: "target symlink", link: os.Symlink, fromTarget: true, differ: true},
		} {
			t.Run(rel+": "+tc.name, func(t *testing.T) {
				tgt, src := rerunStores(t)
				rerunHarvest(t, tgt, src, false)
				real, linked := filepath.Join(tgt.Root(), rel), filepath.Join(src.Root(), rel)
				if tc.fromTarget {
					real, linked = linked, real
				}
				if err := os.Remove(linked); err != nil {
					t.Fatal(err)
				}
				if err := tc.link(real, linked); err != nil {
					t.Fatal(err)
				}
				tgtBefore, srcBefore := rerunRead(t, tgt), rerunRead(t, src)

				res, err := harvestFull(t, tgt, src, true)
				if got := rerunRead(t, tgt); got != tgtBefore {
					t.Fatalf("the target lost data: now %q, was %q", got, tgtBefore)
				}
				if tc.refused {
					if !errors.Is(err, ErrUnreadableSource) || !errors.Is(err, ErrUnsafeSource) {
						t.Fatalf("got %v, want ErrUnreadableSource for ErrUnsafeSource", err)
					}
				} else if err != nil {
					t.Fatal(err)
				} else if len(res.Differs) > 0 != tc.differ {
					t.Errorf("Differs = %+v, want any: %v", res.Differs, tc.differ)
				}
				want := srcBefore
				if !tc.refused && !tc.differ {
					want = [3]string{"unreadable", "unreadable", "unreadable"}
				}
				if got := rerunRead(t, src); got != want {
					t.Errorf("source now %q, want %q", got, want)
				}
			})
		}
	}
}

// Every item field: what the source holds and the target does not keeps
// the source under --clean and is not carried. The target moving on while
// the source is still open is no difference.
func TestHarvestCleanComparesEveryField(t *testing.T) {
	str := func(s string) *string { return &s }
	later := rerunFiled.Add(time.Hour)
	resolved := func(it *Item) { _ = Resolve(it, "found it in the vault", later) }
	closed := func(it *Item) { _ = Close(it, "no longer needed", later) }
	cases := []struct {
		name     string
		src, tgt func(*Item)
		reasons  string // "" when the source is removed
	}{
		{"both open", nil, nil, ""},
		{"target resolved", nil, resolved, ""},
		{"target closed", nil, closed, ""},
		{"target resolved, verified and closed", nil, func(it *Item) {
			resolved(it)
			_ = Close(it, "", later)
			it.VerifiedAt, it.VerificationOutput = &later, str("ok")
		}, ""},
		{"the same resolution on both", resolved, resolved, ""},

		{"source resolved", resolved, nil, "status, resolution_note, resolved_at"},
		{"source closed", closed, nil, "status, resolution_note, closed_at"},
		{"both resolved, other notes", resolved, func(it *Item) { _ = Resolve(it, "other", later) }, "resolution_note"},
		{"both resolved, only the target has a note", func(it *Item) { _ = Resolve(it, "", later) }, resolved, "resolution_note"},
		{"both resolved, other times", resolved, func(it *Item) { _ = Resolve(it, "found it in the vault", later.Add(1)) }, "resolved_at"},
		{"source verified", func(it *Item) { resolved(it); it.VerifiedAt = &later }, resolved, "verified_at"},
		{"source resolved and reopened", func(it *Item) { resolved(it); _ = Reopen(it, "verifier said no", later) }, nil, "resolution_note, verification_output"},

		{"urgency", func(it *Item) { it.Urgency = UrgencyBlocker }, nil, "urgency"},
		{"filed_by", func(it *Item) { it.FiledBy = str("x") }, nil, "filed_by"},
		{"recipient", func(it *Item) { it.Recipient = str("x") }, nil, "recipient"},
		{"tracker_ref", func(it *Item) { it.TrackerRef = str("x") }, nil, "tracker_ref"},
		{"verifier added", func(it *Item) { it.Verifier = &Verifier{Type: VerifierShell, Command: "true", TimeoutSeconds: 60} }, nil, "verifier"},
		{"verifier only in the target", nil, func(it *Item) { it.Verifier = &Verifier{Type: VerifierShell, Command: "true", TimeoutSeconds: 60} }, "verifier"},
		{"links", func(it *Item) { it.Links = []Link{{Label: "a", URL: "b"}} }, nil, "links"},
		{"blocks", func(it *Item) { it.Blocks = []string{"act-3c89"} }, nil, "blocks"},
		{"verifier added, target resolved", func(it *Item) { it.Verifier = &Verifier{Type: VerifierShell, Command: "true", TimeoutSeconds: 60} }, resolved, "verifier"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tgt, src := rerunStores(t)
			rerunHarvest(t, tgt, src, false)
			if tc.src != nil {
				rerunEdit(t, src, tc.src)
			}
			if tc.tgt != nil {
				rerunEdit(t, tgt, tc.tgt)
			}
			tgtBefore, srcBefore := rerunRead(t, tgt), rerunRead(t, src)
			res := rerunHarvest(t, tgt, src, true)
			got := ""
			for _, d := range res.Differs {
				got += strings.Join(d.Reasons, ", ")
			}
			if got != tc.reasons {
				t.Errorf("reasons %q, want %q", got, tc.reasons)
			}
			want := srcBefore
			if tc.reasons == "" {
				want = [3]string{"unreadable", "unreadable", "unreadable"}
			}
			if s := rerunRead(t, src); s != want {
				t.Errorf("source now %q, want %q", s, want)
			}
			if g := rerunRead(t, tgt); g != tgtBefore {
				t.Errorf("target was changed: %q, was %q", g, tgtBefore)
			}
		})
	}
}
