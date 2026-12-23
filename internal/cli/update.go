// Package cli — `ask update` corrects an item's text in place. It is the
// only verb that edits an existing item's title, body, or verifier, and it
// makes no state transition: an ask that still needs a human stays open
// while its wording is fixed.
package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aac/ask/internal/core"
)

// runUpdate implements
//
//	ask update <id> [--title <text>]
//	               [--body <text> | --body-file <path|-> |
//	                --body-append <text> | --body-append-file <path|->]
//	               [--verifier <cmd> | --verifier-clear]
//	               [--json]
//
// The flag names mirror `act update` (--description / --description-append
// / --description-file) so the sibling tools stay learnable together;
// ask's field is `body`, so the names follow the field.
//
// --body-append is the load-bearing half. Correcting a stale ask is
// almost always "add a dated status correction", not "rewrite what was
// true when it was filed" — and doing that by hand previously meant
// editing .ask/items/<id>.json directly or resolve-and-refiling, the
// latter of which closes an ask that still needs the human (act-82bf7a).
//
// Exit codes per spec §2: 0 success, 2 validation, 3 not-found, 4
// ambiguous, 5 I/O, 6 no-op (the requested text is already what's on
// disk), 7 stranded store.
func runUpdate(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = noUsage
	title := fs.String("title", "", "Replace the title (1..200 chars, no newlines)")
	body := fs.String("body", "", "Replace the body. An explicit empty string clears it")
	bodyFile := fs.String("body-file", "", "Replace the body with the contents of this file (UTF-8); use - for stdin")
	bodyAppend := fs.String("body-append", "", "Append this text to the existing body, separated by a blank line. The note-append path: annotate an ask without a read-modify-write of the whole body")
	bodyAppendFile := fs.String("body-append-file", "", "Append the contents of this file to the existing body (UTF-8); use - for stdin")
	verifier := fs.String("verifier", "", "Replace the verifier's shell command (keeps its timeout; adds a verifier if the item has none)")
	verifierClear := fs.Bool("verifier-clear", false, "Remove the item's verifier")
	asJSON := fs.Bool("json", false, "Emit the updated Item as JSON on stdout")
	if err := fs.Parse(reorderFlagsFirst(fs, args)); err != nil {
		return handleParseErr(err, fs, "update",
			"ask update <id> [flags]",
			"Correct an item's title, body, or verifier in place. Makes no state transition:\n"+
				"an open ask stays open. Use --body-append to add a dated status\n"+
				"correction rather than rewriting what was true when it was filed.")
	}
	if refuseExtraArgs(fs, args, 1) {
		return 2
	}

	// Distinguish "flag absent" from "flag set to empty string": `--body ""`
	// is an explicit clear, while an omitted --body must not blank the body.
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	bodyModes := []string{}
	for _, name := range []string{"body", "body-file", "body-append", "body-append-file"} {
		if set[name] {
			bodyModes = append(bodyModes, "--"+name)
		}
	}
	if len(bodyModes) > 1 {
		fmt.Fprintf(os.Stderr, "ask update: %s are mutually exclusive\n", strings.Join(bodyModes, ", "))
		return 2
	}
	// A --verifier-clear=false names no change; only a true one counts.
	clearVerifier := set["verifier-clear"] && *verifierClear
	if set["verifier"] && clearVerifier {
		fmt.Fprintln(os.Stderr, "ask update: --verifier, --verifier-clear are mutually exclusive")
		return 2
	}
	if !set["title"] && len(bodyModes) == 0 && !set["verifier"] && !clearVerifier {
		fmt.Fprintln(os.Stderr, "ask update: nothing to update (want --title, --body, --body-file, --body-append, --body-append-file, --verifier, or --verifier-clear)")
		return 2
	}
	// An empty command is not a verifier; removing one is --verifier-clear.
	if set["verifier"] && strings.TrimSpace(*verifier) == "" {
		fmt.Fprintln(os.Stderr, "ask update: --verifier must not be empty (use --verifier-clear to remove the verifier)")
		return 2
	}

	if set["title"] {
		if msg, ok := validateTitle(*title); !ok {
			fmt.Fprintf(os.Stderr, "ask update: %s\n", msg)
			return 2
		}
	}

	// Read file/stdin sources before touching the store so an unreadable
	// path fails without having opened anything.
	newBody, appendBody := *body, *bodyAppend
	switch {
	case set["body-file"]:
		text, err := readTextSource(*bodyFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ask update: %v\n", err)
			return 5
		}
		newBody = text
	case set["body-append-file"]:
		text, err := readTextSource(*bodyAppendFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ask update: %v\n", err)
			return 5
		}
		appendBody = text
	}

	if len(fs.Args()) < 1 {
		fmt.Fprintln(os.Stderr, "ask update: id required")
		return 2
	}
	store, code := openStoreCwd("update")
	if code != 0 {
		return code
	}
	// The edit itself is core.TextUpdate, shared with the ask_update MCP
	// tool so the two surfaces cannot drift. It runs inside core.Mutate,
	// under the store lock, so an append lands on the body as it is on disk
	// at that moment rather than on a copy another writer has since
	// replaced.
	upd := core.TextUpdate{}
	if set["title"] {
		upd.Title = title
	}
	switch {
	case set["body"], set["body-file"]:
		upd.Body = &newBody
	case set["body-append"], set["body-append-file"]:
		upd.BodyAppend = &appendBody
	}
	if set["verifier"] {
		upd.Verifier = verifier
	}
	upd.VerifierClear = clearVerifier
	ch, err := store.Mutate(fs.Arg(0), time.Now().UTC(), func(it *core.Item, _ time.Time) error {
		upd.Apply(it)
		return nil
	})
	if err != nil {
		// The message can name stray files in .ask/items/.
		fmt.Fprintf(os.Stderr, "ask update: %s\n", cleanText(err.Error()))
		return mutateErrExit(err)
	}
	it := ch.Item

	// No-op envelope (spec §1.8 + §2): the item already reads exactly as
	// requested. Nothing was written, so a non-mutation doesn't touch
	// mtime; return 6 so scripts that care can branch. Stdout still emits
	// the success shape.
	if !ch.Changed {
		fmt.Fprintf(os.Stderr, "ask update: %s already reads as requested\n", it.ID)
		emitUpdated(it, *asJSON, "unchanged")
		return 6
	}
	emitUpdated(it, *asJSON, "updated")
	return 0
}

// emitUpdated writes the success shape: the full Item under --json, or
// `<id>: <state>` as plain text.
func emitUpdated(it *core.Item, asJSON bool, state string) {
	if asJSON {
		emitJSON(it)
		return
	}
	fmt.Printf("%s: %s\n", it.ID, state)
}

// readTextSource reads path as UTF-8 text, treating "-" as stdin. Mirrors
// `act update --description-file`.
func readTextSource(path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(b), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// validateTitle is the spec §1.1 title check shared by `ask new` and
// `ask update`. The rules live in core so the ask_update MCP tool applies
// the same ones.
func validateTitle(title string) (string, bool) {
	return core.ValidateTitle(title)
}
