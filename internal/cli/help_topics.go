package cli

// helpTopics holds the long-form prose printed by `ask help <topic>`.
// Each entry is plain text intended for terminal display. The dispatcher
// in help.go exits 2 when an unknown topic is requested.
var helpTopics = map[string]string{
	"workflow":  workflowTopic,
	"verifier":  verifierTopic,
	"mcp":       mcpTopic,
	"schema":    schemaTopic,
	"callbacks": callbacksTopic,
}

const workflowTopic = `ask help workflow — state transitions and the agent contract

ask is a state store. Items move through three states: open, resolved,
closed. Every CLI verb (and every MCP tool) is one transition on the
state machine. ask itself never runs verifiers and never polls. The one
thing it runs is a callback: when an item is resolved, closed or
reopened, ask runs a subscribed handler for each subscription that names
that change (ask help callbacks). Agents and orchestrators drive
everything else around it.

States
  open      Filed and awaiting human action.
  resolved  The human said done; no agent has verified or closed yet.
  closed    Final. Verifier passed, or the item was cancelled/dismissed.

Transition verbs
  ask new <title> [flags]    Files a new item. Status starts as open.
  ask resolve <id> [--note]  open -> resolved. Clears verification_output.
  ask reopen <id> [--reason] resolved -> open. Reason is captured as
                             verification_output (it is the verifier's
                             stdout+stderr on the failure path).
  ask close <id> [--reason]  open|resolved -> closed. From resolved this
                             is the normal "verified, done" path. From
                             open this is cancel/dismiss; --reason is
                             recommended in that case and populates
                             resolution_note.

Text correction (no transition)
  ask update <id> [--title] [--body | --body-file <path|->]
             [--body-append <text> | --body-append-file <path|->]
             [--verifier <cmd> | --verifier-clear]
                             Correct an item's title, body, or verifier
                             in place.
                             Status, timestamps and every other field are
                             untouched — an open ask stays open while its
                             wording is fixed. --body-append adds a dated
                             status correction to the end of the body,
                             separated by a blank line; prefer it to
                             rewriting what was true when the ask was
                             filed. Never resolve-and-refile an ask that
                             still needs the human just to fix its text.
                             --verifier replaces a wrong or stale
                             verifier command (keeping its timeout);
                             --verifier-clear removes the verifier.

Cross-store move
  ask harvest --from <path>  Copy the text of every open item under
                             <path>/.ask/items/ into the current store.
                             Used by orchestrators that dispatch subagents
                             into git worktrees: each worktree gets its
                             own gitignored .ask/, so items filed there
                             are invisible to the main checkout until
                             harvested. A re-run is a no-op: an item already
                             delivered (same id, same created_at) is named
                             and not copied again, so run it again after a
                             failure. An id the current store uses for
                             another item, an item on either side that
                             cannot be read, or source==target refuses the
                             call with nothing copied. --clean removes the
                             source files of every item this store now
                             holds in full. One that holds anything this
                             store does not (an edited field, a
                             resolution; with --full also a subscription
                             or a fire) is kept, and named on stderr and
                             under "differs" in --json; exit stays 0. A source .ask, or
                             anything harvest uses in it, that is a
                             symlink or a FIFO, or a source directory that
                             is this store's own, is refused (exit 5).
                             What the default drops: subscriptions and
                             fire records are not opened, verifier and
                             recipient arrive null, and filed_by starts
                             with "untrusted:". Each part left out is
                             named on stderr, and a verifier's command
                             also under "verifiers_removed" in --json:
                             read it before restoring it with ask update
                             --verifier. Items not open are named as
                             skipped and stay in the source. An item ask
                             new would refuse stops the run (exit 5).
                             --clean removes the dropped parts with the
                             rest once they are named, and keeps a source
                             whose text was neither imported nor printed
                             exactly.
                             --untrusted names this default and changes
                             nothing.
  ask harvest --from <path> --full
                             Copy items of every status as they are, with
                             their verifier, recipient, subscriptions and
                             fire record. Right for a worktree on this
                             host whose agent you trust, when those parts
                             must survive. Never for a sandbox's returned
                             tree: a subscription in the source then runs
                             a handler on this host at the next resolve.
                             Not together with --untrusted (exit 2).

Callbacks (no transition)
  ask subscribe <id> --on <event>[,<event>] --handler <name>
                [--arg key=value ...]
                             Store "when this item is resolved, closed
                             or reopened, run this handler". Never runs
                             the handler itself.
  ask unsubscribe <id> <subscription-id>
                             Remove one subscription.
  ask fires [<id>]           Show what the handlers did, with the output
                             each one printed.
  See ask help callbacks.

Transition matrix
  From         resolve                       reopen                       close
  open         -> resolved (clears v_out)    no-op                        -> closed (cancel/dismiss; reason -> resolution_note)
  resolved     no-op                         -> open (reason -> v_out)    -> closed (preserves verified_at)
  closed       error                         error (re-file is canonical) no-op

One-shell example
  $ ask new "Set up Gmail OAuth" --urgency=blocker \
      --verifier 'pnpm test:gmail-auth'
  ask-3c89
  $ ask resolve ask-3c89        # human said done
  $ pnpm test:gmail-auth        # an agent runs the verifier
  $ ask close ask-3c89          # exit 0 -> close
  # if the verifier exited nonzero, instead:
  $ ask reopen ask-3c89 --reason "$(pnpm test:gmail-auth 2>&1)"

Idempotency
  Any verb in its target state returns exit 6 with a stderr warning and
  the success-shape on stdout (id or item). Scripts that care can branch
  on exit 6; scripts that don't can treat 0 and 6 as equivalent.

Verifier cwd/timeout semantics (for the agent that runs the verifier)
  - cwd: the directory containing .ask/ (the project root for the ask
    inbox, which may not be the agent's cwd at the moment of resume).
  - env: inherits the calling process's environment.
  - timeout_seconds: advisory. ask v1 stores it but does not enforce it;
    the agent that executes the command is expected to honor it.
  - missing command: a verifier whose command no longer exists exits
    nonzero like any other failure and triggers reopen. The shell error
    lands in verification_output — usually the desired affordance,
    because it surfaces the broken verifier to the human.

Orchestrator checkpoint convention
  ask has no event bus. An orchestrator that wants to react to ask
  state polls, or subscribes a handler to the items it is waiting on
  (ask help callbacks). The recommended polling cadence:
    - Before claiming new work in a long loop:
        ask list --status=open --urgency=blocker --strict
      If non-empty, halt or address. --strict makes the exit 5 when
      an unreadable item file was skipped, so an empty list with exit
      0 really means no blockers.
    - At session start:
        ask list --status=resolved
      Run any attached verifiers and close/reopen before doing other
      work. Surface reopens to the human before proceeding with anything
      dependent on the original resolution.
    - When watching a specific item to close: poll ask show <id> (or
      ask list --status=closed) at whatever cadence fits the loop.
  These are conventions, not behaviors ask enforces. If an orchestrator
  skips them, ask's state stays consistent; the orchestrator just won't
  react.
`

