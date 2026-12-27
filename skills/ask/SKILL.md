---
name: ask
metadata:
  version: "0.2.1"
description: >
  Use when you need a human to take an action an agent can't (sign in, set up a
  credential, place a file, give UI feedback) and the action outlives the
  current chat. Trigger in any repo with a .ask/ directory; on "what's in my inbox", "what do you need from me", "anything
  blocking you", "file an ask", "ask request", ask-XXXX ids, or ask MCP tools;
  and whenever listing follow-ups, next steps, or human-action items
  ("you'll need to", "the user should"). Each is an ask, not a chat bullet; if
  the user's own tree has no store, run ask init.
---

# ask — agent-to-human request inbox

ask is an agent-first request inbox (a Go binary + MCP server): agents file the actions they can't take themselves for a human to do. This skill is the conventions layer; the mechanics live in `ask help`.

**Reference files (read when the situation applies):**

- `references/when-to-file.md` — anti-patterns and judgment heuristics; read before filing if unsure the thing is actually an ask.
- `references/verifier-recipes.md` — verifier shapes for the v1 shell verifier (exit code, file existence, HTTP probe, env-var).
- `references/on-resume.md` — verifying resolved items on resume, and orchestrator-checkpoint polling in long loops.
- `references/feedback-patterns.md` — the same-session feedback shortcut and the feedback-destination pattern for fyi-feedback asks.

## Bootstrap

