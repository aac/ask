package core

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// UntrustedPrefix starts the filed_by of every item HarvestUntrusted
// imports.
const UntrustedPrefix = "untrusted:"

// MaxUntrustedItemSize is the largest item file read from an untrusted
// source. An item `ask new` writes is smaller: its text arrives as command
// line arguments, which darwin limits to 1 MiB and Linux to 6 MiB in all,
// and JSON writes one byte as at most six.
const MaxUntrustedItemSize = 64 << 20

// maxReasonLen is the longest reason an untrusted item file is reported as
// unreadable with, in characters.
const maxReasonLen = 500

// ErrUnsafeSource is returned for a file or directory of an untrusted
// source that is not the plain kind it should be: a symlink, a FIFO, a
// device. It is refused without being opened.
var ErrUnsafeSource = errors.New("unsafe source store")

// UntrustedSource is a store that something not trusted may have written,
// opened to harvest from. Its content is not believed, and neither is the
// shape of its files: every access goes through an os.Root, so that no
// symlink in it, not even one put there meanwhile, leads to a file outside
// its .ask/ directory being read, created or removed; and only regular
// files are opened, so that none of them blocks.
type UntrustedSource struct {
	root string // path of the .ask/ directory, for messages and lock order
	dir  *os.Root
}

// OpenUntrustedSource opens the store at projectRoot. projectRoot is the
// caller's own word and may lead through symlinks; from .ask/ down nothing
// may. It fails as OpenStore does on a directory that is no store
// (ErrNotInitialized) or a stranded one (*StrandedStoreError). The
// config.json has to be there and is not read: nothing in it is used.
func OpenUntrustedSource(projectRoot string) (*UntrustedSource, error) {
	notInitialized := fmt.Errorf("%w at %s (run 'ask init')", ErrNotInitialized, projectRoot)
	// Stat first: opening a FIFO would block.
	if fi, err := os.Stat(projectRoot); errors.Is(err, os.ErrNotExist) || err == nil && !fi.IsDir() {
		return nil, notInitialized
	} else if err != nil {
		return nil, fmt.Errorf("stat %s: %w", projectRoot, err)
	}
	parent, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer parent.Close()

	askPath := filepath.Join(projectRoot, askDir)
	fi, err := parent.Lstat(askDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, notInitialized
	}
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", askPath, err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%w: %s is %s, not a directory", ErrUnsafeSource, askPath, fileKind(fi))
	}
	dir, err := parent.OpenRoot(askDir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", askPath, err)
	}
	s := &UntrustedSource{root: askPath, dir: dir}
	if err := s.checkConfig(projectRoot, notInitialized); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *UntrustedSource) checkConfig(projectRoot string, notInitialized error) error {
	fi, err := s.dir.Lstat(configFile)
	if errors.Is(err, os.ErrNotExist) {
		if fi, err := s.dir.Lstat(itemsSubdir); err == nil && fi.IsDir() {
			if ids, err := s.ListIDs(); err == nil && len(ids) > 0 {
				return &StrandedStoreError{Root: projectRoot, ItemCount: len(ids)}
			}
		}
		return notInitialized
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", configFile, err)
	}
	return s.checkRegular(configFile, fi)
}

// Close releases the directory.
func (s *UntrustedSource) Close() { _ = s.dir.Close() }

// Root returns the path to the .ask/ directory.
func (s *UntrustedSource) Root() string { return s.root }

func (s *UntrustedSource) lstat(name string) (os.FileInfo, error) { return s.dir.Lstat(name) }

// fileKind names what fi is, for a refusal.
func fileKind(fi os.FileInfo) string {
	switch m := fi.Mode(); {
	case m.IsRegular():
		return "a regular file"
	case m.IsDir():
		return "a directory"
	case m&os.ModeSymlink != 0:
		return "a symlink"
	case m&os.ModeNamedPipe != 0:
		return "a FIFO"
	case m&os.ModeSocket != 0:
		return "a socket"
	}
	return "a device"
}