const verifierTopic = `ask help verifier — when, why, and the v1 shell shape

A verifier is an optional, agent-executed programmatic check that
confirms a human-reported resolution is real. ask itself never runs
verifiers in v1; it stores the schema and exposes the verbs. The agent
that picks up a resolved item runs the verifier and reports pass/fail by
calling ask close or ask reopen.

When to attach a verifier
  Attach when a programmatic check exists that meaningfully confirms the
  outcome: a test command, an HTTP probe, a file existing where the
  human was supposed to put it, a credentials path that becomes
  readable. Skip when the only check is judgment ("does this UI feel
  right?", "did we agree on the right plan?") — let the human's resolve
  be authoritative.

  A non-trivial verifier is cheap insurance: if the human resolves but
  the artifact is missing or broken, the verifier reopens the item with
  the failure captured. Without a verifier, the next agent might proceed
  on a false resolution.

The v1 shell shape
  Verifiers in v1 have one type: "shell". The schema is:

    {
      "type":            "shell",
      "command":         "pnpm test:gmail-auth",
      "timeout_seconds": 60
    }

  The reserved values "url" and "mcp" are explicitly rejected by ask new
  validation in v1 so future versions can claim them.

  Execution contract (for the agent that runs the command):
    - cwd: the directory containing .ask/.
    - env: the calling process's environment, unmodified.
    - shell: the user's interactive shell ($SHELL, or sh as fallback).
      ask does not invoke the command itself; the agent passes the
      string to the shell.
    - timeout_seconds: advisory. ask stores it; agents are expected to
      honor it. Default is 60 when a verifier is supplied without an
      explicit timeout.
    - On timeout: treat as nonzero exit; the captured output should
      include a marker noting the timeout (e.g. "[timeout after 60s]")
      and ask reopen --reason is called with that text.

Three recipes

  1. Command exit code (a test, a lint, a build)

       ask new "Set up Gmail OAuth" \
         --verifier 'pnpm test:gmail-auth'

     The command exits 0 iff the auth flow works; nonzero on any
     failure. This is the most common shape.

  2. File existence (a credential, a generated artifact)

       ask new "Drop service-account.json into config/" \
         --verifier 'test -s config/service-account.json'

     Use test -s (file exists AND is non-empty), not test -e — an empty
     file is almost always wrong. test -s exits 0 on a non-empty regular
     file, 1 otherwise. The agent will reopen with "stat: ..." style
     output captured.

  3. HTTP probe via curl

       ask new "Bring staging API back online" \
         --verifier 'curl -fsS https://staging.example.com/health'

     -f makes curl exit nonzero on HTTP 4xx/5xx; -s silences progress;
     -S still shows errors on stderr. The verifier passes only when the
     endpoint returns 2xx. For probes needing a specific body, pipe
     through grep:
       curl -fsS https://example.com/health | grep -q '"ok":true'

Missing-command behavior
  If the verifier shell command is missing (binary renamed, project
  layout shifted, path changed), the shell exits nonzero (typically
  127), the agent captures the "command not found" message, and ask
  reopen lands that text in verification_output. The human sees the
  reopen with the broken verifier as the failure note, and the canonical
  fix is: ask close <stale-id> --reason "verifier stale" and ask new a
  fresh item with the corrected verifier. ask v1 has no edit verb.

A verifier that returns 0 but no longer tests what it used to is a
silent failure ask cannot detect. Verifier maintenance is the human's
job, like any other test in the project.
`

