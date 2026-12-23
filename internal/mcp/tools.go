// Package mcp — tool registry and per-tool handlers. Each tool mirrors one
// CLI verb (spec §5); handlers call into internal/core directly rather
// than shelling through cli.Run so the MCP path and CLI path share the
// store/transition layer but not the flag-parsing layer.
//
// Error mapping (spec §5.5):
//   - Bad input / unknown enum / state-machine refusals → code 2.
//   - Id prefix matched zero items                       → code 3.
//   - Id prefix matched >1 items                         → code 4.
//   - I/O failure (open store, read/write items)         → code 5.
//   - Store stranded: items present, config.json gone     → code 7.
//   - Idempotent no-op (resolve on resolved, close on closed, reopen on
//     open) → isError=false with two content parts: the unchanged Item
//     payload, followed by a `ask <verb>: already <status>` warning
//     string. This is the MCP analog of the CLI's exit-6 envelope
//     (stderr warning + stdout success body); see spec §5.5. ask_update
//     uses the same envelope when the item already reads as requested;
//     its warning is `ask update: <id> already reads as requested`.
//   - ask_list over a store with unreadable item files → isError=false
//     with the array of readable items plus one warning part per skipped
//     id; code 5 only when no item at all was readable (spec §7.2).
package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aac/ask/internal/core"
)

// maxBlocksRefLen caps a single `blocks` ref. The CLI uses the same
// constant (internal/cli.maxBlocksRefLen); duplicated here so the MCP
// package does not depend on the CLI package. 1024 matches the bound
// sketched in act-2a1b.
const maxBlocksRefLen = core.MaxRefLen

// maxRecipientRefLen caps a `recipient` ref. Same bound as a single
// blocks ref. Mirrors the CLI constant (internal/cli.maxRecipientRefLen);
// duplicated to keep MCP independent of the CLI package.
const maxRecipientRefLen = core.MaxRefLen

// Length caps advertised as `maxLength` in the tool schemas below. A
// schema is only a hint to the client — nothing on the wire stops a
// caller from sending more — so every one of these is also enforced in
// the handler (tooLong) before anything is written. The schemas read
// these constants rather than repeating the numbers, so what is
// advertised and what is enforced cannot drift apart.
//
// maxTextLen bounds the free-text fields: body, body_append, and the
// resolve/reopen/close note and reason (spec §1.1). Each cap limits the
// ARGUMENT one call sends, never the stored result: the CLI applies none
// of the free-text caps (an ask refused at filing time is an ask lost),
// so a stored body can already be longer, and a within-limit body_append
// to it is accepted.
//
// maxAppendedBodyLen is the one cap on a stored result rather than an
// argument: ask_update refuses a body_append that would leave the body
// longer than this, so repeated within-limit appends cannot grow an item
// without bound through the MCP boundary. It is far above maxTextLen so
// it never blocks an append to a body the CLI wrote long.
const (
	maxAppendedBodyLen    = 1048576
	maxTextLen            = 16384
	maxFiledByLen         = 256
	maxTrackerRefLen      = 256
	maxVerifierCommandLen = core.MaxVerifierCommandLen
	maxLinkLabelLen       = core.MaxLinkLabelLen
	maxLinkURLLen         = core.MaxLinkURLLen
)

// The other advertised constraints — maxItems, minLength, minimum /
// maximum, enum, required, additionalProperties:false — are enforced by
// schemaViolation (schemacheck.go), which reads them off the schemas
// themselves; each handler calls it after its own checks and before it
// touches the store.

// tooLong reports whether s exceeds max characters and, if so, the
// message to return (code 2), naming the field and the limit. Length is
// counted in Unicode code points, which is what JSON Schema's maxLength
// means, so a value a schema-validating client accepts is never refused
// here.
func tooLong(verb, field, s string, max int) (string, bool) {
	if len(s) <= max {
		// Byte length bounds the character count; skip the scan.
		return "", false
	}
	if n := utf8.RuneCountInString(s); n > max {
		return fmt.Sprintf("ask %s: %s exceeds %d characters (got %d)", verb, field, max, n), true
	}
	return "", false
}

