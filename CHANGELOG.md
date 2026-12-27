# Changelog

All notable changes to `ask` are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- `ask harvest --full` copies every item as it is, with its verifier, recipient, resolution,
  subscriptions and fire record. That was what `ask harvest` did with no flag, and is now
  asked for by name (see Changed). Use it for a source you trust, such as a worktree on the
  same host.
- `ask harvest` can import from a store you do not trust, such as one that came back from a
  sandbox, and does so by default; `--untrusted` names that default and changes nothing, and
  is refused together with `--full` (exit 2). Only the text of open items arrives: no
  subscription, fire record, verifier or recipient, and `filed_by` starts with `untrusted:`.
  What is left out is named on stderr, verifier commands also under `verifiers_removed` in
  `--json`, and items that are not open under `skipped`. An item `ask new` would refuse is
  refused (exit 5).
- The skill says where an agent may file: only into a store someone collects. In a sandbox
  with no word on collection it lists its asks in the report or pull request text and does
  not run `ask init`. The skill and the README carry a recipe for filing over ssh that
  quotes every argument for the far shell.
- `ask list --mentions=<ref>` finds the items that name a ref: its `tracker_ref`, an element
  of its `blocks`, or the ref as a whole token in its title or body (not adjoined by a
  letter, digit or underscore). An item never matches on its own id, and ask matches the
  string without resolving it. Repeatable (OR) and composes with the other filters as AND;
  validated like `--blocks` (exit 2). It is the lookup to run before closing a tracker
  issue, `ask list --status=open --mentions=<issue-id>`, so asks that the closed work
  settled or changed are not left asking. MCP `ask_list` takes the same filter as
  `mentions`; no existing tool's required arguments change. The ask skill now carries
  that close-time step.
- `ask update <id> --verifier '<cmd>'` replaces an item's verifier command in place, and
  `--verifier-clear` removes the verifier. Before this there was no way to fix a verifier
  that checked the wrong thing or pinned an exact version short of hand-editing the item
  JSON. An existing verifier keeps its type and timeout; an item with none gains a shell
  verifier with the default 60s timeout. The two flags are mutually exclusive, and an empty
  `--verifier` is refused (exit 2) in favour of `--verifier-clear`. MCP `ask_update` takes
  the same edit as `verifier` (the command string) and `verifier_clear: true`.
- `ask new --blocks act-X` prints the second step of the block handshake. `--blocks` alone
  does not hide the act issue from `act ready`; it needs `act dep add act-X --external
  <ask-id>` too, which was easy to forget. Now, for each `--blocks` ref shaped like an act id,
  `ask new` writes that exact command to stderr (`ask new: act ready ignores --blocks until
  the act issue carries the dep; run: act dep add act-X --external ask-Y`), with or without
  `--json`. Stdout is unchanged. MCP `ask_new` adds the same line as one more text part after
  the item in `content[0]`; a result with no act-shaped ref is unchanged.
- MCP `ask_list` reports skipped item files as data. When an unreadable item file was
  skipped, the result carries `"_meta": {"ask/skipped": [{"id", "reason"}]}`, one entry per
  skipped id, so a program can tell a partial list from a complete one without parsing the
  prose warning. Nothing else in the result changes: `content[0]` is still the array, the
  prose warning entries are still there, `isError` is still absent, and a list with nothing
  skipped has no `_meta` key. It is the MCP counterpart of `ask list --strict`.
- `ask list --strict` exits 5 when any item file was unreadable and skipped. Output is the
  same as without the flag (the readable items on stdout, one warning per skipped id on
  stderr); only the exit code changes, and only when something was skipped. It is how a
  caller that reads stdout and the exit code alone tells a complete list from a partial one:
  `ask list --status=open --urgency=blocker --json` prints `[]` and exits 0 both when there
  are no blockers and when the one blocker sits in a skipped file. The default is unchanged.