Run `ask help` once at the start of any session in an ask-enabled project — it carries the mechanics (flags, field names) this skill assumes. If it fails (binary not on PATH), the tool likely ships bundled: look for `bin/ask` at the plugin root (`${CLAUDE_PLUGIN_ROOT}/bin/ask`), or `find / -path '*/bin/ask' -o -path '*/bin/ask-*' 2>/dev/null`. A platform-suffixed binary is invoked by name: `ask-$(uname -s | tr 'A-Z' 'a-z')-$(uname -m | sed -e s/x86_64/amd64/ -e s/aarch64/arm64/)`. If the plugin dir is read-only, copy `bin/` somewhere writable and `chmod +x`. Only if no bundled binary exists, follow the [ask README](https://github.com/aac/ask#installation).

## Where to file: only into a store someone collects

`.ask/` belongs to one working tree. It is gitignored and never syncs, and the human reads one store. **`ask new` exiting 0 means "stored here", not delivered.** A *sandbox* is any run whose working tree is not the human's: another machine, a container, a CI job, a cloud session, a linked git worktree. Take the first case that fits:

1. **The human's own tree:** file. If there is no `.ask/` yet, `ask init` first.
2. **You were given a shell route to the inbox's machine and the project's directory there:** run every `ask` verb there (recipe below).
3. **You were told this sandbox's store is collected:** `ask new` as usual.
4. **Any other sandbox, including when you were told nothing about collection:** do not run `ask init` or `ask new`. Put an `## Asks` section (§Dispatching subagents) in your report or pull request text. If neither will be read, treat the wall as a failure of the work and stop on it.

In a sandbox, never commit `.ask/`, and don't poll its store for an answer: the human's resolve happens in the inbox's copy. If that store holds asks when the run ends, say how many in your last output, so a missed collection is visible.

**Filing over a remote shell** (case 2):

```sh
# single-quote each argument for the far shell
sq() { for a in "$@"; do printf "'%s' " "$(printf '%s\n' "$a" | sed "s/'/'\\\\''/g")"; done; }

ssh host "cd /path/to/project && ask new $(sq "$title" --body "$body")"   # file; prints the id
ssh host "cd /path/to/project && ask show ask-3c89 --json"                # read the answer
```

- **Quote every argument for the far shell**, `--verifier` and `--note` values included. ssh hands the far side one string, so an unquoted `$(...)` in a body runs there. Use `sq`, not `printf %q`: its `$'...'` output breaks in a far shell such as dash.
- **No local fallback.** If no id comes back, the ask is not known to be filed. Retry or park the blocked work; never file into a local store instead.
- **The directory mapping is the operator's.** Use the host and path you were given. If you have none, you are in case 4.

## When to file vs. not

**Never use ask for anything your harness's native in-conversation mechanisms (clarifying questions, `AskUserQuestion` or the equivalent) would serve.** If the user tells you to file an ask, file it — that's an instruction. But the skill auto-firing on an ambient phrase (a follow-up list, a "you'll need to…") is not a commitment to file: if the right answer is "ask in chat," do that.

**The single predicate: is your current iteration blocked on this answer?**

- **Yes** — ask in chat. The human's response feeds straight back into your loop; filing is indirection.
- **No** — it's ask-shaped. The consumer is a *future* agent (possibly you, once the human has stepped away), acting on their own clock. File it.

The framing is *who consumes the answer, and when* — not "question vs. action." A human decision that a future agent (not you) acts on is ask-shaped even though it reads like a question: "decide the architecture after travel and write it to `docs/decision.md`" is an ask, because your current iteration isn't blocked on it. Conversely, if the human isn't present to answer synchronously, file rather than lose the item in chat.

Apply this to every "next steps," "open items," "follow-ups," or "you'll need to…" list before writing it to chat — recaps, wrap-ups, plan-mode blockers, mid-task walls. Items that pass the predicate go in ask, not a chat bullet (chat is ephemeral; an ask survives). A missing `.ask/` in the human's own tree is no reason to fall back to a handoff doc or chat note: `ask init` and file. In a sandbox, §Where to file decides.

Rules:

- Only file for actions that outlive the current window of human interaction (when the human steps away), not merely the filing agent's session.
- One ask per discrete action. Two distinct human steps (set up OAuth *and* invite a bot) are two asks unless truly atomic.
- Put enough in `body` that a future agent — not the filer — can act on the resolution: URLs, file paths, env-var names, expected outcomes.
- Don't file what you can resolve yourself. If you can write the file, run the command, hit the API — do it. ask is for the boundary you literally cannot cross.
- **Don't file what *any* agent could do — check for an agent arm before filing.** "I can't do this from here" is not "no agent can do this": another machine may hold the credential, the tool, or the network path. Before filing, state why no agent in reach can take the action. If one could, it belongs in the tracker as agent work naming that target, not in the human queue. A body containing a runnable command is the signature of this mistake — file the runnable part as tracked work and keep an ask only for the residue that genuinely needs a human.

Minimal invocation (only `title` and `--body` required):

```sh
ask new "Set up GitHub OAuth app" \
  --body "Create an OAuth app at https://github.com/settings/developers.
Callback URL: http://localhost:3000/auth/callback.
Save client ID and secret to .env.local as GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET." \
  --blocks act-1234
```

`--blocks` is optional: it names the tracker-issue id (`act-XXXX`) whose work is blocked pending this ask. ask stores it verbatim and never interprets it; its consumer is `ask list --blocks=<id>`. Nothing reads it automatically — `act` knows nothing about ask stores, so `--blocks` alone does not change `act ready`. Omit if the ask maps to no tracker issue.

`--blocks` vs `--tracker-ref`: use `--blocks` for a *blocking* relationship — the issue waits on this ask. Use `--tracker-ref` only for a non-blocking back-pointer to the issue that *motivated* the ask (provenance; no queue effect). When in doubt it's `--blocks` — that's the integrated one.

**Blocking an act issue is two steps.** `--blocks` records the edge on the ask side only. To make `act ready` hide the issue (and `act` claim/close refuse it without `--force`), also register the reciprocal block on the act side:

```sh
ask new "..." --blocks act-1234          # prints ask-5678
act dep add act-1234 --external ask-5678  # act ready now hides act-1234
```

`ask new` reminds you: for each `--blocks` ref shaped like an act id it writes the exact second-step command to stderr (`ask new: act ready ignores --blocks until the act issue carries the dep; run: act dep add act-1234 --external ask-5678`), and `ask_new` returns the same line as an extra content part after the item. Run it; stdout is still just the id (or the item under `--json`).

When the ask resolves, clear it with `act update act-1234 --ext-rm ask-5678`, which returns the issue to `act ready`. `scripts/smoke-external-dep.sh` is the end-to-end test of this handshake.

## Urgency

`blocker | normal | fyi`. Be honest — urgency decides whether the human's day gets interrupted, and a needless `blocker` erodes trust in the signal.

- `blocker` — orchestrators halt the blocked work loop after filing. Only when a downstream consumer truly cannot proceed.
- `normal` — the default. Needed soon, not this minute.
- `fyi` — address when convenient; orchestrators keep working.

## Verifiers

Attach `--verifier` when there's a programmatic check — a command with a meaningful exit code, an HTTP probe, a file that should exist, an env var that should be set. Recipes in `references/verifier-recipes.md`. Skip it when the check is judgment-only (does the UI look right); resolving without a verifier is fine. A missing-command verifier exits nonzero and reopens, surfacing stale verifiers to the human — usually desirable.

## Notes

Resolving already encodes "the human said done." Add `--note` only for context worth preserving (which path was chosen, what was partial, verbal feedback) — don't restate "done."

## Agent-to-agent asks

ask is human-recipient by default; items without `--recipient` target the implicit human. When the consumer is another agent (a cron-driven loop, a sibling process, a service-account poll), set `--recipient <kind>:<identifier>` so it can scope its poll with `ask list --recipient <ref>`. Examples: `agent:data-prep`, `agent:reviewer-bot`, `human:alex`, `team:reviewers`. ask never interprets the tag — it's opaque; the kind prefix is convention only. Skip the flag for the common single-human case. ask is pull-based: it delivers nothing to a recipient, and `resolve`/`reopen`/`close` behave identically regardless of recipient. A party that wants to be told when an item changes subscribes a handler to it (§Callbacks).

## Callbacks: being told when an item changes

`ask subscribe <id> --on resolve,close,reopen --handler <name> [--arg key=value ...]` stores "when this item changes, run this handler"; `--on any` is all three. Use it when something other than the filing agent has to react to the change and would otherwise poll forever (a comment that should be followed up, a thread that should be told). The filing agent's own loop still polls; do not subscribe just to avoid `ask list`.

- A handler is an executable the human installed at `~/.config/ask/callbacks/<name>` on the host where the store lives. `subscribe` refuses an unknown name and lists the installed ones. Do not write handlers into that directory on your own initiative: a handler is code that runs unattended with the human's account.
- Read the exit code. `0` stored. `8` stored, but the item is already resolved, so the event you subscribed for has happened: read the item now. `6` an identical subscription exists. `2` the item is closed, or the handler or an argument was refused; nothing stored.
- `--arg` values are stored in plain text and handed to the handler as `ASK_ARG_<KEY>`. Pass identifiers (a thread id, a channel), never a secret.
- A handler runs at most once per change and is never retried, and its output is stored and shown by `ask fires`. `ask show <id>` says under each subscription what its last fires did, including `missed` when an older ask that does not fire changed the item. If the change matters, check `ask show` instead of assuming the handler ran.
- `subscribe`, `unsubscribe` and `fires` are CLI-only; there are no MCP tools for them. A resolve, close or reopen made through the MCP tools fires subscriptions all the same.

Mechanics and the handler contract: `ask help callbacks`.

## Listing and polling: an empty list may be partial

`ask list` skips an item file it cannot read, warns on stderr, and still exits 0 — so an empty list is not proof there are no items. When empty has to mean "really none" (a blocker poll before claiming work, a sweep that counts open asks), pass `--strict`: `ask list --status=open --urgency=blocker --strict`. Exit 5 then means the list is incomplete (stdout still carries the readable items); exit 0 means it is complete. Over MCP, `ask_list` takes no `strict` argument: a partial result carries `_meta["ask/skipped"]` (an array of `{id, reason}`), and a complete one has no `_meta` key.

## Idempotent no-ops exit 6

`ask resolve` on an already-resolved item, `ask close` on an already-closed one, and `ask reopen` on an item not in `resolved` succeed as no-ops with exit code 6 (plus a stderr warning; the normal stdout payload is still emitted). Scripts under `set -e` should treat 6 as success (equivalent to 0).

## Correcting an ask that's still open

An ask whose text has rotted — a relative date that no longer means anything, a path that moved, a decision that landed since — gets **corrected**, not closed. `ask update <id> --body-append "2026-08-02: still open; 'tomorrow' meant 2026-05-14"` appends a dated note to the body in one command, leaving status, timestamps and every other field alone. `--title`, `--body` (replace), `--body-file` and `--body-append-file` (`-` = stdin) are there too, and the flags mirror `act update`. A verifier that checks the wrong thing, or pins something too exactly, is fixed the same way: `--verifier '<cmd>'` replaces its command (keeping its timeout) and `--verifier-clear` removes it. Over MCP the same correction is `ask_update` (`id`, plus `title`, `body` or `body_append`, `verifier` or `verifier_clear`).

Two things not to do: don't edit `.ask/items/<id>.json` by hand (the store's one-file-per-item shape makes it look safe, and a format change breaks every habit built on it), and never resolve-and-refile an ask that still needs the human — that destroys the item's history and closes something nobody has done.