func (s *UntrustedSource) checkRegular(name string, fi os.FileInfo) error {
	if fi.Mode().IsRegular() {
		return nil
	}
	return fmt.Errorf("%w: .ask/%s is %s, not a regular file", ErrUnsafeSource, name, fileKind(fi))
}

// openRegular opens a regular file of the store. Anything else is refused
// by its kind before it is opened. The second check, on what was opened,
// and O_NONBLOCK are for a file swapped in between.
func (s *UntrustedSource) openRegular(name string, flag int) (*os.File, os.FileInfo, error) {
	fi, err := s.dir.Lstat(name)
	if err == nil {
		err = s.checkRegular(name, fi)
	} else if flag&os.O_CREATE != 0 && errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, nil, err
	}
	f, err := s.dir.OpenFile(name, flag|syscall.O_NONBLOCK, 0o644)
	if err != nil {
		return nil, nil, err
	}
	if fi, err = f.Stat(); err == nil {
		err = s.checkRegular(name, fi)
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// Lock takes the store's lock as FileStore.Lock does. A lock file that is
// not a regular file is refused, so nothing is created through it.
func (s *UntrustedSource) Lock() (*StoreLock, error) {
	f, _, err := s.openRegular(lockFile, os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, fmt.Errorf("open source lock: %w", err)
	}
	return lockOpened(f, filepath.Join(s.root, lockFile))
}

// ListIDs is FileStore.ListIDs. The caller has checked that items/ is a
// directory (checkHarvestDirs).
func (s *UntrustedSource) ListIDs() ([]string, error) {
	d, err := s.dir.OpenFile(itemsSubdir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read items dir: %w", err)
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, fmt.Errorf("read items dir: %w", err)
	}
	return itemFileIDs(entries), nil
}

func (s *UntrustedSource) readItemFile(name string) ([]byte, error) {
	f, fi, err := s.openRegular(name, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	tooBig := fmt.Errorf(".ask/%s is larger than %d bytes", name, MaxUntrustedItemSize)
	if fi.Size() > MaxUntrustedItemSize {
		return nil, tooBig
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxUntrustedItemSize+1))
	if err != nil {
		return nil, fmt.Errorf("read .ask/%s: %w", name, err)
	}
	if len(b) > MaxUntrustedItemSize {
		return nil, tooBig
	}
	return b, nil
}

// readSource reads one item and decides what of it is imported. The subs
// file and the fire record are looked for and never opened.
func (s *UntrustedSource) readSource(id string, _ time.Time) (harvestItem, error) {
	itemName := itemsSubdir + "/" + id + ".json"
	b, err := s.readItemFile(itemName)
	if err != nil {
		return harvestItem{}, err
	}
	raw, err := decodeItem(id, b)
	if err != nil {
		// The message can quote a value out of the file, of any length.
		if text, whole := shownText(err.Error(), maxReasonLen); !whole {
			err = errors.New(text)
		}
		return harvestItem{}, err
	}
	it, err := importedItem(id, raw)
	if err != nil {
		return harvestItem{}, err
	}
	src := harvestItem{id: id, item: it, subs: &SubsFile{}, untrusted: true, skip: raw.Status != StatusOpen}
	if src.skip {
		return src, nil
	}

	if raw.Verifier != nil {
		text, whole := shownText(raw.Verifier.Command, MaxVerifierCommandLen)
		src.verifier = &RemovedVerifier{ID: id, Command: text}
		if !whole {
			src.unshown = append(src.unshown, "verifier, not shown exactly")
		}
	}
	if raw.Recipient != nil {
		text, whole := shownText(*raw.Recipient, MaxRefLen)
		src.notImported = append(src.notImported, "recipient "+text)
		if !whole {
			src.unshown = append(src.unshown, "recipient, not shown exactly")
		}
	}
	// An open item has these when it was reopened. Their text can be long
	// and is not shown, so it is not deleted either.
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"resolution_note", raw.ResolutionNote != nil},
		{"verification_output", raw.VerificationOutput != nil},
		{"resolved_at", raw.ResolvedAt != nil},
		{"verified_at", raw.VerifiedAt != nil},
		{"closed_at", raw.ClosedAt != nil},
	} {
		if f.set {
			src.notImported = append(src.notImported, f.name)
			src.unshown = append(src.unshown, f.name)
		}
	}
	for _, part := range []struct{ name, what string }{
		{subsSubdir + "/" + id + ".json", "subscriptions"},
		{firesSubdir + "/" + id + ".jsonl", "fire record"},
	} {
		fi, err := s.dir.Lstat(part.name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = s.checkRegular(part.name, fi)
		}
		if err != nil {
			return harvestItem{}, err
		}
		src.notImported = append(src.notImported, part.what)
		src.files = append(src.files, part.name)
	}
	src.files = append(src.files, itemName)
	return src, nil
}