// tools returns the static tool descriptors advertised by tools/list. Order
// matches the CLI verb listing in internal/cli/root.go to make manual diffing
// trivial.
func tools() []toolDescriptor {
	return []toolDescriptor{
		{
			Name:        "ask_new",
			Description: "File a new ask. Returns the created Item object as content[0] (spec §1.1). Each `blocks` ref shaped like an act id (act-<hex>) adds one text part ending in `act dep add <act-id> --external <new-ask-id>`: `blocks` alone does not hide the act issue from `act ready`, so run that command to complete the block (spec §1.6).",
			InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"title"},
				"additionalProperties": false,
				"properties": map[string]any{
					"title":       map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
					"body":        map[string]any{"type": "string", "maxLength": maxTextLen},
					"urgency":     map[string]any{"type": "string", "enum": []string{"blocker", "normal", "fyi"}},
					"filed_by":    map[string]any{"type": "string", "maxLength": maxFiledByLen},
					"recipient":   map[string]any{"type": "string", "minLength": 1, "maxLength": maxRecipientRefLen},
					"tracker_ref": map[string]any{"type": "string", "maxLength": maxTrackerRefLen},
					"verifier": map[string]any{
						"type":                 "object",
						"required":             []string{"command"},
						"additionalProperties": false,
						"properties": map[string]any{
							"type":            map[string]any{"type": "string", "enum": []string{"shell"}},
							"command":         map[string]any{"type": "string", "minLength": 1, "maxLength": maxVerifierCommandLen},
							"timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 3600},
						},
					},
					"links": map[string]any{
						"type":     "array",
						"maxItems": core.MaxLinks,
						"items": map[string]any{
							"type":                 "object",
							"required":             []string{"label", "url"},
							"additionalProperties": false,
							"properties": map[string]any{
								"label": map[string]any{"type": "string", "minLength": 1, "maxLength": maxLinkLabelLen},
								"url":   map[string]any{"type": "string", "minLength": 1, "maxLength": maxLinkURLLen},
							},
						},
					},
					"blocks": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type":      "string",
							"minLength": 1,
							"maxLength": maxBlocksRefLen,
						},
					},
				},
			},
		},
		{
			Name:        "ask_list",
			Description: "List asks. Defaults to status != closed; pass `all: true` for every state (spec §3, §5.3). An item file that cannot be read is skipped: the array of readable items is content[0], each skipped id adds a text part `ask list: skipped <id>: <reason>` (for a stray file not named for an id, `<id>` is the name stem and the reason names the file, e.g. `ASK-AAAB.json`), and the result's `_meta` carries the same skips as data: `\"ask/skipped\": [{\"id\", \"reason\"}]` (no `_meta` when nothing was skipped).",
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"status": map[string]any{
						"type":  "array",
						"items": map[string]any{"type": "string", "enum": []string{"open", "resolved", "closed"}},
					},
					"urgency": map[string]any{
						"type":  "array",
						"items": map[string]any{"type": "string", "enum": []string{"blocker", "normal", "fyi"}},
					},
					"blocks": map[string]any{
						"type":      "string",
						"minLength": 1,
						"maxLength": maxBlocksRefLen,
					},
					"recipient": map[string]any{
						"type":      "string",
						"minLength": 1,
						"maxLength": maxRecipientRefLen,
					},
					"mentions": map[string]any{
						"type":      "string",
						"minLength": 1,
						"maxLength": maxBlocksRefLen,
					},
					"all": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ask_show",
			Description: "Show one ask by id or hex prefix. Returns the Item object (spec §1.5).",
			InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"id"},
				"additionalProperties": false,
				"properties": map[string]any{
					"id": map[string]any{"type": "string", "minLength": 1},
				},
			},
		},
		{
			Name:        "ask_update",
			Description: "Correct an ask's title, body, or verifier in place. Makes no state transition: an open ask stays open. Give `title`, and/or one of `body` (replace; an empty string clears it) or `body_append` (add a note after a blank line), and/or one of `verifier` (replace the verifier's shell command, keeping its timeout; adds a verifier if there is none) or `verifier_clear: true` (remove the verifier). Returns the updated Item object (spec §1.8.1).",
			InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"id"},
				"additionalProperties": false,
				"properties": map[string]any{
					"id":             map[string]any{"type": "string", "minLength": 1},
					"title":          map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
					"body":           map[string]any{"type": "string", "maxLength": maxTextLen},
					"body_append":    map[string]any{"type": "string", "maxLength": maxTextLen},
					"verifier":       map[string]any{"type": "string", "minLength": 1, "maxLength": maxVerifierCommandLen},
					"verifier_clear": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ask_resolve",
			Description: "Transition an ask from open to resolved. Optional `note` populates resolution_note (spec §1.8).",
			InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"id"},
				"additionalProperties": false,
				"properties": map[string]any{
					"id":   map[string]any{"type": "string", "minLength": 1},
					"note": map[string]any{"type": "string", "maxLength": maxTextLen},
				},
			},
		},
		{
			Name:        "ask_reopen",
			Description: "Transition a resolved ask back to open, capturing optional `reason` as verification_output (spec §1.8).",
			InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"id"},
				"additionalProperties": false,
				"properties": map[string]any{
					"id":     map[string]any{"type": "string", "minLength": 1},
					"reason": map[string]any{"type": "string", "maxLength": maxTextLen},
				},
			},
		},
		{
			Name:        "ask_close",
			Description: "Close an ask (open→closed cancel/dismiss, or resolved→closed normal close). Optional `reason` (spec §1.8).",
			InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"id"},
				"additionalProperties": false,
				"properties": map[string]any{
					"id":     map[string]any{"type": "string", "minLength": 1},
					"reason": map[string]any{"type": "string", "maxLength": maxTextLen},
				},
			},
		},
	}
}

