# AGENTS.md — working on ask

Conventions for anyone (agent or human) working **on the `ask` codebase itself** — how to
develop, test, and reason about changes here. This is build-side; it is *not* how to *use*
`ask` as an agent-to-human inbox (that lives in the `ask` skill, which ships with the
plugin; run `ask help`). Written for a contributor with no prior context.

`ask` is a single Go binary providing CLI + MCP for an agent-to-human request inbox:
agents file requests for actions only a human can take, the human resolves them, a verifier
confirms, the loop closes. Per-item JSON lives under `.ask/`. The design is converged;
implementation is plan-driven.

## Where things live (doc boundaries)

Content drifts into the wrong surface without explicit boundaries. Place content by these
rules, and move it when you find it misfiled:

- **The `ask` skill (`skills/ask/SKILL.md`)** — how to *use* ask: the file → resolve →
  verify → close loop, when to file vs. ask in chat, urgency/verifier discipline. Not
  anything *above* ask (worker dispatch, orchestration checkpoints) — that belongs to
  whatever drives ask, not to ask.
- **This file (`AGENTS.md`)** — build-side code-facts and conventions: how to develop and
  test ask. Not *operating policy* (push cadence, branch/merge workflow, isolation) — that
  depends on the agent setup and lives with the operator's workflow, not a contributor guide.
- **`README.md`** — what ask is and how to install it, for a new adopter.
- **`docs/spec.md`** — the authoritative implementation contract: field types, error shapes,
  exit codes, JSON shapes. Read it when implementing anything that touches the wire format.
- **`docs/callbacks.md`** — how to write a callback handler, for the person installing one.
  The contract it rests on is spec §14; `ask help callbacks` is the in-binary summary. A
  change to what a handler is run with touches all three.

## Project specifics

- **`bin/ask` is a tracked launcher script**, not a build artifact — it picks the right
  per-arch binary (`bin/ask-<os>-<arch>`, also tracked) at runtime. Don't run
  `go build -o bin/ask ./cmd/ask`; that clobbers the launcher with a single-platform binary.
  For local development, build to a different path, e.g. `go build -o /tmp/ask ./cmd/ask`.
  The tracked `bin/` contents are produced by the release pipeline (CI cross-compiles,
  stamps, and commits them at release time via `stage-binaries`) — see Releasing below.
- **MCP is implemented in-tree** (no external library), following the in-binary server
  pattern — the MCP tools mirror the CLI's lifecycle verbs (`ask_new`, `ask_list`, …).
  The rule for a new verb: it gets an MCP twin when it is something an agent does to an
  existing item in the middle of its own loop (file, read, correct, transition); verbs
  that set up or administer a store or its callbacks (`init`, `harvest`, `subscribe`,
  `unsubscribe`, `fires`) stay CLI-only. `ask_update` is the
  worked case: agents drive ask through MCP more than the shell, and without the twin the
  only way to correct a rotted ask from there was hand-editing `.ask/items/<id>.json` —
  the failure `ask update` was built to remove. The counter-pressure is a small tool
  surface: a new verb has to pass that test, it does not get a twin automatically.
- **A handler is the only thing ask executes, and the tests for it run a real binary.** A
  fire re-executes the running binary as a detached runner, which under `go test` would be
  the test binary, so the firing tests (`internal/cli/fire_boundary_test.go`) build ask
  from the current source once and drive it as a subprocess with `HOME` pointed at a temp
  directory. Anything `ask show` or `ask fires` prints as text from a subs file or a fire
  record goes through `oneLine` / `cleanText` first: those are files on disk, and
  `ask harvest --full` can bring them in from another store.
- **This repo dogfoods ask on its own backlog.** Mid-flight discoveries about ask itself are
  common; file them and keep working — that's the dogfood signal.
- **The skill tree is plain files at `skills/ask/`**, shipped with the plugin and
  auto-discovered by the host (`/plugin install ask@ask`); a source install (`install.sh`)
  copies it from the checkout. It is not embedded in the binary. There is exactly one
  canonical skill tree; do not add a second copy.

## Pre-commit gate

Before you commit, run — and keep green — the same checks the close gate enforces:

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

`scripts/smoke-external-dep.sh` is the cross-tool end-to-end smoke (the surface-via-report
protocol with the sibling `act` tool); run it after rebuilding either tool to confirm the
handshake still holds.

## Releasing

The release model is **commit-to-main**: both Claude (`/plugin install`) and Codex install
the plugin from the repo's default branch — neither consults git tags, and the `version`
field in the manifests drives update-detection. A release is therefore a commit to `main`,
produced by CI.

Cut one by dispatching `.github/workflows/release.yml` (`workflow_dispatch`) with the target
`version`. On a macOS runner the shared `plugin-release-kit` reusable workflow (pinned to an
immutable commit SHA) bumps the version across the manifests, cross-compiles + stamps +
ad-hoc-signs the per-arch binaries into the tracked `bin/` via `stage-binaries`, runs
`verify-release` as a hard gate, and commits the result to `main`. No tags, no GitHub
Releases, no tarballs, nothing built locally. The version's single source of truth is
`metadata.version` in `skills/ask/SKILL.md`, kept in lockstep across the manifests.