const mcpTopic = `ask help mcp — MCP tools and an example transcript

ask mcp starts a stdio JSON-RPC 2.0 server speaking MCP protocol
2024-11-05. Server name: ask-mcp. The server exposes seven tools, one
for each verb an agent uses on an item in the middle of its own loop:
ask_new, ask_list, ask_show, ask_update, ask_resolve, ask_reopen and
ask_close. The verbs that set up or administer a store or its callbacks
(init, harvest, subscribe, unsubscribe, fires) are CLI-only.
Tool shapes mirror the CLI flags; semantics are identical in both
directions, callbacks included: a status change made through a tool
runs the handlers subscribed to it exactly as the CLI verb does, and the
tool's result does not change (ask help callbacks).

Flags
  --workdir <path>   chdir to <path> before serving. Useful on Codex
                     Desktop / Codex VS Code where the MCP server's cwd
                     is not the user's workspace (upstream bugs
                     openai/codex#9989, #16390). The Codex CLI sets the
                     cwd correctly; --workdir is the IDE/Desktop escape
                     hatch.

Tools

  ask_new
    Args:
      title       (required) string, 1..200 chars
      body        string, 0..16384 chars (an MCP limit; the CLI
                  applies no body cap)
      urgency     "blocker" | "normal" | "fyi"   (default "normal")
      filed_by    string, <=256 chars
      recipient   string, 1..1024 chars, non-whitespace; opaque
                  agent-to-agent label (e.g. agent:data-prep,
                  human:andrew, team:reviewers). Absent = implicit
                  human. ask never interprets the format.
      tracker_ref string, <=256 chars
      verifier    { type:"shell", command:string,
                    timeout_seconds:int 1..3600 }
      links       array of { label, url }, max 32 entries
      blocks      string[] of opaque cross-tool refs (each 1..1024
                  chars, non-whitespace); ask never interprets the
                  format. Typically act-XXXX ids.
    Returns: the created Item object as content[0]; each act-shaped
    blocks ref adds one text part with the act-side command,
    act dep add <act-id> --external <new-ask-id>.

  ask_list
    Args:
      status     string[] subset of ["open","resolved","closed"]
      urgency    string[] subset of ["blocker","normal","fyi"]
      blocks     string (single ref); filters to items whose blocks
                 array contains this ref (exact match)
      recipient  string (single ref); filters to items whose
                 recipient field equals this ref. Items without a
                 recipient never match an explicit filter.
      mentions   string (single ref); filters to items that name it:
                 trimmed tracker_ref equals it, blocks contains it,
                 or it is a whole token in title or body (not
                 adjoined by a letter, digit or underscore). Never
                 matches an item's own id.
      all        boolean (mutually exclusive with status)
    Returns: array of Item objects in display order (urgency desc,
    then created_at asc, then id asc). Empty array when none match.
    Default filter (when status omitted and all is not true): status
    != closed.
    An item file that cannot be read is skipped, and the list is then
    partial. The result says so in two places: one extra text element
    per skipped id ("ask list: skipped <id>: <reason>"; for a stray
    file not named for an id the reason names the file) after the
    array, and, for a program, the result's _meta object:
      "_meta": { "ask/skipped": [ { "id":"ask-b4ba",
                                    "reason":"<reason>" } ] }
    _meta is there only when something was skipped; a complete list
    has no _meta key.

  ask_show
    Args: id (required) — any non-empty hex prefix, with or without
    the "ask-" prefix.
    Returns: the Item object.

  ask_update
    Args: id (required), plus title and/or one of body (replace; an
    empty string clears it) or body_append (add a note after a blank
    line). Corrects the text in place; makes no state transition.
    Returns: the updated Item object.

  ask_resolve
    Args: id (required), note (optional string).
    Returns: the post-transition Item object.

  ask_reopen
    Args: id (required), reason (optional string). Reason is captured
    as verification_output (verifier failure output, typically).
    Returns: the post-transition Item object.

  ask_close
    Args: id (required), reason (optional string). From resolved this
    is the normal verified-done path. From open this is cancel/dismiss
    and reason is recommended (it lands in resolution_note).
    Returns: the post-transition Item object.

Response envelope
  Every successful call returns:
    { "content": [{ "type":"text", "text":"<json>" }] }
  The text field is the same JSON the CLI emits with --json. Agents
  JSON-parse the text. A successful result carries no isError key at
  all; absent means false. isError appears, as true, only on errors.

Error envelope
  On any non-success outcome:
    { "content": [{ "type":"text",
                    "text":"{\"code\":3,\"message\":\"ask-9999: not found\"}" }],
      "isError": true }
  code is one of the CLI exit codes a tool call can fail with:
    2  validation error (an argument that breaks the tool's
       inputSchema, including one the schema does not declare;
       unknown tool; refused transition)
    3  id not found
    4  ambiguous id prefix
    5  I/O error, or no .ask/ here (run ask init)
    7  stranded store: item files present, config.json missing
  code is never 6. An idempotent no-op (CLI exit 6) is a success: no
  error envelope, no isError, the item payload plus an extra text
  element containing the warning.

Example transcript

  -> { "jsonrpc":"2.0", "id":1, "method":"initialize",
       "params":{ "protocolVersion":"2024-11-05" } }
  <- { "jsonrpc":"2.0", "id":1,
       "result":{ "protocolVersion":"2024-11-05",
                  "serverInfo":{"name":"ask-mcp","version":"<version>"} } }
  (<version> is this build's version string, the one "ask version"
  prints.)

  -> { "jsonrpc":"2.0", "id":2, "method":"tools/call",
       "params":{ "name":"ask_new",
                  "arguments":{
                    "title":"Set up Gmail OAuth",
                    "urgency":"blocker",
                    "verifier":{ "type":"shell",
                                 "command":"pnpm test:gmail-auth",
                                 "timeout_seconds":60 } } } }
  <- { "jsonrpc":"2.0", "id":2,
       "result":{ "content":[{"type":"text",
                              "text":"{\"id\":\"ask-3c89\",\"title\":\"Set up Gmail OAuth\",...}"}] } }

  -> { "jsonrpc":"2.0", "id":3, "method":"tools/call",
       "params":{ "name":"ask_list",
                  "arguments":{ "status":["open"], "urgency":["blocker"] } } }
  <- { "jsonrpc":"2.0", "id":3,
       "result":{ "content":[{"type":"text",
                              "text":"[{\"id\":\"ask-3c89\",...}]"}] } }
`

