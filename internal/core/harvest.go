package core

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrIDCollision is returned by Harvest when the source store contains one
// or more ids that the target store holds for a different item: one with
// another created_at. (The same id with the same created_at is the same
// item, delivered before, and is no error.) The error wraps the
// list of colliding ids so callers can surface them to the human; neither
// store is mutated when this error fires (Harvest is preflighted).
var ErrIDCollision = errors.New("id collisions in target")

// ErrUnreadableTarget is returned by Harvest when the target holds a
// source item's id in a file that cannot be read. Whether that is an
// earlier delivery or a collision cannot be told, so neither is assumed.
// The message names every such id with its reason; neither store is
// mutated when this error fires.
var ErrUnreadableTarget = errors.New("unreadable target item(s)")

// ErrUnreadableSource is returned by Harvest when one or more source items
// cannot be read (corrupt JSON, an unsupported schema_version, an I/O
// error). The message names every such id with its reason; neither store
// is mutated when this error fires.
var ErrUnreadableSource = errors.New("unreadable source item(s)")

// ErrStrayTarget is returned by Harvest when the target's items directory
// holds an entry whose name matches a source item's file name
// (`<id>.json`) case-insensitively without being exactly that name:
// ASK-AAAB.json against ask-aaab. On a case-insensitive filesystem the
// copy would be written into that entry and keep its name, so the
// harvested ask would be unreadable in the target (act-f9ab23). The
// same holds for the target's subs directory and the subs file of a
// source item that has subscriptions; such a file is named as
// subs/<file> (act-48158e). And for the target's fires directory and the
// fires file of a source item that has one, named as fires/<file>. The
// message names each such file; neither store is mutated.
var ErrStrayTarget = errors.New("target file differs from a source item's only in case")

// ErrSharedDirs is returned by Harvest when the source's items, subs or
// fires directory is a symlink or not a directory, or is the same
// directory as one of the target's. Then a source file may be the target's
// own: every item would read as delivered, and --clean would delete the
// only copy. The message names each such directory; neither store is
// mutated.
var ErrSharedDirs = errors.New("source files may not be the source's own")

// ErrFireRunning is returned by Harvest when a source item has a fire
// whose handler may still be running: a started line with no result line,
// written less than FireRunningWindow ago. The runner takes no lock, so
// its result line would land in the source store after the copy, and with
// --clean re-create the source record holding that line alone, while the
// target kept a fire that reads as died (act-afab33). The message names
// each such item and fire; neither store is mutated. A started line older
// than the window is a dead fire and does not refuse.
var ErrFireRunning = errors.New("a handler is still running")

// harvestNow is the clock Harvest measures a fire's age against. Tests
// replace it.
var harvestNow = time.Now

// runningFires returns one "<id> (fire <fire>, handler <name>, started
// <n> s ago)" entry for every fire in record with no result line that
// started within FireRunningWindow of now. A started time ahead of now
// by less than the window counts as running, as `ask show` reads it;
// further ahead it is a broken clock, not a running handler.
func runningFires(id string, record []byte, now time.Time) []string {
	fires, _ := parseFires(id, record)
	var out []string
	for _, f := range fires {
		if f.State != FireStateStarted {
			continue
		}
		age := now.Sub(f.StartedAt)
		if age >= FireRunningWindow || age <= -FireRunningWindow {
			continue
		}
		if age < 0 {
			age = 0
		}
		out = append(out, fmt.Sprintf("%s (fire %s, handler %s, started %d s ago)",
			id, f.Fire, safeHandlerName(f.Handler), int(age/time.Second)))
	}
	return out
}

// safeHandlerName is a handler name read from a fire record, made safe
// for the line of text a refusal prints. The record is a file on disk,
// possibly harvested from another store, so the name is not trusted: one
// in the handler name shape is printed as is, and anything else is cut to
// 64 bytes and printed Go-quoted, which escapes control characters,
// escape sequences and the invisible ones that reorder or hide text. The
// id and fire id need no such care: the id came from the listing and was
// checked, and parseFireLine admits only 8-hex fire ids.
func safeHandlerName(name string) string {
	if handlerNameRe.MatchString(name) {
		return name
	}
	if len(name) > 64 {
		cut := 64
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut] + "..."
	}
	return fmt.Sprintf("%q", name)
}