- `ask subscribe <id> --on <event>[,<event>] --handler <name> [--arg key=value ...]` and
  `ask unsubscribe <id> <subscription-id>` store and remove a subscription: "when this item
  is resolved, closed or reopened, run this handler". A handler is an executable at
  `~/.config/ask/callbacks/<name>` on the host where the store lives. Subscriptions live in
  `.ask/subs/<id>.json`; `ask show` lists them, `ask harvest --full` carries them with their
  item, and the Item schema, `ask show --json` and the MCP tools are unchanged. `subscribe` exits 8
  when the item is already resolved and the subscription names `resolve` (stored anyway),
  6 for an identical subscription, 2 for a closed item.
- A status change runs the handlers subscribed to it: `resolve` for open to resolved, `close`
  for anything to closed, `reopen` for resolved to open, through the CLI and the MCP tools
  alike. The command that changed the item does not wait: it records the fire and starts a
  detached runner, which runs the handler from the project root with a built environment
  (`PATH=/usr/bin:/bin:<ask's directory>:$HOME/.local/bin`, `HOME`, `LANG`, `ASK_ID`,
  `ASK_EVENT`, `ASK_SUB_ID`, `ASK_FIRE_ID`, `ASK_FROM_STATUS`, `ASK_TO_STATUS`, `ASK_AT`,
  `ASK_STORE`, and `ASK_ARG_<KEY>` per argument; nothing inherited) and one JSON object on
  stdin (`item`, `event`, `from`, `to`, `at`, `args`). A handler has 60 seconds, after which
  it and everything it started are killed. Each fire leaves two lines in
  `.ask/fires/<id>.jsonl`, a `started` line and a result line whose state is `ok`, `failed`,
  `not_run`, `spawn_failed` or `timeout`, with the exit code and the last 4096 bytes of
  output. A failing handler never fails or changes the write and is never retried; exit
  codes, stdout and the MCP envelopes of `resolve`, `close` and `reopen` are unchanged.
- `ask fires [<id>] [--json]` reads back what handlers did: one block per fire, oldest first,
  with the output each handler printed; without an id, every fire in the store. `--json` is
  an array of `{item, fire, sub, handler, event, from, to, at, started_at, finished_at, state,
  exit_code, detail, duration_ms, output}`, `[]` when nothing has fired; a fire that has not
  finished has `state: "started"`. CLI-only.
- `ask show` says, under each subscription, what its last 3 fires did, in words (`ok, exit 0
  in 0.4 s`, `failed, exit 22 in 7.2 s`, `not run: no handler named <name> on this machine`,
  `killed at the 60 s timeout`, `started, no result after <age>`), or `not fired yet`, or
  `missed: <event> at <time> by a build that does not fire; not retried` when the item was
  resolved or closed after the subscription was added and no fire was recorded for it. It
  never prints a handler's output. `ask show --json` is unchanged.
- `ask harvest --full` carries an item's fire record with it, as it carries its subscriptions,
  and `--clean` removes the source copy.
- Docs for callbacks: spec §14 (the subs file, the handler contract, firing, the fire record,
  the reads, exit code 8), `docs/callbacks.md` (how to write a handler) and the new
  `ask help callbacks` topic.
- `ask version` distinguishes builds. Without an `-ldflags` stamp it now prints
  `dev+<commit>[.dirty] <commit time>` from the build info Go embeds in every build from a
  checkout, instead of the bare `dev` — so a stale install is visible from the binary itself.
  Release builds still print their stamp; MCP `serverInfo.version` reports the same string.
- `ask new` warns (never refuses) when the title or body uses relative-date language —
  `tomorrow`, `next week`, `in 3 days`, a bare `Monday` — and names the absolute date it
  resolves to at filing time, e.g. `"Tomorrow" ... (Tomorrow = 2026-09-26)`. Asks are read
  long after they are filed; "Tomorrow: run the dogfood" once sat for 63 days.
- `ask update <id>` corrects an item's text in place: `--title`, `--body`,
  `--body-file <path|->`, `--body-append`, `--body-append-file <path|->`. Flag names
  mirror `act update` so the sibling tools stay learnable together. It makes no state
  transition — an open ask stays open while its wording is fixed — which removes the two
  bad workarounds for a rotted ask: editing `.ask/items/<id>.json` by hand, and
  resolve-and-refile (which closes something nobody has done). Requesting text the item
  already has is an idempotent no-op: exit 6, no write.