// ----- ask_new ---------------------------------------------------------------

// newArgs mirrors the ask_new inputSchema. urgency defaults to "normal"
// when absent (matching the CLI's flag default). The verifier sub-object
// matches the core.Verifier shape one-to-one; an omitted (or null)
// timeout_seconds decodes as 0 and is stored as the §1.2 default, 60 — an
// explicit 0 never gets this far, the schema's minimum of 1 refuses it.
type newArgs struct {
	Title      string        `json:"title"`
	Body       string        `json:"body"`
	Urgency    string        `json:"urgency"`
	FiledBy    string        `json:"filed_by"`
	Recipient  string        `json:"recipient"`
	TrackerRef string        `json:"tracker_ref"`
	Verifier   *verifierArgs `json:"verifier"`
	Links      []core.Link   `json:"links"`
	Blocks     []string      `json:"blocks"`
}

type verifierArgs struct {
	Type           string `json:"type"`
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

// callNew returns the created item as content[0]. For each act-shaped
// `blocks` ref it adds one text part carrying the line `ask new` writes
// to stderr: the `act dep add` command that completes the block
// handshake (spec §1.6, §5.2). An error is a single part.
func callNew(repoRoot string, raw json.RawMessage) ([]toolContent, map[string]any, bool) {
	body, item, isErr := newBody(repoRoot, raw)
	parts := textContent(body)
	if isErr || item == nil {
		return parts, nil, isErr
	}
	for _, cmd := range core.ActDepCommands(item.ID, item.Blocks) {
		parts = append(parts, toolContent{Type: "text", Text: core.ActDepHintPrefix + cmd})
	}
	return parts, nil, false
}

func newBody(repoRoot string, raw json.RawMessage) (string, *core.Item, bool) {
	var args newArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return encodeErr(2, "ask new: "+err.Error()), nil, true
	}
	title := strings.TrimSpace(args.Title)
	// A missing title keeps ask_new's own wording ("is required": the
	// field is mandatory here, where on ask_update it is optional and
	// core.ValidateTitle's "must not be empty" fits). The remaining rules
	// — length, newlines — are the shared ones.
	if title == "" {
		return encodeErr(2, "ask new: title is required"), nil, true
	}
	if msg, ok := core.ValidateTitle(title); !ok {
		return encodeErr(2, "ask new: "+msg), nil, true
	}
	urgency := args.Urgency
	if urgency == "" {
		urgency = string(core.UrgencyNormal)
	}
	u := core.Urgency(urgency)
	if !u.Valid() {
		return encodeErr(2, fmt.Sprintf("ask new: invalid urgency %q (want blocker|normal|fyi)", urgency)), nil, true
	}
	// Spec §1.2: v1 only accepts verifier.type "shell"; url/mcp are reserved.
	if args.Verifier != nil {
		vt := args.Verifier.Type
		if vt == "" {
			vt = string(core.VerifierShell)
		}
		if vt != string(core.VerifierShell) {
			return encodeErr(2, fmt.Sprintf("ask new: invalid verifier type %q (only %q in v1)", vt, core.VerifierShell)), nil, true
		}
		if strings.TrimSpace(args.Verifier.Command) == "" {
			return encodeErr(2, "ask new: verifier.command is required"), nil, true
		}
	}
	// Each blocks ref must be non-empty after trim and within the
	// per-ref cap. ask never interprets the format; this is the only
	// validation: core.ValidateRef, the rule the CLI applies, counting
	// characters (Unicode code points) as the schema's maxLength does.
	for _, ref := range args.Blocks {
		if msg, ok := core.ValidateRef("blocks", ref); !ok {
			return encodeErr(2, "ask new: "+msg), nil, true
		}
	}
	// recipient (when present) is validated the same way as a single
	// blocks ref: non-empty after trim, within the per-ref cap. Absent
	// (== "") means no recipient; that's fine.
	if args.Recipient != "" {
		if msg, ok := core.ValidateRef("recipient", args.Recipient); !ok {
			return encodeErr(2, "ask new: "+msg), nil, true
		}
	}
	// The remaining advertised maxLength caps (the title, blocks and
	// recipient caps are checked above).
	type capped struct {
		field, value string
		max          int
	}
	caps := []capped{
		{"body", args.Body, maxTextLen},
		{"filed_by", args.FiledBy, maxFiledByLen},
		{"tracker_ref", args.TrackerRef, maxTrackerRefLen},
	}
	if args.Verifier != nil {
		caps = append(caps, capped{"verifier.command", args.Verifier.Command, maxVerifierCommandLen})
	}
	for i, l := range args.Links {
		caps = append(caps,
			capped{fmt.Sprintf("links[%d].label", i), l.Label, maxLinkLabelLen},
			capped{fmt.Sprintf("links[%d].url", i), l.URL, maxLinkURLLen})
	}
	for _, c := range caps {
		if msg, bad := tooLong("new", c.field, c.value, c.max); bad {
			return encodeErr(2, msg), nil, true
		}
	}
	// Everything else the schema advertises (schemacheck.go): links
	// maxItems, link label/url required and non-empty,
	// verifier.timeout_seconds 1..3600, unknown arguments. title is
	// skipped: it was validated above on its trimmed value.
	if msg, bad := schemaViolation("ask_new", raw, "title"); bad {
		return encodeErr(2, msg), nil, true
	}

	store, err := core.OpenStore(repoRoot, nil)
	if err != nil {
		return encodeErr(storeErrCode(err), "ask new: "+err.Error()), nil, true
	}
	now := time.Now().UTC()
	existing, err := store.ListIDs()
	if err != nil {
		return encodeErr(5, "ask new: "+err.Error()), nil, true
	}
	set := make(map[string]struct{}, len(existing))
	for _, id := range existing {
		set[id] = struct{}{}
	}
	exists := func(id string) bool { _, ok := set[id]; return ok }

	id, err := core.NewID(store.Config().ProjectID, now, title, exists)
	if err != nil {
		return encodeErr(5, "ask new: "+err.Error()), nil, true
	}
	item := core.NewItem(id, title, u, core.StatusOpen, now)
	item.Body = args.Body
	if args.FiledBy != "" {
		v := args.FiledBy
		item.FiledBy = &v
	}
	if args.TrackerRef != "" {
		v := args.TrackerRef
		item.TrackerRef = &v
	}
	if args.Recipient != "" {
		v := args.Recipient
		item.Recipient = &v
	}
	if args.Links != nil {
		item.Links = args.Links
	}
	if len(args.Blocks) > 0 {
		item.Blocks = append([]string{}, args.Blocks...)
	}
	if args.Verifier != nil {
		item.Verifier = &core.Verifier{
			Type:           core.VerifierShell,
			Command:        args.Verifier.Command,
			TimeoutSeconds: core.VerifierTimeoutOrDefault(args.Verifier.TimeoutSeconds),
		}
	}
	if err := store.Save(item); err != nil {
		return encodeErr(5, "ask new: "+err.Error()), nil, true
	}
	body, isErr := encodeJSON(item)
	return body, item, isErr
}