// importedItem builds what HarvestUntrusted imports of the source item
// raw: these fields and no other, so that a field added to Item later is
// not carried until it is added here. Text must pass the rules `ask new`
// applies.
func importedItem(id string, raw *Item) (*Item, error) {
	if msg, ok := ValidateTitle(raw.Title); !ok {
		return nil, errors.New(msg)
	}
	for _, ref := range raw.Blocks {
		if msg, ok := ValidateRef("blocks", ref); !ok {
			return nil, errors.New(msg)
		}
	}
	if msg, ok := ValidateLinks(raw.Links); !ok {
		return nil, errors.New(msg)
	}
	created := raw.CreatedAt.UTC()
	if y := created.Year(); y < 0 || y > 9999 {
		// Reads with its offset and cannot be written in UTC.
		return nil, errors.New("created_at is out of range")
	}
	it := NewItem(id, strings.TrimSpace(raw.Title), raw.Urgency, StatusOpen, created)
	it.Body = raw.Body
	it.TrackerRef = raw.TrackerRef
	it.Links = raw.Links
	it.Blocks = raw.Blocks
	filedBy := UntrustedPrefix
	if raw.FiledBy != nil {
		// One prefix says it, however many stores the item came through.
		filedBy += strings.TrimPrefix(*raw.FiledBy, UntrustedPrefix)
	}
	it.FiledBy = &filedBy
	return it, nil
}

// shownText is s as a report of what was not imported prints it: cleaned,
// and cut past max characters. whole says that it is s exactly, so that
// nothing of s is lost when the source is deleted.
func shownText(s string, max int) (text string, whole bool) {
	text = CleanText(s)
	n := 0
	for i := range text {
		if n == max {
			return text[:i] + "...", false
		}
		n++
	}
	return text, text == s
}

// removeSource deletes the files readSource found, the item last.
func (s *UntrustedSource) removeSource(it harvestItem) error {
	for _, name := range it.files {
		if err := s.dir.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cleanup source: %w", err)
		}
	}
	return nil
}

// HarvestUntrusted is Harvest from a source that is not trusted. It
// imports an item's text and nothing that a program acts on (spec
// §14.7.2): see importedItem for the fields. Only open items are imported;
// the others are listed under Skipped. Every rule of Harvest about
// redelivery, collisions and refusals holds, with the comparison made
// against what is imported.
//
// With clean, a source item is removed with its subs file and fire record,
// which NotImported has named, unless the source holds text that was
// neither imported nor shown in full; such an item is under Differs.
//
// report is where the caller prints VerifiersRemoved and NotImported. It is
// called after the last copy and before the first removal, so that what was
// left out has been named by the time its source is gone, even if the
// removal then fails.
func HarvestUntrusted(target *FileStore, source *UntrustedSource, clean bool, report func(*HarvestResult)) (*HarvestResult, error) {
	return harvest(target, source, clean, report)
}