- Exit code **7**, "stranded store": `.ask/config.json` is absent but `.ask/items/` holds
  item files. Previously indistinguishable from an uninitialized directory (both exit 5,
  same message), so an inbox full of open asks could be swept up and counted as zero.
  Surfaced on the CLI and in the MCP error envelope; `ask init` in that directory is the
  repair and adopts the existing items.

### Changed
- **`ask harvest` with no mode flag imports only the text of open items.** It used to copy
  everything, so a subscription in the source ran a handler on this host. An orchestrator
  that harvests a same-host worktree and needs its verifiers, recipients, subscriptions, fire
  records or items that are no longer open must now pass `--full`. Without it those parts are
  named on stderr and dropped (`--clean` then deletes them with the source item), items not
  open stay in the source, `filed_by` starts with `untrusted:`, and `--json` has two more
  keys, `skipped` and `verifiers_removed`. An item an earlier build already delivered is
  listed under `differs` (`filed_by`) when it is harvested again without `--full`, and
  `--clean` keeps it.
- `ask harvest` can be run again. An item delivered before (same id, same `created_at`) is
  named under `already_delivered` and not copied again, exit 0; it used to refuse the whole
  run as an id collision. An item is now written after its subscriptions and fire record,
  so a run that failed part-way is finished by running it again instead of being blocked by
  its own half-copied item. `--clean` keeps the source files of a delivered item that holds
  anything the target does not (an edited field, a resolution, a subscription, a fire), and
  names it on stderr and under `differs`. A source whose `items/`, `subs/` or `fires/` is a
  symlink, or is the target's own directory, is refused (exit 5). The same id with another `created_at` is still a collision, and a target
  item that cannot be read under a source item's id refuses the run. `--json` gains
  `already_delivered` and `differs`, always arrays.
- `ask help workflow`, `ask help mcp` and the spec no longer say that ask runs nothing and
  that every CLI verb has an MCP tool. ask still never runs a verifier and never polls; it
  now runs a subscribed handler on a status change. The MCP server has seven tools, and
  `init`, `harvest`, `subscribe`, `unsubscribe` and `fires` are CLI-only.
- `make release-local` no longer builds `windows/amd64`. The store lock is unix-only, and
  Windows was already outside the platforms ask ships for.
- The skill's filing rules now carry a **has-agent-arm check**: before filing, state why no
  agent in reach can take the action. "I can't do this from here" is not "no agent can do
  this" — another machine may hold the credential, the tool, or the network path — and a body
  containing a runnable command is the signature of an item that belongs in a tracker, not in
  a human's inbox.

### Fixed
- `ask harvest` does not follow or wait on a source file that is not a plain file. With a
  source `.ask` that was a symlink to another store, `--clean` deleted that store's items; a
  dangling `.lock` symlink created a file outside the source; and a FIFO as `config.json` or
  an item blocked forever. A symlink, FIFO or device as the source's `.ask`, `config.json`,
  `.lock`, or an item, subs or fires file is now refused with or without `--full` (exit 5,
  nothing copied or removed). A source item or subs file that is a symlink used to be read.
- Every verb refuses an argument it does not take (exit 2, naming it, nothing written).
  Extra arguments were ignored, and often the flags after them: `ask new t --json true
  --urgency blocker` filed an ask titled "true" at normal urgency, and `ask harvest --clean
  true --json` ran without `--json`. A switch is given alone or as `--json=true`. A switch
  before the title or id no longer drops the flags after it: `ask new --json t --body b`
  stores the body.
- `ask harvest --from` naming the current store in another letter case, on a volume that
  ignores case, is refused at once (exit 2) as the same store. It waited 10 seconds and
  blamed another process's lock.
- `ask harvest` prints a stray source file's name without its control characters too. A name
  holding an escape sequence reached the terminal as it was in harvest's refusal.
- An id that matches only a stray file in `.ask/items/` no longer prints that file's name raw
  to the terminal. `show`, `resolve`, `close`, `reopen`, `update`, `subscribe` and `fires`
  wrote an escape sequence in the name out as it was; each non-printable character now prints
  as a space. Exit codes, ordinary file names and MCP output are unchanged.