// ----- ask_list --------------------------------------------------------------

type listArgs struct {
	Status    []string `json:"status"`
	Urgency   []string `json:"urgency"`
	Blocks    string   `json:"blocks"`
	Recipient string   `json:"recipient"`
	Mentions  string   `json:"mentions"`
	All       bool     `json:"all"`
}

// callList is the MCP twin of `ask list`. Unreadable item files follow
// spec §7.2 the way the CLI does: they are skipped and the rest are
// returned with isError=false, the array in content[0] and then one extra
// text part per skipped id carrying the line the CLI writes to stderr
// (`ask list: skipped <id>: <reason>`) — the §5.5 success-plus-warning
// shape. The same skips are returned as data for the result's `_meta`,
// under `ask/skipped`: one {id, reason} per skipped id in the same order,
// reason being the text that follows `skipped <id>: ` in the prose line.
// meta is nil when nothing was skipped, so the result then has no `_meta`
// key. When files were skipped and no item at all was readable, the call
// is a code-5 error whose message names every skipped id, with no meta.
func callList(repoRoot string, raw json.RawMessage) (parts []toolContent, meta map[string]any, isErr bool) {
	body, skipped, isErr := listBody(repoRoot, raw)
	parts = textContent(body)
	if isErr || len(skipped) == 0 {
		return parts, nil, isErr
	}
	entries := make([]skippedMeta, len(skipped))
	for i, sk := range skipped {
		parts = append(parts, toolContent{Type: "text", Text: "ask list: " + sk.String()})
		entries[i] = skippedMeta{ID: sk.ID, Reason: sk.Err.Error()}
	}
	return parts, map[string]any{metaSkippedKey: entries}, false
}