const schemaTopic = `ask help schema — Item fields and project config

ask stores state as JSON files under .ask/. The on-disk shape and the
--json output shape are the same object; every field is always present
(no omitempty), with null for unset optionals.

Per-repo layout
  .ask/
    config.json          # project identity
    items/
      ask-3c89.json
      ask-7ecd.json

.ask/ is added to .gitignore by ask init when a git repo is present.
Items are per-user, per-machine — they do not sync via git.

Item object (.ask/items/ask-XXXX.json)

  Field                Type            Notes
  id                   string          "ask-" + 4 hex chars, lowercase.
                                       sha256(project_id || created_at
                                       || title)[0:2] in hex. Collisions
                                       resolved by +1ns bump on
                                       created_at, up to 1024 retries.
  title                string          1..200 chars after trim, no
                                       newlines. Required.
  body                 string          Default "". No cap through the
                                       CLI; <=16384 chars per MCP
                                       argument.
  urgency              string          blocker | normal | fyi. Default
                                       normal. ask itself does nothing
                                       with urgency beyond storing it;
                                       orchestrators read it.
  status               string          open | resolved | closed.
  filed_by             string | null   Free-form, <=256 chars. By
                                       convention: "<agent-kind>:
                                       <session-id>". Optional.
                                       Consumer: agents debugging "where
                                       did this ask come from?" — e.g.
                                       picking which session transcript
                                       to grep. Not surfaced in ask list
                                       output; read via ask show or
                                       --json. Set it when the filing
                                       session is non-obvious; skip when
                                       it isn't.
  recipient            string | null   Free-form, 1..1024 chars
                                       (characters, not bytes),
                                       non-whitespace. Optional
                                       agent-to-agent label naming who
                                       should pick the ask up.
                                       Absent (null) = implicit human
                                       (the user of this .ask/).
                                       Recommended format:
                                       "<kind>:<id>" — agent:data-prep,
                                       human:andrew, team:reviewers.
                                       ask never interprets the format;
                                       orchestrators do (typically by
                                       prefix-scoping their poll).
                                       Filter: ask list --recipient
                                       <ref>. The receiving agent's
                                       canonical pattern is a cron
                                       poll: ask list --recipient
                                       agent:<name> --status open.
  tracker_ref          string | null   Free-form cross-reference (act
                                       id, beads, GH#, ...). <=256.
                                       Consumer: agents correlating an
                                       ask back to the work item that
                                       motivated it ("what was act-3c89
                                       trying to do when it filed this?")
                                       and humans reading ask show. ask
                                       never interprets the string — no
                                       linkification, no fetch. Not
                                       surfaced in ask list. The newer
                                       blocks field carries the
                                       *forward* edge (ask → tracker
                                       issue this ask blocks); tracker_ref
                                       is the *backward* "who filed this"
                                       pointer. They overlap when an
                                       agent files an ask for the issue
                                       it's currently working on.
  verifier             object | null   See below.
  links                array           Array of { label, url } objects.
                                       Always present, [] when none.
                                       Max 32 entries; label 1..120,
                                       url 1..2048, url not validated
                                       beyond non-empty.
                                       Consumer: agents rendering ask
                                       show to a human, who may render
                                       url as clickable. "Open this URL
                                       and click X"-shaped asks should
                                       populate links so the human can
                                       click instead of copy-pasting
                                       from body. CLI ingest: today
                                       links are JSON-ingest-only (set
                                       via MCP ask_new or by writing the
                                       item JSON directly); ask new has
                                       no --links flag in v1.
  blocks               array           Array of opaque cross-tool refs
                                       (strings) this ask is blocking.
                                       Always present, [] when none.
                                       Each ref 1..1024 chars
                                       (characters, not bytes),
                                       non-whitespace. ask never
                                       interprets the format;
                                       orchestrators do (typically an
                                       act-XXXX id, but any string).
  resolution_note      string | null   Set by resolve --note or by close
                                       --reason from open/resolved.
                                       Preserved across subsequent
                                       transitions. <=16384 per MCP
                                       argument.
  verification_output  string | null   Verifier output captured by
                                       reopen --reason. Cleared on
                                       resolve. <=65536, truncated with
                                       "\n[truncated]\n" if longer.
                                       Presence + status=="open" is the
                                       "came back with an error"
                                       condition a UI renders.
  created_at           string          RFC 3339 UTC, "Z" suffix,
                                       nanosecond precision when
                                       nonzero. Required.
  resolved_at          string | null   RFC 3339 UTC. Set on transition
                                       to resolved.
  verified_at          string | null   RFC 3339 UTC. Set exactly once,
                                       only when a verifier exited 0.
                                       Preserved across later
                                       transitions as a historical
                                       record.
  closed_at            string | null   RFC 3339 UTC. Set on every
                                       transition to closed.

Verifier object

  Field            Type     Notes
  type             string   v1 accepts only "shell". "url" and "mcp"
                            are reserved and rejected by ask new.
  command          string   1..4096 chars. The agent passes this to
                            the user's shell; ask never executes it
                            in v1.
  timeout_seconds  integer  1..3600. Default 60 when a verifier is
                            supplied without an explicit timeout.
                            ask new --timeout and ask_new both
                            refuse a value outside the range, an
                            explicit 0 included (exit/code 2).
                            Items filed by older versions may hold
                            0 on disk; ask reports those as 60.
                            Advisory; ask does not enforce.

Link object

  { "label": "OAuth console",
    "url":   "https://console.cloud.google.com/..." }

ProjectConfig (.ask/config.json)

  {
    "project_id":   "01HXYZ...",                // ULID, generated on
                                                // init. Opaque, stable
                                                // across renames/moves.
    "display_name": "my-project",               // defaults to repo
                                                // basename; editable.
    "created_at":   "2026-05-15T10:30:00Z"
  }

project_id is the input to the id hash and is the only stable handle on
a project. display_name is what UIs render; renaming the directory does
not change project_id.
`