- `ask list` and `ask show` no longer print an item's control characters to the terminal. An
  escape sequence in a title, body or any other text field was written out as stored, so an
  item could clear or rewrite the reader's screen, and a newline in a hand-written title
  forged a row in `ask list`. Each non-printable character now prints as a space. Fields
  that may run over several lines (body, verifier command, verification output, resolution
  note) keep their newlines and tabs. Stored items, `--json` and MCP output are unchanged.
  Joined emoji, and scripts that use zero-width joiners, print intact, now also in
  `ask fires`.
- `ask harvest` no longer splits a fire whose handler is still running. The runner takes no
  lock, so a harvest while a handler ran copied the fire's `started` line alone, and the
  `result` line landed in the source store afterwards (with `--clean`, re-creating
  `.ask/fires/<id>.jsonl` there holding just that line). In the target the fire read
  "started, no result after <age> (it died; it is not retried)" for a handler that had
  finished. `--full` now refuses, exit 5 with nothing written to either store, while any
  source item has a fire with no result line that started less than 90 seconds ago (the
  60-second handler timeout plus the kill, the same window `ask show` uses for "it is
  running"); the message names the item, the fire and the handler. Retry once the handler
  has finished. A fire older than that has a dead runner and does not hold harvest up.
- A Claude Code session started inside a checkout of this repo no longer gets a failing
  `ask` MCP server. The plugin's server was declared in a root `.mcp.json`, which Claude Code
  also reads as project-scope config for any session rooted there; `${CLAUDE_PLUGIN_ROOT}` is
  unset outside the plugin loader, so the server failed to start and shadowed a working
  user-scope `ask` entry. The declaration now lives inline in `.claude-plugin/plugin.json`
  (`mcpServers`), which only the plugin loader reads, and the root `.mcp.json` is gone. The
  installed plugin is unchanged, and Codex keeps reading `.codex-plugin/mcp.json`.
- `ask harvest`'s refusal for a stray source file (a name like `ASK-AAAB.json` that is not an
  id) names the file — `stray file in .ask/items/ not named for an id: ASK-AAAB.json` — in the
  words `ask list` and `ask show` already use, instead of `invalid ask id "ASK-AAAB"`.
- The store refuses any item id that is not exactly `ask-` plus four lowercase hex characters,
  the shape it generates. It used to accept any path-safe string, so on a case-insensitive
  filesystem (the macOS default) `ask harvest` from a store holding `ASK-AAAA.json` passed the
  collision check and silently overwrote the target's `ask-aaaa.json`. Harvest now refuses the
  whole run (exit 5, nothing copied, every bad id named), and `ask list` skips a stray
  non-conforming file in `items/` with the usual per-id warning.
- A stray file in `items/` whose name is not a valid id (`ASK-AAAB.json`) no longer gets in
  the way of real items. It used to count as a prefix match, so `ask show aaa` beside
  `ask-aaaa.json` exited 4 (ambiguous), as did `ask show aaaa` beside an `ASK-AAAA.json` on a
  case-sensitive filesystem. Every verb now resolves to the real item; a prefix that matches
  only the stray exits 5 with a message naming the file. `ask harvest` now names an id
  collision and unreadable source items in one refusal instead of the collision alone.
- `ask harvest` no longer overwrites a stray file in the target store. With a hand-placed
  `ASK-AAAB.json` in the target and `ask-aaab` in the source, on a case-insensitive
  filesystem (the macOS default) harvest exited 0, wrote the ask into the stray file and left
  it named `ASK-AAAB.json`, so `ask list` skipped it; with `--clean` the ask was also gone
  from the source. Harvest now exits 5 naming the file, copying and removing nothing,
  whenever a name in the target's `items/` differs from a source item's file name only in
  case. It compares names, so the refusal is the same on a case-sensitive filesystem.
- `ask harvest` no longer overwrites a stray file in the target's `.ask/subs/` either. With a
  hand-placed `subs/ASK-AAAB.json` in the target and a source `ask-aaab` that has a
  subscription, on a case-insensitive filesystem harvest exited 0, replaced the stray's
  contents with the subscriptions and left it named `ASK-AAAB.json`. Harvest now exits 5
  naming it as `subs/ASK-AAAB.json`, copying and removing nothing, in the same message as the
  other harvest refusals. A source item with no subscriptions writes nothing under `subs/`,
  so a stray matching only such an item does not refuse the harvest.