// metaSkippedKey is the `_meta` key ask_list reports skipped item files
// under (spec §7.2).
const metaSkippedKey = "ask/skipped"

// skippedMeta is one entry of `_meta["ask/skipped"]`: the filename id of
// an item file ask_list could not read, and why.
type skippedMeta struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// listBody returns the JSON body for ask_list (the item array, or an
// error envelope with isErr=true) and, on success, the item files that
// were skipped as unreadable.
func listBody(repoRoot string, raw json.RawMessage) (body string, skipped []core.SkippedItem, isErr bool) {
	fail := func(code int, msg string) (string, []core.SkippedItem, bool) {
		return encodeErr(code, msg), nil, true
	}
	var args listArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return fail(2, "ask list: "+err.Error())
	}
	// Spec §5.3: `all: true` + a status value is a validation error.
	if args.All && len(args.Status) > 0 {
		return fail(2, "ask list: --all and --status are mutually exclusive")
	}
	for _, s := range args.Status {
		if !core.Status(s).Valid() {
			return fail(2, fmt.Sprintf("ask list: invalid status %q (want one of open, resolved, closed)", s))
		}
	}
	for _, u := range args.Urgency {
		if !core.Urgency(u).Valid() {
			return fail(2, fmt.Sprintf("ask list: invalid urgency %q (want one of blocker, normal, fyi)", u))
		}
	}
	// MCP `blocks` filter is a single string (mirrors the CLI's
	// per-flag shape but flattened: only one ref is sensible per call
	// from an orchestrator that knows the act id it's coordinating).
	if args.Blocks != "" {
		if msg, ok := core.ValidateRef("blocks", args.Blocks); !ok {
			return fail(2, "ask list: "+msg)
		}
	}
	// MCP `recipient` filter is a single string (same convention as
	// `blocks`). Validated the same way: core.ValidateRef, the rule
	// ask_new and the CLI apply, counting characters, not bytes.
	if args.Recipient != "" {
		if msg, ok := core.ValidateRef("recipient", args.Recipient); !ok {
			return fail(2, "ask list: "+msg)
		}
	}
	// `mentions` (spec §3.4, §5.3): the --blocks validation rule.
	if args.Mentions != "" {
		if msg, ok := core.ValidateRef("mentions", args.Mentions); !ok {
			return fail(2, "ask list: "+msg)
		}
	}
	if msg, bad := schemaViolation("ask_list", raw); bad {
		return fail(2, msg)
	}
	store, err := core.OpenStore(repoRoot, nil)
	if err != nil {
		return fail(storeErrCode(err), "ask list: "+err.Error())
	}
	items, skipped, err := store.List()
	if err != nil {
		return fail(5, "ask list: "+err.Error())
	}
	if len(skipped) > 0 && len(items) == 0 {
		// Spec §7.2: every item file was unreadable. Judged before the
		// filters run, as in the CLI. There is no stderr here, so the
		// one message carries every skipped id.
		reasons := make([]string, len(skipped))
		for i, sk := range skipped {
			reasons[i] = sk.String()
		}
		return fail(5, fmt.Sprintf("ask list: no readable items (%d unreadable): %s",
			len(skipped), strings.Join(reasons, "; ")))
	}
	filtered := make([]*core.Item, 0, len(items))
	for _, it := range items {
		if !statusMatches(it.Status, args.Status, args.All) {
			continue
		}
		if !urgencyMatches(it.Urgency, args.Urgency) {
			continue
		}
		if !blocksMatches(it.Blocks, args.Blocks) {
			continue
		}
		if !recipientMatches(it.Recipient, args.Recipient) {
			continue
		}
		if args.Mentions != "" && !core.Mentions(it, args.Mentions) {
			continue
		}
		filtered = append(filtered, it)
	}
	// Spec §1.4: empty array (never null) when nothing matches.
	if filtered == nil {
		filtered = []*core.Item{}
	}
	body, isErr = encodeJSON(filtered)
	if isErr {
		return body, nil, true
	}
	return body, skipped, false
}