**Before closing a tracker issue, look for the open asks that name it:** `ask list --status=open --mentions=<issue-id>` (MCP: `ask_list` with `mentions`). It matches the item's `tracker_ref`, its `blocks`, or the id as a whole token in its title or body. For each hit: if your work did what the ask requests, `ask resolve <id> --note` naming the issue; if your work changed what the ask needs, correct it with `ask update`; otherwise leave it (an ask filed minutes ago as part of this work is that case).

Prefer relative-date-free wording when filing, so corrections are rarer: write `2026-08-02` rather than "tomorrow".

## Dispatching subagents (surface-via-report)

"Subagent" = any dispatched, isolated run: a worktree agent, a remote dev environment (sculptor, Codespaces, Coder), a CI job. Its `.ask/` is invisible to the human (§Where to file), so by default **subagents surface; orchestrators file.**

Instruct the dispatched subagent to *not* call `ask init` or `ask new`. Instead it ends its report with an `## Asks` section that the orchestrator (in the human's main session) parses and files:

```markdown
## Asks

- title: Set up Gmail OAuth for the import job
  urgency: blocker
  blocks: act-1234
  body: |
    Create an OAuth client at https://console.cloud.google.com/...
    with scopes [gmail.readonly]. Save credentials to .env.local as
    GMAIL_OAUTH_CLIENT_ID and GMAIL_OAUTH_CLIENT_SECRET.
  verifier: pnpm test:gmail-auth
```

Per entry, required: `title`, `body`. Optional: `urgency` (default `normal`), `verifier` (shell command), `blocks` (`act-XXXX` tracker id, omit if none). The serialization is the orchestrator's choice; the load-bearing thing is that the subagent surfaces these fields explicitly and does not call `ask new` itself.

**Dispatch-prompt template** — include a paragraph like:

> If you hit a human-action wall (an OAuth credential to set up, a service to sign into, a UI to click through, a file to place where you can't reach), **do not call `ask init` or `ask new`**. Surface it in an `## Asks` section at the end of your report — one entry per discrete action, required `title` and `body`, optional `urgency`/`verifier`/`blocks`. Give a future agent everything it needs to act on the resolution: URLs, file paths, env-var names, expected outcomes.

**Orchestrator protocol on receiving asks** — for each entry:

1. File with `ask new`, passing `--blocks <id>` for each surfaced `blocks`.
2. For blocker asks tied to a tracker issue, register the reciprocal external-dep on that issue via your tracker's mechanism (for act: `act dep add <id> --external <ask-id>`), and unclaim/park the issue so the ready-queue stops surfacing it. The blocker halts the blocked unit of work, not the whole loop.
3. On a resume checkpoint, for each ask closed since the last one, clear the reciprocal dep on its `blocks` issues to return them to the queue (for act: `act update <id> --ext-rm <ask-id>`). `ask list --status=closed --blocks=<id>` is the per-issue query.

**Harvest fallback.** `ask harvest --from <path> [--full] [--clean]` copies items from another `.ask/` into the current store (collision-checked; a re-run is a no-op that names what was already delivered; `--clean` also removes the source files of what arrived, dropped parts included). Use it when a subagent called `ask new` directly and its items must come across before its directory is pruned, or for filesystem-shared dispatch. **By default only the text of open items arrives** (`--untrusted` names that default). Dropped and named on stderr: verifier, recipient, subscriptions, fire record. Items not open are skipped and stay in the source, and `filed_by` gains an `untrusted:` prefix. Read a verifier it reports before restoring it with `ask update --verifier`. **`--full` copies everything as it is.** It is right for a same-host worktree whose agent you dispatched and trust, when those parts must survive; never for a sandbox's returned tree, because a subscription in the source then runs a handler on this host. Surface-via-report is the default; wiring harvest into a regular loop signals the dispatch prompt isn't telling subagents to surface.