- A stray file in a store's own `.ask/subs/` is no longer taken for an item's subscriptions.
  With `ask-aaab` and a hand-placed `subs/ASK-AAAB.json`, on a case-insensitive filesystem
  `ask show aaab` listed the stray's subscriptions, `ask subscribe` and `ask unsubscribe`
  rewrote it under its own name, and a status change fired what it held. Those three verbs
  now exit 5 naming `.ask/subs/ASK-AAAB.json`, changing nothing, and a status change fires
  nothing. It compares names, so the refusal is the same on a case-sensitive filesystem; a
  real `ask-aaab.json` beside the stray (possible only there) is used as before.
- Two writers of one item can no longer overwrite each other. `resolve`, `reopen`, `close`
  and `update` (and the MCP `ask_resolve` / `ask_reopen` / `ask_close` / `ask_update` tools) loaded an
  item,
  changed it and saved it with nothing held in between, so of two simultaneous
  `update --body-append` calls one note was silently lost, and two simultaneous `resolve`
  calls could both report the transition as theirs. Writers now hold one advisory lock per
  store (`flock` on `.ask/.lock`) across the whole load, change, save, through a single
  write path shared by the CLI and the MCP server; `harvest` holds both stores' locks. A
  writer that cannot take the lock within 10 s exits 5 with
  `store is locked by another ask process (waited 10s); nothing was written`. Reads take no
  lock. Each atomic write also uses its own temp file name, where every writer of one item
  used to share `<item>.json.tmp`. `ask new` is unchanged: two processes filing at the same
  instant can still collide on an id.
- The MCP server now enforces the length limits its tool schemas advertise. `body`,
  `body_append`, `note`, `reason`, `filed_by`, `tracker_ref`, `verifier.command` and link
  `label` / `url` each carried a `maxLength` that nothing checked, so a caller that ignored
  the schema could file or grow an item of any size. An over-length value is now a
  validation error (code 2) naming the field and the limit, and nothing is written.
  Each limit applies to the argument a call sends, not to what is stored (the one exception
  is the 1048576-character ceiling on the body a `body_append` produces). The CLI is
  unchanged: it applies no cap to `body` or the other free-text fields, on purpose, because
  an ask refused at filing time is lost (spec 1.1 now says so instead of reading as a hard
  limit).
- The MCP server now enforces the rest of what its tool schemas advertise, by checking each
  call against the schema itself: `links` is capped at 32 entries, a link's `label` and
  `url` are required and non-empty, `verifier.timeout_seconds` must be 1..3600 when given,
  and an argument the schema does not declare is refused (every tool advertises
  `additionalProperties: false`), including inside `verifier` and a link. All of these were
  accepted and written before. Also now refused, as the schemas always said: an explicit
  empty string for `recipient`, `urgency` or `verifier.type` on `ask_new`, and for the
  `blocks` / `recipient` filters on `ask_list` — omit the argument instead. Each is a
  validation error (code 2) naming the argument and the bound, and nothing is written.
- `ask help mcp`'s example transcript no longer shows a fixed `0.1.0` as the server
  version; `serverInfo.version` is the build's version string.
- `docs/spec.md` and `ask help mcp` now match the MCP wire: a successful result omits
  `isError` (absent means false), and the error codes a tool call can return are 2, 3, 4,
  5 and 7 — never 6, since an idempotent no-op is a success.
- A failed read no longer mutates the filesystem. `OpenStore` created `.ask/items/` before
  checking for `config.json`, so `ask list` in a directory with no store created a
  store-shaped husk there and *then* errored. Those husks are indistinguishable from real
  stores to anything scanning for `.ask` directories, so one stray read permanently
  enrolled a repo in every future sweep. `.ask/` is now created only by `ask init`, and
  `.ask/items/` only by the first item write.