// statusMatches and urgencyMatches mirror the CLI helpers in
// internal/cli/list.go (kept private here so the MCP layer doesn't take a
// hard dep on the cli package). The semantics are identical: explicit
// status list wins over `all`, which wins over the default
// "exclude-closed" filter.
func statusMatches(s core.Status, want []string, all bool) bool {
	if len(want) > 0 {
		for _, w := range want {
			if string(s) == w {
				return true
			}
		}
		return false
	}
	if all {
		return true
	}
	return s != core.StatusClosed
}

func urgencyMatches(u core.Urgency, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, w := range want {
		if string(u) == w {
			return true
		}
	}
	return false
}

// blocksMatches applies the MCP ask_list `blocks` filter. Empty filter
// includes every item. Otherwise the item's Blocks array must contain
// the requested ref (exact match). Matches the CLI helper of the same
// name but takes a single-string filter to mirror the MCP arg shape.
func blocksMatches(have []string, want string) bool {
	if want == "" {
		return true
	}
	for _, h := range have {
		if h == want {
			return true
		}
	}
	return false
}

// recipientMatches applies the MCP ask_list `recipient` filter. Empty
// filter ("") includes every item. Otherwise the item's Recipient
// field (a single optional string) must equal the requested ref
// (exact match). Items without a recipient set never match an
// explicit filter — there is no sentinel for "implicit human"; callers
// that want those omit the filter and post-filter the result.
func recipientMatches(have *string, want string) bool {
	if want == "" {
		return true
	}
	if have == nil {
		return false
	}
	return *have == want
}

// ----- ask_show / ask_resolve / ask_reopen / ask_close -----------------------

type idArgs struct {
	ID     string `json:"id"`
	Note   string `json:"note"`
	Reason string `json:"reason"`
}

func callShow(repoRoot string, raw json.RawMessage) (string, bool) {
	var args idArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return encodeErr(2, "ask show: "+err.Error()), true
	}
	if strings.TrimSpace(args.ID) == "" {
		return encodeErr(2, "ask show: id required"), true
	}
	if msg, bad := schemaViolation("ask_show", raw); bad {
		return encodeErr(2, msg), true
	}
	store, full, code, msg, ok := resolveID(repoRoot, "show", args.ID)
	if !ok {
		return encodeErr(code, msg), true
	}
	it, err := store.Load(full)
	if err != nil {
		if errors.Is(err, core.ErrIDNotFound) {
			return encodeErr(3, fmt.Sprintf("ask show: id %q not found", full)), true
		}
		return encodeErr(5, "ask show: "+err.Error()), true
	}
	return encodeJSON(it)
}

func callResolve(repoRoot string, raw json.RawMessage) ([]toolContent, bool) {
	return mutate(repoRoot, "resolve", raw, func(args idArgs, it *core.Item, now time.Time) error {
		return core.Resolve(it, args.Note, now)
	})
}

func callReopen(repoRoot string, raw json.RawMessage) ([]toolContent, bool) {
	return mutate(repoRoot, "reopen", raw, func(args idArgs, it *core.Item, now time.Time) error {
		return core.Reopen(it, args.Reason, now)
	})
}

func callClose(repoRoot string, raw json.RawMessage) ([]toolContent, bool) {
	return mutate(repoRoot, "close", raw, func(args idArgs, it *core.Item, now time.Time) error {
		return core.Close(it, args.Reason, now)
	})
}

// mutate is the shared lifecycle helper for ask_resolve / ask_reopen /
// ask_close. It mirrors the CLI's internal/cli.mutate and calls the same
// core.Mutate, so the load, transition and save run under the store lock
// here too. On a real state change it returns a single text part with the
// post-transition Item JSON; on an idempotent no-op (the item already in
// the target status, so nothing was written) it returns two text parts —
// the unchanged Item JSON followed by a warning string
// `ask <verb>: already <status>`. isError stays false for the no-op
// path because the call succeeded; see spec §5.5.
//
// On any error (validation, not-found, ambiguous, I/O, store-lock
// timeout), returns a single content part with the encoded errEnvelope
// and isError=true.
func mutate(repoRoot, verb string, raw json.RawMessage, fn func(idArgs, *core.Item, time.Time) error) ([]toolContent, bool) {
	var args idArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return textContent(encodeErr(2, fmt.Sprintf("ask %s: %s", verb, err.Error()))), true
	}
	if strings.TrimSpace(args.ID) == "" {
		return textContent(encodeErr(2, fmt.Sprintf("ask %s: id required", verb))), true
	}
	if msg, bad := tooLong(verb, "note", args.Note, maxTextLen); bad {
		return textContent(encodeErr(2, msg)), true
	}
	if msg, bad := tooLong(verb, "reason", args.Reason, maxTextLen); bad {
		return textContent(encodeErr(2, msg)), true
	}
	// idArgs is shared by show/resolve/reopen/close and so decodes both
	// note and reason for all of them; the schema check is what refuses
	// the one a given tool does not declare. It runs before lockedChange
	// opens or locks the store.
	if msg, bad := schemaViolation("ask_"+verb, raw); bad {
		return textContent(encodeErr(2, msg)), true
	}
	ch, errBody := lockedChange(repoRoot, verb, args.ID, func(it *core.Item, now time.Time) error {
		return fn(args, it, now)
	})
	if ch == nil {
		return textContent(errBody), true
	}
	it := ch.Item
	body, isErr := encodeJSON(it)
	if isErr {
		return textContent(body), true
	}
	if !ch.Changed {
		// Spec §5.5: idempotent no-op surfaces as isError=false with
		// the item payload plus a second text content part carrying
		// the same warning string the CLI writes to stderr.
		return []toolContent{
			{Type: "text", Text: body},
			{Type: "text", Text: fmt.Sprintf("ask %s: already %s", verb, it.Status)},
		}, false
	}
	return textContent(body), false
}