// strayTargetTwins returns one "<label><file> (source <id>)" entry for
// every name in target's subdir (items, subs or fires) that a source id's
// file name (<id><ext>) matches under case folding but not exactly. It compares names and
// never probes the filesystem, so the answer is the same whether or not
// the filesystem folds case. Directories count: a name is in the way
// whatever it names.
func strayTargetTwins(target *FileStore, subdir, label, ext string, srcIDs []string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(target.root, subdir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read target %s dir: %w", subdir, err)
	}
	var twins []string
	for _, e := range entries {
		for _, id := range srcIDs {
			if want := id + ext; e.Name() != want && strings.EqualFold(e.Name(), want) {
				twins = append(twins, fmt.Sprintf("%s%s (source %s)", label, e.Name(), id))
			}
		}
	}
	sort.Strings(twins)
	return twins, nil
}

// unreadableItems is the per-item failure list behind ErrUnreadableSource
// and ErrUnreadableTarget:
// one line of text for the human, while Unwrap keeps each cause (e.g.
// ErrUnsupportedSchemaVersion) reachable through errors.Is.
type unreadableItems []error

func (u unreadableItems) Error() string {
	parts := make([]string, len(u))
	for i, e := range u {
		parts[i] = e.Error()
	}
	return strings.Join(parts, "; ")
}

func (u unreadableItems) Unwrap() []error { return u }

// HarvestResult summarizes a Harvest operation. Its slices are sorted by id
// and never nil.
type HarvestResult struct {
	// Harvested holds the ids copied from source to target by this run.
	Harvested []string
	// AlreadyDelivered holds the source ids the target already held as the
	// same item. Nothing was written for them.
	AlreadyDelivered []string
	// Differs holds those of AlreadyDelivered whose source copy is not
	// accounted for by the target. Their source files are never removed.
	// HarvestUntrusted can name an item of Harvested here too: one whose
	// source holds text that was neither imported nor shown in full.
	Differs []HarvestDiff
	// Cleaned reports whether the source-side delete pass ran. It covers
	// Harvested and AlreadyDelivered, less Differs.
	Cleaned bool

	// The rest is filled by HarvestUntrusted alone.

	// Skipped holds the source ids that are not open. Nothing was written
	// for them and their source files are never removed.
	Skipped []string
	// VerifiersRemoved holds the verifier of every other source item that
	// has one, on every run, so that the run that deletes the source has
	// named what is lost with it.
	VerifiersRemoved []RemovedVerifier
	// NotImported names what else those items have that was left out.
	NotImported []HarvestDiff
}

// RemovedVerifier is a verifier command that was not imported, as text
// that is safe to print (see shownText).
type RemovedVerifier struct {
	ID      string `json:"id"`
	Command string `json:"command"`
}

// HarvestDiff is one item whose source copy was kept, with what the
// target's copy does not account for.
type HarvestDiff struct {
	ID      string
	Reasons []string
}

// harvestItem is one source item as the validation pass read it.
type harvestItem struct {
	id   string // the id the file was listed under, never one out of its contents
	item *Item
	subs *SubsFile
	// fires holds the record lines of the fire record; nil when the item
	// has none, never nil for a record that exists, even an empty one.
	fires   []byte
	running []string // fires whose handler may still be running

	// Set for an item of an UntrustedSource only; item is then what is
	// imported, not what the source holds.
	untrusted   bool
	skip        bool             // not open: not imported and not removed
	verifier    *RemovedVerifier // left out
	notImported []string         // what else was left out
	unshown     []string         // left out, and not shown in full by the two above
	files       []string         // the source files --clean removes, in order
}

// harvestSource is the store a harvest reads: a FileStore whose content is
// taken as it is, or an UntrustedSource.
type harvestSource interface {
	lockable
	// lstat is os.Lstat of a path inside the store's directory.
	lstat(name string) (os.FileInfo, error)
	ListIDs() ([]string, error)
	// readSource reads one item and what comes with it, for validation.
	readSource(id string, now time.Time) (harvestItem, error)
	removeSource(it harvestItem) error
}