const callbacksTopic = `ask help callbacks — run a handler when an item changes

A subscription says: when this item is resolved, closed or reopened, run
this handler. It lets a party other than the one that filed an item be
told when the item changes, without polling. ask stores subscriptions
beside the item, and the command that changes the item starts the
handlers and does not wait for them.

Verbs (CLI-only; there are no MCP tools for these)
  ask subscribe <id> --on <event>[,<event>] --handler <name>
                [--arg key=value ...] [--json]
      Events: resolve (open -> resolved), close (anything -> closed),
      reopen (resolved -> open), or any for all three. Stores the
      subscription and prints the item's current status. It never runs
      the handler. --arg is repeatable: at most 16, key matching
      ^[a-z][a-z0-9_]{0,31}$, value at most 1024 bytes. An item holds at
      most 32 subscriptions.
      Exit: 0 stored. 8 stored, but the item is already resolved and the
      subscription names resolve, so nothing fires unless the item is
      reopened and resolved again. 6 an identical subscription exists;
      nothing added. 2 the item is closed (it never changes again), or a
      bad or unknown handler name, or a bad argument; nothing stored.
  ask unsubscribe <id> <subscription-id> [--json]
      Removes one subscription. The id is the 8-hex id ask show lists;
      any unambiguous prefix will do. Exit 3 not found, 4 ambiguous.
  ask fires [<id>] [--json]
      What the handlers did: one block per fire, oldest first, with the
      output each handler printed. Without an id, every fire in the
      store. --json is an array of {item, fire, sub, handler, event,
      from, to, at, started_at, finished_at, state, exit_code, detail,
      duration_ms, output}; a fire that has not finished has state
      "started". No fires is [] and exit 0.
  ask show <id>
      Lists each subscription and, under it, its last 3 fires in words:
        <time>  resolve   ok, exit 0 in 0.4 s
        <time>  resolve   failed, exit 22 in 7.2 s
        <time>  resolve   not run: no handler named <name> on this machine
        <time>  resolve   killed at the 60 s timeout
        <time>  resolve   started, no result after <age> (it is running)
        not fired yet: no resolve since this was added
        missed: resolve at <time> by a build that does not fire; not retried
      It never prints a handler's output; ask fires does.

Handlers
  A handler is an executable file at ~/.config/ask/callbacks/<name>, on
  the host where the store lives. The name matches
  ^[a-z0-9][a-z0-9_-]{0,63}$. ask subscribe refuses a name with no
  executable behind it and lists the handlers that are installed.

  What a handler is run with:
    working directory  the project root (the directory holding .ask/)
    environment        built, not inherited. Exactly:
                         PATH=/usr/bin:/bin:<ask's directory>:$HOME/.local/bin
                         HOME, LANG
                         ASK_ID, ASK_EVENT, ASK_SUB_ID, ASK_FIRE_ID,
                         ASK_FROM_STATUS, ASK_TO_STATUS, ASK_AT,
                         ASK_STORE (the project root)
                         ASK_ARG_<KEY> for each --arg, key upper-cased
                       Nothing else from the process that changed the
                       item reaches the handler.
    standard input     one JSON object: {item, event, from, to, at,
                       args}. item is the Item as the store holds it.
    time               60 seconds. Then the handler and everything it
                       started are killed.

  What a handler can rely on, and what it cannot:
    - It runs at most once per subscription per change. It is never
      retried: not after a failure, not after a timeout, not if the
      machine went down while it ran. Whoever cannot afford to miss a
      change should not rely on the handler alone: poll as well, or
      check ask fires.
    - Its exit code and the last 4096 bytes of what it wrote to stdout
      and stderr are stored in the store and shown by ask fires to
      anyone who can read the store: never print a secret.
    - It cannot fail, delay or change the write that fired it. The
      resolve, close or reopen has already happened and has already
      returned.
    - A change that is a no-op (exit 6) fires nothing, and neither does
      ask update.

  Keep a handler's own settings out of the callbacks directory, where
  every file is a handler. The convention is
  ~/.config/ask/callback-config/<name>.env, mode 0600, read by the
  handler itself. ask does not read it.

  Example: a handler that records every change it is told about.

    $ mkdir -p ~/.config/ask/callbacks
    $ cat > ~/.config/ask/callbacks/record <<'EOF'
    #!/bin/sh
    # stdin is the JSON payload, on one line with no newline after it.
    { cat; echo; } >> "$HOME/ask-changes.jsonl"
    echo "recorded $ASK_EVENT of $ASK_ID"
    EOF
    $ chmod +x ~/.config/ask/callbacks/record
    $ ask subscribe ask-3c89 --on any --handler record --arg thread=abc
    ask-3c89: subscribed 6d69ca27 (resolve,close,reopen -> record); status open
    $ ask resolve ask-3c89
    $ ask fires ask-3c89

Where it lives
  .ask/subs/<id>.json    an item's subscriptions. Removed with the last.
  .ask/fires/<id>.jsonl  an item's fire record: two lines per fire, a
                         started line and a result line. Mode 0600.
  ask harvest --full carries both with the item; without --full neither.
  A carried fire record is the source store's account of what ran;
  harvest does not check it.
  While a fire has no result line and started under 90 s ago, its
  handler may still be running, and --full refuses (exit 5, the item
  named): retry once the handler has finished. An item delivered before
  is not copied again, so there it refuses nothing and --clean keeps the
  source files.

Older builds
  A build of ask from before callbacks leaves subscriptions on disk and
  fires nothing: a long-running ask mcp server started before an upgrade
  is such a build until it is restarted. ask show reports a resolve or
  close made that way as missed. A missed reopen cannot be detected,
  because a reopen stamps no time on the item.

Full contract: docs/spec.md §14. A longer guide to writing a handler:
docs/callbacks.md.
`