// lockedChange opens the store and runs fn through core.Mutate, the write
// path the CLI also uses: id resolution, load, fn and save all happen
// under the store lock. On failure it returns a nil Change and the encoded
// errEnvelope for the caller to return as-is: code 2 when fn refused the
// change, 3 / 4 when the id did not resolve, 7 for a stranded store, 5 for
// I/O and for a store-lock timeout.
func lockedChange(repoRoot, verb, id string, fn func(*core.Item, time.Time) error) (*core.Change, string) {
	store, err := core.OpenStore(repoRoot, nil)
	if err != nil {
		return nil, encodeErr(storeErrCode(err), fmt.Sprintf("ask %s: %s", verb, err.Error()))
	}
	ch, err := store.Mutate(id, time.Now().UTC(), fn)
	if err != nil {
		var refused *core.RefusedError
		switch {
		case errors.As(err, &refused):
			return nil, encodeErr(2, fmt.Sprintf("ask %s: %s", verb, err.Error()))
		case errors.Is(err, core.ErrIDAmbiguous):
			return nil, encodeErr(4, fmt.Sprintf("ask %s: %s", verb, err.Error()))
		case errors.Is(err, core.ErrIDNotFound):
			return nil, encodeErr(3, fmt.Sprintf("ask %s: id %q not found", verb, id))
		}
		return nil, encodeErr(5, fmt.Sprintf("ask %s: %s", verb, err.Error()))
	}
	return ch, ""
}

// ----- ask_update ------------------------------------------------------------

// updateArgs mirrors the ask_update inputSchema. The text fields are
// pointers so "absent" and "explicit empty string" stay distinct: an
// omitted body must not blank the body, while `"body": ""` clears it —
// the same distinction `ask update` draws with flag.Visit. The CLI's
// --body-file / --body-append-file have no twin: an MCP caller already
// holds the text. verifier is the command string, as `ask update
// --verifier` takes it (not ask_new's verifier object): only the command
// is editable, and verifier_clear mirrors --verifier-clear.
type updateArgs struct {
	ID            string  `json:"id"`
	Title         *string `json:"title"`
	Body          *string `json:"body"`
	BodyAppend    *string `json:"body_append"`
	Verifier      *string `json:"verifier"`
	VerifierClear bool    `json:"verifier_clear"`
}