func (s *FileStore) lstat(name string) (os.FileInfo, error) {
	return os.Lstat(filepath.Join(s.root, name))
}

// readSource reads the item with its subscriptions and fire record.
func (s *FileStore) readSource(id string, now time.Time) (harvestItem, error) {
	it, err := s.Load(id)
	if err != nil {
		return harvestItem{}, err
	}
	f, err := s.LoadSubs(id)
	if err != nil {
		return harvestItem{}, err
	}
	record, hasRecord, err := s.readFiresFile(id)
	if err != nil {
		return harvestItem{}, err
	}
	src := harvestItem{id: id, item: it, subs: f}
	if hasRecord {
		src.fires, _ = fireRecordLines(record)
		src.running = runningFires(id, src.fires, now)
	}
	return src, nil
}

// checkHarvestDirs refuses, with ErrSharedDirs, a source whose files may
// belong to the target (or to anyone else): each of its three directories
// must be a real one, and none may be the same directory as any of the
// target's, however either path leads there. A missing directory is fine.
func checkHarvestDirs(target *FileStore, source harvestSource) error {
	subdirs := []string{itemsSubdir, subsSubdir, firesSubdir}
	tgtDirs := map[string]os.FileInfo{}
	for _, d := range subdirs {
		// Stat, not Lstat: a target directory may be a symlink, and what
		// matters is where it leads.
		fi, err := os.Stat(filepath.Join(target.root, d))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("stat target %s dir: %w", d, err)
		}
		tgtDirs[d] = fi
	}
	var problems []string
	for _, d := range subdirs {
		fi, err := source.lstat(d)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("stat source %s dir: %w", d, err)
		}
		if !fi.IsDir() {
			what := "not a directory"
			if fi.Mode()&os.ModeSymlink != 0 {
				what = "a symlink"
			}
			problems = append(problems, fmt.Sprintf("source .ask/%s is %s", d, what))
			continue
		}
		for _, td := range subdirs {
			if tfi, ok := tgtDirs[td]; ok && os.SameFile(fi, tfi) {
				problems = append(problems, fmt.Sprintf("source .ask/%s and target .ask/%s are the same directory", d, td))
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w, nothing copied or removed: %s", ErrSharedDirs, strings.Join(problems, ", "))
	}
	return nil
}

// deliveredDiff compares an already-delivered source item with the
// target's copy and says why the source files may not be removed; no
// reasons means the target holds everything the source has. Harvest
// carries nothing a second time, so whatever was added to the source after
// delivery exists there alone.
//
// Of the item, see itemDiff. Subscriptions and fire record lines must each
// be present in the target, which may hold more of its own. What cannot be
// read in the target is not known to be there, and a target file that is a
// symlink may lead to the very source file in question. A fire that may
// still be running will write its result into the source store, so its
// record stays.
//
// Of an untrusted source, what is compared is what was or would have been
// imported. The verifier and the recipient never are, so what the target
// holds there, a verifier someone read and restored for one, is its own.
func deliveredDiff(target *FileStore, src harvestItem, tgt *Item) []string {
	if src.untrusted {
		t := *tgt
		t.Verifier, t.Recipient = nil, nil
		tgt = &t
	}
	reasons := itemDiff(src.item, tgt)
	if target.isSymlink(itemsSubdir, src.id+".json") {
		reasons = append(reasons, "the target's item file is a symlink")
	}
	if len(src.subs.Subscriptions) > 0 {
		have, err := target.LoadSubs(src.id)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("subscriptions unreadable in the target: %v", err))
		} else if n := subsMissing(src.subs, have); n > 0 {
			reasons = append(reasons, fmt.Sprintf("%d subscription(s) not in the target", n))
		} else if target.isSymlink(subsSubdir, src.id+".json") {
			reasons = append(reasons, "the target's subs file is a symlink")
		}
	}
	if len(src.fires) > 0 {
		// readFiresFile refuses a symlink itself.
		have, _, err := target.readFiresFile(src.id)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("fire record unreadable in the target: %v", err))
		} else if n := fireLinesMissing(src.fires, have); n > 0 {
			reasons = append(reasons, fmt.Sprintf("%d fire record line(s) not in the target", n))
		}
	}
	if len(src.running) > 0 {
		reasons = append(reasons, "a handler may still be running")
	}
	return reasons
}

