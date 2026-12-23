// Package cli — `ask harvest` surfaces asks filed in a worktree-dispatched
// subagent's .ask/ into the current store. See core.Harvest for the copy
// semantics; this file owns the flag plumbing, exit codes, and the
// human-vs-JSON output split.
package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/aac/ask/internal/core"
)

// harvestJSONOutput is the structured §1-style summary emitted by
// `ask harvest --json`. Mirrors core.HarvestResult and adds the source
// path so a caller-side log captures both ends in one record. The three id
// lists are always arrays, never null; Differs is a subset of
// AlreadyDelivered (spec §1.8.2).
type harvestJSONOutput struct {
	From             string   `json:"from"`
	Harvested        []string `json:"harvested"`
	AlreadyDelivered []string `json:"already_delivered"`
	Differs          []string `json:"differs"`
	Cleaned          bool     `json:"cleaned"`
}

// harvestUntrustedJSONOutput is the object with --untrusted: two more
// lists, always arrays too.
type harvestUntrustedJSONOutput struct {
	harvestJSONOutput
	Skipped          []string               `json:"skipped"`
	VerifiersRemoved []core.RemovedVerifier `json:"verifiers_removed"`
}

// runHarvest implements `ask harvest --from <path> [--untrusted] [--clean]
// [--json]`.
// Both source and target must be initialized .ask/ stores. A
// read-everything-first validation pass means every refusal leaves both
// stores as they were. A re-run is a no-op: an item delivered before is
// named and not written again, so a run that failed part-way is finished
// by running it again. With --clean the source files of every item the
// target now fully holds are removed. With --untrusted only an item's text
// is imported (core.HarvestUntrusted), and what was left out is named.
//
// Exit codes (spec §2):
//
//	0  copy succeeded (including an empty source, items already
//	   delivered, and already-delivered items that differ)
//	2  validation error: --from missing, or source == target
//	5  I/O error, store-uninitialized, id collision in target, a source
//	   item to be copied with a fire whose handler may still be running, a
//	   target file differing from a source item's only in case, an
//	   unreadable source item, or an unreadable target item under a source
//	   item's id (nothing is copied; every such id or file is named);
//	   with --untrusted also a source item whose text ask new would refuse,
//	   and a source file that is not a regular one
//
// Idempotent-no-op exit 6 is not used here: a collector runs harvest after
// every job, and "nothing new" is its usual success.
func runHarvest(args []string) int {
	fs := flag.NewFlagSet("harvest", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = noUsage
	from := fs.String("from", "", "Source worktree path; must contain an initialized .ask/ directory")
	clean := fs.Bool("clean", false, "Remove the source files of every item the target now holds in full; one that differs from its delivered copy is kept")
	untrusted := fs.Bool("untrusted", false, "Import only the text of open items, for a source you do not trust: no subscriptions, fire record, verifier or recipient, and what is left out is named. filed_by is prefixed with \"untrusted:\"")
	asJSON := fs.Bool("json", false, "Emit the harvest summary as JSON on stdout")
	if err := fs.Parse(reorderFlagsFirst(args)); err != nil {
		return handleParseErr(err, fs, "harvest",
			"ask harvest --from <path> [flags]",
			"Copy items from a worktree's .ask/ into the current store. Used by orchestrators after a worktree subagent completes so the human's main inbox sees what the subagent filed. A re-run is a no-op: an item already delivered is named and not copied again.")
	}
	if strings.TrimSpace(*from) == "" {
		fmt.Fprintln(os.Stderr, "ask harvest: --from is required")
		return 2
	}
	// Flag parsing stops at the first word that is not a flag. An
	// --untrusted after one must not turn into a trusted harvest.
	for _, a := range fs.Args() {
		if strings.HasPrefix(a, "-") && strings.HasPrefix(strings.TrimLeft(a, "-"), "untrusted") {
			fmt.Fprintf(os.Stderr, "ask harvest: %s was not read: it follows an unexpected argument %q\n", cleanText(a), fs.Arg(0))
			return 2
		}
	}

	target, code := openStoreCwd("harvest")
	if code != 0 {
		return code
	}
	var sourceRoot string
	var harvest func() (*core.HarvestResult, error)
	if *untrusted {
		source, err := core.OpenUntrustedSource(*from)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ask harvest: source: %s\n", cleanText(err.Error()))
			return storeErrExit(err)
		}
		defer source.Close()
		sourceRoot = source.Root()
		harvest = func() (*core.HarvestResult, error) {
			return core.HarvestUntrusted(target, source, *clean, reportNotImported)
		}
	} else {
		source, code := openStore("harvest: source", *from)
		if code != 0 {
			return code
		}
		sourceRoot = source.Root()
		harvest = func() (*core.HarvestResult, error) { return core.Harvest(target, source, *clean) }
	}

	// Refuse to harvest a store into itself. Harvest would wait out the lock
	// timeout on the lock it already holds and blame another process.
	if sameStore(target.Root(), sourceRoot) {
		fmt.Fprintln(os.Stderr, "ask harvest: source and target resolve to the same .ask/ store")
		return 2
	}

	res, err := harvest()
	if err != nil {
		// The message can name stray files in either store's .ask/items/.
		fmt.Fprintf(os.Stderr, "ask harvest: %s\n", cleanText(err.Error()))
		return 5
	}

	differs := make([]string, 0, len(res.Differs))
	for _, d := range res.Differs {
		differs = append(differs, d.ID)
		if slices.Contains(res.Harvested, d.ID) {
			fmt.Fprintf(os.Stderr, "ask harvest: %s was imported without all its source copy holds (%s); source files kept\n",
				d.ID, cleanText(strings.Join(d.Reasons, ", ")))
			continue
		}
		fmt.Fprintf(os.Stderr, "ask harvest: %s was delivered before and its source copy differs (%s); nothing copied, source files kept\n",
			d.ID, cleanText(strings.Join(d.Reasons, ", ")))
	}

	if *asJSON {
		out := harvestJSONOutput{
			From:             *from,
			Harvested:        res.Harvested,
			AlreadyDelivered: res.AlreadyDelivered,
			Differs:          differs,
			Cleaned:          res.Cleaned,
		}
		if *untrusted {
			emitJSON(harvestUntrustedJSONOutput{out, res.Skipped, res.VerifiersRemoved})
		} else {
			emitJSON(out)
		}
		return 0
	}
	if len(res.Harvested) == 0 && len(res.AlreadyDelivered) == 0 && len(res.Skipped) == 0 {
		fmt.Printf("nothing to harvest from %s\n", *from)
	}
	if len(res.Harvested) > 0 {
		fmt.Printf("harvested %d item(s) from %s: %s\n",
			len(res.Harvested), *from, strings.Join(res.Harvested, " "))
	}
	if len(res.AlreadyDelivered) > 0 {
		fmt.Printf("already delivered %d item(s) from %s: %s\n",
			len(res.AlreadyDelivered), *from, strings.Join(res.AlreadyDelivered, " "))
	}
	if len(res.Skipped) > 0 {
		fmt.Printf("skipped %d item(s) not open in %s: %s\n",
			len(res.Skipped), *from, strings.Join(res.Skipped, " "))
	}
	return 0
}

// reportNotImported names on stderr what --untrusted left out of each item.
func reportNotImported(res *core.HarvestResult) {
	for _, v := range res.VerifiersRemoved {
		fmt.Fprintf(os.Stderr, "ask harvest: %s: verifier not imported: %s\n", v.ID, cleanText(v.Command))
	}
	for _, n := range res.NotImported {
		fmt.Fprintf(os.Stderr, "ask harvest: %s: not imported: %s\n", n.ID, cleanText(strings.Join(n.Reasons, ", ")))
	}
}

// sameStore reports whether a and b are one directory on disk, however
// each path spells it: through a symlink, or in another letter case on a
// volume that folds case. Used to refuse a self-harvest. Falls back to
// lexical equality when either cannot be read, so the check is best-effort
// rather than failing the verb on a transient stat issue.
func sameStore(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return os.SameFile(fa, fb)
}