- `--body-file -` / `--body-append-file -` (and any future `-`-valued flag) now parse
  correctly when the flag precedes the id; the flag reorderer treated a bare `-` as the
  start of another flag and swallowed the id as the flag's value.
- A verifier filed without a timeout is stored with `timeout_seconds` 60, as the spec has
  always said; `ask new --verifier` and the MCP `ask_new` both stored 0. Items already on
  disk with 0 still load and are reported as 60 by `ask show`, `ask list` and the MCP tools.
- `ask new --timeout` is range-checked. With `--verifier`, a value outside 1..3600 exits 2
  naming the range and writes nothing; `--timeout -5` and `--timeout 99999` used to be
  stored as given. An explicit `--timeout 0` is refused too (it used to store the default):
  omit the flag to get the default 60. This is the rule the MCP `ask_new` already applied
  to `verifier.timeout_seconds`.
- The 1024 limit on `recipient` and on each `blocks` ref is 1024 characters, not 1024 bytes.
  `ask new --recipient` / `--blocks` and the MCP `ask_new` both counted bytes, so a
  1024-character value in a non-ASCII script (2048 bytes or more) was refused on both; the
  MCP schema already advertised the limit in characters. Both now use one validator, and
  the `ask list --recipient` / `--blocks` filters on the CLI count the same way.
- `ask list`'s warning for a stray file in `items/` names the file. It read
  `ask list: skipped ASK-AAAB: load item: invalid ask id "ASK-AAAB"`, which looks like a bad
  id rather than a misnamed file; it now reads `ask list: skipped ASK-AAAB: invalid ask id:
  stray file in .ask/items/ not named for an id: ASK-AAAB.json`. The line's shape and the
  `id` in MCP `_meta["ask/skipped"]` are unchanged (only that entry's `reason` text follows),
  and a skip for a validly named but unreadable item reads as before.
- MCP `ask_list` counts its `recipient` and `blocks` filters in characters too. It still
  counted bytes, so an item filed with a 1024-character non-ASCII ref (accepted by `ask new`
  and `ask_new`) could not be filtered for through MCP: the filter was refused with
  `recipient: ref exceeds 1024 characters`. It now uses the same validator as the rest.
- The title limit is 200 characters, not 200 bytes. `ask new`, `ask update --title` and the
  MCP `ask_new` / `ask_update` tools counted bytes, so a 200-character title in a non-ASCII
  script was refused with `title must be 1..200 characters`. All four now count Unicode code
  points, through the one validator in `internal/core`; `ask new` no longer carries its own
  copy of the title rules.
- An MCP `body_append` to an item whose body is already past 16384 characters now succeeds.
  The CLI files bodies of any length, and `ask_update` refused every append to such an item
  with `body_append would grow body past 16384 characters`, leaving it uneditable over MCP.
  The 16384 cap is on the `body_append` argument, not on the body that results. The result
  has its own ceiling of 1048576 characters, so a client appending in a loop still cannot
  grow an item without limit: an append past it is a validation error (code 2) and writes
  nothing. The CLI has no ceiling.

## [0.2.1]

### Fixed
- MCP `serverInfo.version` now reads the stamped `internal/version.Binary` (the same
  source as `ask version`) instead of a hardcoded `0.1.0` literal, so it no longer
  drifts from the release version. verify-release check 7 gates this going forward.

## [0.2.0]

### Removed
- `ask install-skill` command and the in-binary skill `go:embed`. Skill delivery is now
  plugin-first: `/plugin install ask@ask` ships and auto-discovers the skill. The bare
  binary is CLI-only; a source install (`install.sh`) copies `skills/ask/` from the
  checkout, and non-plugin users can copy it from a repo clone.

## [0.1.0]

### Added

- Initial public release: single Go binary with an embedded skill and in-process MCP server.
- Self-contained plugin (per-repo marketplace) for Claude Code, Cowork / Claude Desktop, and Codex — the canonical install; the bundled binary runs with no separate setup.
- Non-plugin setup via `ask install-skill` (writes the skill to the host) and `ask mcp` (MCP server).
- Per-arch binaries (darwin / linux × amd64 / arm64) + uname launcher committed into the plugin and built by CI under the commit-to-main release model.