// isSymlink reports whether <subdir>/<name> in the store is a symlink.
func (s *FileStore) isSymlink(subdir, name string) bool {
	fi, err := os.Lstat(filepath.Join(s.root, subdir, name))
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// itemDiff names the fields of a delivered source item whose value the
// target does not hold. Every field the filer sets must be equal. The
// lifecycle fields are different, because the target is where the item is
// answered: a source still open while the target has moved on is the
// normal case and no difference. A source that is not open was acted on
// itself, so then each of them must be equal, and on an open one (a
// reopened item) any that is set must be.
func itemDiff(src, tgt *Item) []string {
	var out []string
	check := func(same bool, field string) {
		if !same {
			out = append(out, field)
		}
	}
	check(src.Title == tgt.Title, "title")
	check(src.Body == tgt.Body, "body")
	check(src.Urgency == tgt.Urgency, "urgency")
	check(samePtr(src.FiledBy, tgt.FiledBy), "filed_by")
	check(samePtr(src.Recipient, tgt.Recipient), "recipient")
	check(samePtr(src.TrackerRef, tgt.TrackerRef), "tracker_ref")
	check(sameVerifier(src.Verifier, tgt.Verifier), "verifier")
	check(slices.Equal(src.Links, tgt.Links), "links")
	check(slices.Equal(src.Blocks, tgt.Blocks), "blocks")

	open := src.Status == StatusOpen
	check(open || src.Status == tgt.Status, "status")
	check(open && src.ResolutionNote == nil || samePtr(src.ResolutionNote, tgt.ResolutionNote), "resolution_note")
	check(open && src.VerificationOutput == nil || samePtr(src.VerificationOutput, tgt.VerificationOutput), "verification_output")
	for _, f := range []struct {
		name     string
		src, tgt *time.Time
	}{
		{"resolved_at", src.ResolvedAt, tgt.ResolvedAt},
		{"verified_at", src.VerifiedAt, tgt.VerifiedAt},
		{"closed_at", src.ClosedAt, tgt.ClosedAt},
	} {
		same := f.src == nil && f.tgt == nil || f.src != nil && f.tgt != nil && f.src.Equal(*f.tgt)
		check(open && f.src == nil || same, f.name)
	}
	return out
}

// samePtr reports whether two optional strings are both unset or equal.
func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// subsMissing counts the subscriptions in src that have does not hold
// under the same id with the same handler, arguments and events.
func subsMissing(src, have *SubsFile) int {
	n := 0
	for i := range src.Subscriptions {
		found := false
		for j := range have.Subscriptions {
			if have.Subscriptions[j].ID == src.Subscriptions[i].ID &&
				have.Subscriptions[j].sameAs(&src.Subscriptions[i]) {
				found = true
				break
			}
		}
		if !found {
			n++
		}
	}
	return n
}

// fireLinesMissing counts the record lines in src that are not, byte for
// byte, record lines of have.
func fireLinesMissing(src, have []byte) int {
	have, _ = fireRecordLines(have)
	held := map[string]bool{}
	for _, l := range bytes.Split(have, []byte{'\n'}) {
		held[string(l)] = true // the empty tail of the split included
	}
	n := 0
	for _, l := range bytes.Split(src, []byte{'\n'}) {
		if !held[string(l)] {
			n++
		}
	}
	return n
}

// deliver writes one item the target does not hold: its subscriptions and
// fire record first and the item last, so that an item present in the
// target has everything that came with it, and a write that fails part-way
// leaves no item to stop the retry. A subs or fires file already in the
// target under this id belongs to no item. It is replaced, or removed when
// the source has none, so the item never takes on a subscription or a
// history that is not its own.
func (s *FileStore) deliver(it harvestItem) error {
	if len(it.subs.Subscriptions) > 0 {
		if err := s.saveSubs(it.subs); err != nil {
			return fmt.Errorf("write target subscriptions %s: %w", it.id, err)
		}
	} else if err := s.removeLeftover(subsSubdir, it.id+".json"); err != nil {
		return fmt.Errorf("remove leftover target subscriptions %s: %w", it.id, err)
	}
	if it.fires != nil {
		if err := s.writeFiresFile(it.id, it.fires); err != nil {
			return fmt.Errorf("write target fire record %s: %w", it.id, err)
		}
	} else if err := s.removeLeftover(firesSubdir, it.id+".jsonl"); err != nil {
		return fmt.Errorf("remove leftover target fire record %s: %w", it.id, err)
	}
	if err := s.Save(it.item); err != nil {
		return fmt.Errorf("write target %s: %w", it.id, err)
	}
	return nil
}

// removeLeftover removes name from the store's subdir when the directory
// lists exactly that name. It never probes the path, which on a filesystem
// that folds case would remove a file spelled another way.
func (s *FileStore) removeLeftover(subdir, name string) error {
	dir := filepath.Join(s.root, subdir)
	if fi, err := os.Lstat(dir); err == nil && subdir == firesSubdir && !fi.IsDir() {
		// A symlink where fires/ should be is refused by every read of a
		// fire record, so nothing in it can pass for the item's, and it is
		// not followed to delete outside the store.
		return nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s dir: %w", subdir, err)
	}
	for _, e := range entries {
		if e.Name() == name {
			return os.Remove(filepath.Join(dir, name))
		}
	}
	return nil
}

// removeSource deletes a source item's files, the item last, so that a
// delete that fails part-way leaves an item the next run finds and
// finishes.
func (s *FileStore) removeSource(it harvestItem) error {
	subsPath, err := s.subsPath(it.id)
	if err != nil {
		return fmt.Errorf("cleanup source: %w", err)
	}
	if err := os.Remove(subsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cleanup source subscriptions %s: %w", it.id, err)
	}
	// Only a record that was read, and so is in the target, is removed.
	if it.fires != nil {
		firesPath, err := s.firesPath(it.id)
		if err != nil {
			return fmt.Errorf("cleanup source: %w", err)
		}
		if err := os.Remove(firesPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cleanup source fire record %s: %w", it.id, err)
		}
	}
	path, err := s.itemPath(it.id)
	if err != nil {
		return fmt.Errorf("cleanup source: %w", err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cleanup source %s: %w", it.id, err)
	}
	return nil
}

// Harvest copies every item from source that target does not hold yet
// into target. It is the primitive
// that lets an orchestrator surface asks filed in a worktree-dispatched
// subagent's .ask/ (the source) into the main checkout's .ask/ (the
// target) so the human sees them. Worktree .ask/ stores are independent
// from main's because .ask/ is gitignored and each worktree's `ask init`
// creates its own project_id.
//
// Behavior:
//   - Directory check, before anything else: a source directory that is a
//     symlink, or is one of the target's own, refuses the run
//     (ErrSharedDirs, see checkHarvestDirs).
//   - Validation pass: every source item is Load'd via the canonical
//     schema before anything is written. If any is unreadable, returns
//     ErrUnreadableSource naming every unreadable id; neither store is
//     touched. Harvest never skips an unreadable item — skipping plus
//     clean would lose an ask.
//     That includes a file whose `id` member is not the id it is named
//     for (ErrIDMismatch): ids are matched against the target by file
//     name, so a file claiming another id would otherwise be written
//     wherever its contents say (act-7ee74d).
//     Each item's subscriptions (.ask/subs/<id>.json) are read in the same
//     pass; an unreadable subs file fails the harvest the same way. So is
//     its fire record (.ask/fires/<id>.jsonl), and so does that fail it.
//   - Identity: across stores an item is its (id, created_at) pair. A
//     source id the target holds with the same created_at was delivered
//     before: nothing is written for it, whatever changed on either side,
//     and it is listed under AlreadyDelivered. With another created_at it
//     is a collision (ErrIDCollision), and in a target file that cannot be
//     read it could be either (ErrUnreadableTarget); both refuse the whole
//     run. One error carries every refusal that applies.
//   - A target file whose name differs from a file this run would write
//     only in case refuses the run (ErrStrayTarget, naming the file):
//     items/, and subs/ and fires/ for an item that has such a file
//     (act-48158e).
//   - An item to be copied whose fire record holds a fire that may still
//     be running (a started line with no result, younger than
//     FireRunningWindow) refuses the run too (ErrFireRunning, naming the
//     item and fire): the runner takes no lock and would write its result
//     into the source after the copy (act-afab33). On an already-delivered
//     item it refuses nothing, since nothing is copied; it keeps the
//     source files (see deliveredDiff).
//   - Copy pass: see deliver. Of the fire record it writes
//     its record lines as they were written, and no other line (see
//     fireRecordLines), so nothing but fire record lines is written into
//     the target. Without the record, an item whose handler ran would
//     read in the target as one whose fire was missed. Harvest cannot
//     tell whether a handler really ran: a carried record is the source
//     store's account, as its items and subscriptions are.
//   - Optional cleanup: when clean is true, after every copy succeeds the
//     source files (item, subscriptions and fire record) of every item
//     the target now fully holds are removed: those just copied, and those
//     delivered before that deliveredDiff finds nothing against. The two
//     passes are ordered (all writes
//     first, then all deletes) so a copy failure never leaves a source
//     item deleted without a corresponding target copy.
//
// Both stores' locks are held for the whole operation, taken in path order
// (spec §8), so no other writer changes either store between the pre-flight
// and the last copy or delete.
//
// An empty source returns empty lists with no error.
func Harvest(target, source *FileStore, clean bool) (*HarvestResult, error) {
	return harvest(target, source, clean, nil)
}

// harvest is Harvest and HarvestUntrusted. beforeClean, when not nil, is
// called once everything is copied and nothing is removed yet.
func harvest(target *FileStore, source harvestSource, clean bool, beforeClean func(*HarvestResult)) (*HarvestResult, error) {
	unlock, err := lockStores(target, source)
	if err != nil {
		return nil, err
	}
	defer unlock()

	if err := checkHarvestDirs(target, source); err != nil {
		return nil, err
	}

	srcIDs, err := source.ListIDs()
	if err != nil {
		return nil, fmt.Errorf("list source items: %w", err)
	}
	sort.Strings(srcIDs)

	tgtIDs, err := target.ListIDs()
	if err != nil {
		return nil, fmt.Errorf("list target items: %w", err)
	}
	tgtSet := make(map[string]struct{}, len(tgtIDs))
	for _, id := range tgtIDs {
		tgtSet[id] = struct{}{}
	}

	// Validate before writing: read every source item first, so one
	// unreadable item fails the whole harvest with the target untouched
	// rather than leaving the items that sorted ahead of it copied
	// (act-f80d7a). Every problem is reported, not just the first
	// (act-16ad85).
	var fresh, delivered []harvestItem // not in the target yet; there already
	res := &HarvestResult{
		Harvested: []string{}, AlreadyDelivered: []string{}, Differs: []HarvestDiff{}, Cleaned: clean,
		Skipped: []string{}, VerifiersRemoved: []RemovedVerifier{}, NotImported: []HarvestDiff{},
	}
	var collisions []string
	var unreadable, unreadableTgt unreadableItems
	now := harvestNow()
	for _, id := range srcIDs {
		if checkID(id) != nil {
			// A stray: its name is not an id, so the report names the
			// file, in the words List and ResolvePrefix use (act-5f279f).
			unreadable = append(unreadable, fmt.Errorf(
				"%w: stray file in .ask/items/ not named for an id: %s.json", ErrInvalidID, id))
			continue
		}
		src, err := source.readSource(id, now)
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("%s: %w", id, err))
			continue
		}
		if src.skip {
			res.Skipped = append(res.Skipped, id)
			continue
		}
		if src.verifier != nil {
			res.VerifiersRemoved = append(res.VerifiersRemoved, *src.verifier)
		}
		if len(src.notImported) > 0 {
			res.NotImported = append(res.NotImported, HarvestDiff{ID: id, Reasons: src.notImported})
		}
		if _, held := tgtSet[id]; !held {
			fresh = append(fresh, src)
			if len(src.unshown) > 0 {
				res.Differs = append(res.Differs, HarvestDiff{ID: id, Reasons: src.unshown})
			}
			continue
		}
		tgt, err := target.Load(id)
		if err != nil {
			unreadableTgt = append(unreadableTgt, fmt.Errorf("%s: %w", id, err))
			continue
		}
		if !tgt.CreatedAt.Equal(src.item.CreatedAt) {
			collisions = append(collisions, id)
			continue
		}
		delivered = append(delivered, src)
		if reasons := append(deliveredDiff(target, src, tgt), src.unshown...); len(reasons) > 0 {
			res.Differs = append(res.Differs, HarvestDiff{ID: id, Reasons: reasons})
		}
	}

	// Only a file the copy pass would write can land in a stray: an item
	// already delivered writes nothing, and one with no subscriptions
	// writes nothing under subs/.
	var freshIDs, subbed, fired, running []string
	for _, src := range fresh {
		freshIDs = append(freshIDs, src.id)
		if len(src.subs.Subscriptions) > 0 {
			subbed = append(subbed, src.id)
		}
		if src.fires != nil {
			fired = append(fired, src.id)
		}
		running = append(running, src.running...)
	}
	twins, err := strayTargetTwins(target, itemsSubdir, "", ".json", freshIDs)
	if err != nil {
		return nil, err
	}
	subsTwins, err := strayTargetTwins(target, subsSubdir, subsSubdir+"/", ".json", subbed)
	if err != nil {
		return nil, err
	}
	twins = append(twins, subsTwins...)
	firesTwins, err := strayTargetTwins(target, firesSubdir, firesSubdir+"/", ".jsonl", fired)
	if err != nil {
		return nil, err
	}
	twins = append(twins, firesTwins...)

	var refusal error
	refuse := func(e error) {
		if refusal == nil {
			refusal = e
		} else {
			refusal = fmt.Errorf("%w; %w", refusal, e)
		}
	}
	if len(twins) > 0 {
		refuse(fmt.Errorf("%w, nothing copied: %s", ErrStrayTarget, strings.Join(twins, ", ")))
	}
	if len(collisions) > 0 {
		refuse(fmt.Errorf("%w: %v", ErrIDCollision, collisions))
	}
	if len(unreadableTgt) > 0 {
		refuse(fmt.Errorf("%w (%d), nothing copied: %w", ErrUnreadableTarget, len(unreadableTgt), unreadableTgt))
	}
	if len(unreadable) > 0 {
		refuse(fmt.Errorf("%w (%d), nothing copied: %w", ErrUnreadableSource, len(unreadable), unreadable))
	}
	if len(running) > 0 {
		refuse(fmt.Errorf("%w, nothing copied: %s; its result would be written to the source store after the copy, so retry once it has finished, at most %d s after it started",
			ErrFireRunning, strings.Join(running, ", "), int(FireRunningWindow/time.Second)))
	}
	if refusal != nil {
		return nil, refusal
	}

	for _, src := range fresh {
		if err := target.deliver(src); err != nil {
			return nil, err
		}
		res.Harvested = append(res.Harvested, src.id)
	}
	for _, src := range delivered {
		res.AlreadyDelivered = append(res.AlreadyDelivered, src.id)
	}
	if beforeClean != nil {
		beforeClean(res)
	}
	if clean {
		keep := map[string]bool{}
		for _, d := range res.Differs {
			keep[d.ID] = true
		}
		for _, src := range append(fresh, delivered...) {
			if keep[src.id] {
				continue
			}
			if err := source.removeSource(src); err != nil {
				return nil, err
			}
		}
	}
	return res, nil
}