// callUpdate is the MCP twin of `ask update` (spec §1.8.1): same
// validation order, same messages, and the edit itself is the shared
// core.TextUpdate. It makes no state transition. On the idempotent no-op
// (the item already reads as requested) it skips the write and returns
// the §5.5 two-part envelope — the unchanged Item plus the warning line
// the CLI writes to stderr with exit 6.
func callUpdate(repoRoot string, raw json.RawMessage) ([]toolContent, bool) {
	var args updateArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return textContent(encodeErr(2, "ask update: "+err.Error())), true
	}
	if args.Body != nil && args.BodyAppend != nil {
		return textContent(encodeErr(2, "ask update: body, body_append are mutually exclusive")), true
	}
	if args.Verifier != nil && args.VerifierClear {
		return textContent(encodeErr(2, "ask update: verifier, verifier_clear are mutually exclusive")), true
	}
	upd := core.TextUpdate{Title: args.Title, Body: args.Body, BodyAppend: args.BodyAppend,
		Verifier: args.Verifier, VerifierClear: args.VerifierClear}
	if upd.Empty() {
		return textContent(encodeErr(2, "ask update: nothing to update (want title, body, body_append, verifier, or verifier_clear)")), true
	}
	if args.Verifier != nil && strings.TrimSpace(*args.Verifier) == "" {
		return textContent(encodeErr(2, "ask update: verifier must not be empty (use verifier_clear to remove the verifier)")), true
	}
	if args.Verifier != nil {
		if msg, bad := tooLong("update", "verifier", *args.Verifier, maxVerifierCommandLen); bad {
			return textContent(encodeErr(2, msg)), true
		}
	}
	if args.Title != nil {
		if msg, ok := core.ValidateTitle(*args.Title); !ok {
			return textContent(encodeErr(2, "ask update: "+msg)), true
		}
	}
	if args.Body != nil {
		if msg, bad := tooLong("update", "body", *args.Body, maxTextLen); bad {
			return textContent(encodeErr(2, msg)), true
		}
	}
	if args.BodyAppend != nil {
		if msg, bad := tooLong("update", "body_append", *args.BodyAppend, maxTextLen); bad {
			return textContent(encodeErr(2, msg)), true
		}
	}
	if strings.TrimSpace(args.ID) == "" {
		return textContent(encodeErr(2, "ask update: id required")), true
	}
	// title is skipped: validated above on its trimmed value. Runs before
	// lockedChange opens or locks the store.
	if msg, bad := schemaViolation("ask_update", raw, "title"); bad {
		return textContent(encodeErr(2, msg)), true
	}
	ch, errBody := lockedChange(repoRoot, "update", args.ID, func(it *core.Item, _ time.Time) error {
		if args.BodyAppend != nil {
			// The per-argument cap (maxTextLen) does not bound the body
			// that results: the CLI files bodies of any length (spec
			// §1.1), so the stored body may already be past it, and a
			// within-limit append must still land. What is bounded is
			// the total, at maxAppendedBodyLen, so a client appending in
			// a loop cannot grow an item forever. Checked on the same
			// join Apply performs, against the body on disk under the
			// lock.
			joined := core.AppendBody(it.Body, *args.BodyAppend)
			if _, bad := tooLong("update", "body", joined, maxAppendedBodyLen); bad {
				return fmt.Errorf(
					"body_append would grow body past %d characters (body is %d now, would be %d)",
					maxAppendedBodyLen, utf8.RuneCountInString(it.Body), utf8.RuneCountInString(joined))
			}
		}
		upd.Apply(it)
		return nil
	})
	if ch == nil {
		return textContent(errBody), true
	}
	it, changed := ch.Item, ch.Changed
	body, isErr := encodeJSON(it)
	if isErr {
		return textContent(body), true
	}
	if !changed {
		return []toolContent{
			{Type: "text", Text: body},
			{Type: "text", Text: fmt.Sprintf("ask update: %s already reads as requested", it.ID)},
		}, false
	}
	return textContent(body), false
}

// resolveID opens the store and resolves an id-or-prefix to a full id.
// On success returns (store, fullID, 0, "", true). On any failure returns
// the appropriate (exit-code, stderr-style message, false) tuple so the
// caller can wrap it in an errEnvelope. The verb argument is used only
// for the message prefix.
func resolveID(repoRoot, verb, raw string) (*core.FileStore, string, int, string, bool) {
	store, err := core.OpenStore(repoRoot, nil)
	if err != nil {
		return nil, "", storeErrCode(err), fmt.Sprintf("ask %s: %s", verb, err.Error()), false
	}
	ids, err := store.ListIDs()
	if err != nil {
		return nil, "", 5, fmt.Sprintf("ask %s: %s", verb, err.Error()), false
	}
	full, err := core.ResolvePrefix(raw, ids)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrIDNotFound):
			return nil, "", 3, fmt.Sprintf("ask %s: id %q not found", verb, raw), false
		case errors.Is(err, core.ErrIDAmbiguous):
			return nil, "", 4, fmt.Sprintf("ask %s: %s", verb, err.Error()), false
		default:
			return nil, "", 5, fmt.Sprintf("ask %s: %s", verb, err.Error()), false
		}
	}
	return store, full, 0, "", true
}

// storeErrCode maps a core.OpenStore failure to the §2 exit-code taxonomy
// value carried in the MCP error envelope: 7 when the store is stranded
// (item files present, config.json gone — those asks are real and still
// want a human), 5 for every other open failure including a genuinely
// uninitialized directory (act-55ae5b).
func storeErrCode(err error) int {
	var stranded *core.StrandedStoreError
	if errors.As(err, &stranded) {
		return 7
	}
	return 5
}
