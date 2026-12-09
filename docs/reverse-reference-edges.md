# Reverse reference edges: when something an ask points at closes

**Status:** decided 2026-12-08 after one independent review; §9 records what the review changed. One question is left open and belongs to the owner of a reader, not to ask (§8).

## Decision

1. **Nothing is ever written onto an item by a reverse walk, and ask stores no reverse-edge index.** The proposal to stamp `target closed on <date>: <reason>` on every item that references a closing target is rejected (§6).
2. **The reverse edge is walked by lookup, at the moment the target closes, and the result is shown to the closer.** ask grows one read-only filter, `ask list --mentions=<ref>` (§4.1). Whoever closes a ticket asks "which open asks name this?" and settles or corrects the ones its work changed (§4.2). The closer is the one party holding the facts.
3. **A read-time worklist is the backstop** for closes whose closer never looked: a reader that can see several stores lists open asks naming a target that settled well after they were filed, and hands the list to an agent that judges (§4.3). ask needs no code for this.

The measurement behind it: over 30 days, 41 of 995 ticket closes had an open ask naming the ticket; where that ask was more than an hour old, the closer had usually settled it already, 4 asks were settled by the close and left asking, and 2 of those 4 were still open 17 and 20 days later (§3.2).

## Terms

- **Target:** a ticket, another ask, or a page that an ask names. **Settled:** closed or resolved. **Closer:** the agent or person who closes a target.
- **Sweep:** a periodic pass in which an agent reads every open ask against what it names, closes the dead ones and corrects the rest.
- **Lean:** an ask's own stated default ("I lean A; if you don't answer by Friday I'll do A").
- **Provenance edge:** an ask naming the work item that filed it. `tracker_ref` is this edge by definition.

## 1. The gap

An ask is a snapshot written at filing time. It points outward: at the ticket that produced it, at a sibling ask, at a page, at a branch. Nothing points back. When one of those targets changes, the ask keeps asking, and the freshest fact about it sits on the target (a close reason, a resolution note) where the ask's reader does not look.

## 2. What exists today

- **ask checks no reference.** `tracker_ref` and `blocks` are stored verbatim and never interpreted (`spec.md` §1.1). `ask list --blocks=<ref>` is the one reverse lookup: an exact match on one field (§3.4). A verifier (§1.2) tests whether the requested action was done, not whether anything the ask names has changed.
- **A write-time path exists for a *declared* dependent.** A subscription (`spec.md` §14) is a reverse edge stored beside its target: "when this item is resolved, closed or reopened, run this handler". It fires on status changes only. Nothing subscribes on behalf of an item that merely mentions another.
- **Outside ask**, in the deployment measured here: an inbox page that marks some asks "may already be handled" at render time (the ticket in `tracker_ref` closed; an ask on the same `tracker_ref` answered later; two open asks sharing a `tracker_ref`; a stated lean older than 48 hours), and a weekly sweep.

## 3. Measurement

One deployment: 58 stores, 1,136 items, 37 ticket trackers. Every staleness verdict is one reader's judgment; a second reader re-derived the counts and spot-checked nine verdicts (§9). Counts only.

### 3.1 The sweep that raised the question

It read 86 open asks, **closed 14** as dead and **corrected 67 in place**.

Of the 14 closures, re-read against what was on disk beforehand:

| Would have been flagged by | of 14 |
|---|---|
| A read-time check on the item | 5: a stated lean past its deadline (3), a named sibling ask already answered (1), two open asks sharing a `tracker_ref` (1) |
| The same, if the shared-key rule also compares `blocks` | 1 more |
| A walk from a closing ticket or ask, and not the read-time check | 0 |
| Neither | 8: settled by a fact recorded in no store (2), agent-doable all along (3), other (3) |

No ticket that an ask named was the real reason for any of the 14 closures; a "names a closed ticket" rule fired on 6 of them, incidentally each time. Two of the five read-time catches needed one reader to see stores from two machines.

The closures are not where the sweep located the problem. Of its 67 corrections, at least 9 open by saying that a closed ticket or a settled sibling had changed what the ask needs (second reader's count). A settled target more often **changes** an ask than kills it.

### 3.2 Flow: what was open at the moment each target closed

This is the number that sizes a close-time mechanism. Over the previous 30 days:

| | |
|---|---|
| Ticket closes | 995 |
| ...with an ask open at that moment that names the ticket | 41 (one ask each) |
| ...where that ask had been filed more than an hour earlier | 24 pairs, 20 distinct asks |

Of those 20 asks: **10** were settled by the closer within the hour; **6** were unaffected by the close; **4** were settled by the close and left open. Sweeps caught two of the four after 1 and 4.5 days. The other two were still open 17 and 20 days later, having survived three weekly sweeps; in both, the closing ticket did not name the ask, so the closer had no way to know, and in one the ticket's close reason said in words that the requested thing had been done.

The other 17 of the 41 are the provenance pattern: a work item reaches something only a person can do, files the ask with itself as `tracker_ref`, and closes within the hour. That closure is the normal life of the edge, not news about the ask.

Asks settled in the same 30 days: 84, of which 11 had an open ask naming them or sharing their `tracker_ref`.

### 3.3 Stock: the inbox two days after a sweep

80 open asks. 57 name at least one ticket or ask id; 37 name at least one that has settled (49 pairs). Of the 37: 2 are stale because of it (the two above), 6 were changed by it and a sweep had already written that into the ask, 29 were judged unaffected. The second reader agreed on both stale verdicts and moved 2 of the 7 unaffected verdicts it checked to "changed".

15 of the 37 name a target that settled more than an hour after they were filed: 2 stale, 6 changed and corrected, 7 unaffected. The form of the edge predicts nothing: of the 49 pairs, 17 were a structured field, 29 body text, 3 both, and the two stale asks had one of each.

These are survivors of a sweep. They describe what a person is looking at on an ordinary day, not what a mechanism would have hit.

### 3.4 What sweeps closed by hand

In the recorded sweeps of the following 15 weeks: 94 closures (one sweep's 4 have no record). By settling fact: recorded in no store 28 (8 of them one event), a lean past its deadline 23, duplicate of another open ask 11, agent-doable all along 10, a named ticket had closed 8, other 7, a dead path or page 4, a related ask had settled 3. A named target accounts for 11 of 94; 22 if duplicates are counted as edges.

### 3.5 Two signals measured and not adopted here

- **Lean past its deadline** is the largest steady cause (3 of the 14, 23 of the 94). But finding a lean is reading prose: of 22 open asks that state one, a second reader counts about 13 that say in words that silence does not decide, are partly executed, or have no default left. The page in §2 shows "goes ahead unless you say otherwise" on 7 open asks, and 3 of the 7 say the opposite in their own text.
- **Shared `tracker_ref`** was right twice and incidental twice among the 14; the one pair sharing a key in the standing inbox is two distinct questions from one ticket.

Neither is a reference edge. This document specifies nothing for them.

### Limits

One deployment, two readers. The pre-sweep text of the 14 was reconstructed from dated blocks in the items because the sweep's own backup is gone. The flow counts read each ask's current text, so an id added to an ask later counts as if it had been there at the close, which inflates them slightly.

## 4. The mechanism

### 4.1 The reverse lookup: `ask list --mentions=<ref>`

A filter beside `--blocks`, composing with `--status` and the others as AND; repeatable as OR.

An item matches when `ref`, compared exactly, is its `tracker_ref` (trimmed), or an element of its `blocks`, or occurs in its title or body as a whole token (not adjoined by a letter, digit or underscore). An item never matches on its own id. Validation is that of `--blocks`: non-empty after trim, 1..1024 characters. The MCP twin is a `mentions` argument on `ask_list`.

ask still interprets nothing: it matches a string the caller supplies and never resolves it. Like every `ask list` query it sees one store, the one in the project it runs in.

### 4.2 At the close: the closer looks

Before closing a ticket, the closer runs `ask list --status=open --mentions=<ticket-id>` in that project. For each hit it does one of three things with verbs that exist:

- its work did what the ask requests: `ask resolve <id> --note` naming the ticket;
- its work changed what the ask needs: `ask update <id>` with the corrected request;
- neither: leave it. An ask the closer filed minutes ago is this case.

ask's skill carries that step as an instruction. A tracker or an orchestrator may automate it by calling the same query on close and printing the hits; that is their decision and their code. Either way the output goes to the closer and nowhere else.

On the measured flow this prints something on about 1 close in 25. For asks more than an hour old, 14 of 20 needed the closer's action (10 got it without help), and the four misses are exactly the cases the lookup would have put in front of the closer.

### 4.3 The backstop: a read-time worklist

A close-time lookup misses an ask in another project's store, a closer that did not look, and a target closed by a tool that knows nothing of ask. A reader that can see several stores covers those with one report:

- **Inputs.** Every item of every store the reader can read, in any status, and the trackers it can read. Check `schema_version` on each item (`spec.md` §1.1.1). An unreadable item or tracker is reported as unknown and never counted as nothing (§7.2).
- **Edges of an open item.** Its `tracker_ref`, each `blocks` entry, and every id-shaped token in its title and body (ask's `ask-<4 hex>`, plus the reader's tracker's id shape), minus its own id.
- **Resolution.** Ids are unique only within a store or tracker (here, 7 ask ids exist in two stores and 5 ticket ids in two trackers). Resolve an id in the item's own project first; failing that, in the one other place that holds it; if two others hold it, or none, it is unknown and flags nothing.
- **State.** The target's current state. An open or reopened target flags nothing. Settle time is the earlier of an ask's `resolved_at` and `closed_at`, or the tracker's close time.
- **Rule.** List the pair when the target settled more than an hour after the item was filed. Earlier is provenance.
- **Output, per pair.** The item (store, id, title), the target, its settle time, and its close reason or resolution note.
- **Consumer.** An agent that reads both and judges, as in §4.2. About half the pairs are real (8 of 15 in §3.3), which is a good worklist and a bad sentence to put in front of a person: this list is not shown to the person as a verdict.
- **Memory.** A pair is listed on every run until the item settles or stops naming the target. A reader that does not want to re-judge keeps its own record of pairs judged. That is the reader's upkeep, and the reason the close-time lookup is the primary path: it fires once.

### 4.4 What is written onto a stale item

Nothing by either walk. The judge writes, with `ask resolve --note`, `ask close --reason` or `ask update`, and the write carries its judgment. A correction replaces the stale sentence rather than stacking a dated block under it: the person reading the inbox in this deployment had already objected that asks grown by appended blocks were too long to read.

### 4.5 Where the edge index lives

Nowhere. Both walks derive the edges from the items on every run. The largest store measured holds 230 items; a lookup reads one store, and the worklist reads every store and tracker once per run. A stored index would be a second copy of what the bodies say, to be kept true through every `ask update`.

## 5. Trigger points

| Event | Edge | What happens | Write-time? |
|---|---|---|---|
| A ticket closes | a mention, from the ask's side only | the closer runs the lookup (§4.2); the worklist catches what it missed (§4.3) | a lookup, not a write |
| An ask settles, and other asks name it | a mention | the settler may run the same lookup; otherwise the worklist. 11 of 84 settles had such an ask | a lookup, not a write |
| An ask settles, and a ticket was waiting on it | declared, on the tracker's side: a dependency naming the ask | the dependency has to be lifted or the ticket stays hidden. A subscription placed when the dependency is declared (`spec.md` §14) is the carrier, with a handler that is the tracker's; `ask list --blocks=<ticket>` is the query from the ask's side. In this deployment an operator report finds these weekly: 17 on its first scan, about one a week since | yes: the edge is declared and means dependency. No new ask code |
| An input page the ask points at is collected | declared by convention: the page's id on a line of the ask body | the collector resolves the asks that are that page's request | yes: the edge means identity, so every match is true and the action is to resolve |
| A branch merges | none in any store | nothing | no: a branch or path in a body is pointer rot (4 of 94), and catching it means a hook in every repository |
| A page or path the ask names stops existing | none | nothing | no: a path is relative to a machine and a URL to a network. A reader in this deployment measured that check and found it wrong more often than right |

The line between the rows: **something is written at the moment of the event only when the edge was declared and means identity or dependency. A mention is looked up, and the result goes to a judge.**

## 6. Why not a note on the item

At the same one-hour rule, a note written at close and a list shown at close have the same precision, so precision is not the argument. These are:

- **Where it lands.** A note lands in the text a person reads; a list lands in front of the party that can check it. Of the 20 asks in §3.2, 6 were unaffected, and a note would have told the person otherwise on each. An inbox that says "may be handled" on live requests teaches its reader to skip the line.
- **A note is another snapshot.** If the target reopens, the note is false and nothing walks back to remove it. The mechanism would manufacture the staleness it exists to cure. A lookup is computed from current state and cannot drift.
- **The closer would write it anyway, better.** In 10 of 14 cases that mattered the closer settled the ask itself with a note that says what happened. The gap is the cases where it did not know the ask existed, and telling it closes that gap with no second, weaker sentence on the item.
- **Asks grow.** See §4.4.

## 7. Options rejected

- **Write-time note on every referencing item.** §6. *Would flip if* asks were read only by agents, for whom an extra line is cheap.
- **A stored reverse-edge index.** §4.5. *Would flip* when reading a store is slow enough to notice.
- **A new declared edge, "this ask is moot when X closes".** Filers under-declare the edge they have: in two samples of 7 asks gating a ticket, 4 and 3 had an empty `blocks`. A field nobody fills is an index with holes that reads as complete. *Would flip if* the lookup and the worklist together still leave asks stale for more than a sweep interval.
- **Read-time only, no change to ask** (this document's first draft). It leaves the two 17-and-20-day cases to a sweep that had already missed them three times, and gives an operator with no sweep nothing.
- **ask resolving targets itself** (`ask show` printing the state of the ids an item names). ask can resolve only its own store's ask ids, and settled siblings are 3 of 94. *Would flip if* two readers implement §4.3 and disagree.
- **A duplicate warning at `ask new`** when an open item shares the new one's `tracker_ref` or `blocks`. One catch among the 14, and the only shared key in the standing inbox is not a duplicate. *Would flip* on a second measured duplicate that a shared key would have caught at filing.
- **`ask list --tracker-ref`.** Subsumed by `--mentions`, which matches that field too.
- **Demoting or auto-closing on any settled named target.** Right for 2 of 37 in the standing inbox.
- **Git hooks for merges.** Per-repository machinery for the smallest class.

## 8. Open

- **What an inbox page should say on its own authority.** §3.3 and §3.5 measured two of the page's verdicts against the asks they are shown on: "its ticket has closed" is right for 1 of the 17 open asks it matches, and "the lean goes ahead" is contradicted by the ask's own text on 3 of 7. Whether the page keeps, narrows or drops them changes what a person sees in their inbox and is the page owner's call. *Author's lean:* a page shows a verdict only when the ask's own fields decide it, and leaves mentions and prose leans to the worklist.
- **A structured deadline on an ask**, so that a lean is a field and not a sentence. Not decided here; §3.5 is the evidence for whoever takes it up.

Settled in this document, all author-proposed on the measurement above: no note and no index; the `--mentions` lookup and its matching rule; the closer as the judge; the worklist rule; the per-event answers in §5.

## 9. Review

Right-sizing: a design, one independent review, this synthesis. One review and not two because the decision is small and reversible (one read-only filter, one paragraph of instruction) and every count can be re-derived from the stores. The reviewer was given the draft, the question and the raw measurements, and re-derived the numbers.

**Taken.**

- *The headline precision figure measured the wrong thing.* The draft rejected the note on "2 stale of 37" in the standing inbox. That is a stock, after a sweep, and includes targets that closed before the ask existed. The reviewer measured the flow at the moment of each close (§3.2); the stock figures stay, labelled (§3.3), and §6 now argues from where a note lands and from reopening.
- *The option the draft missed.* The draft said a closer whose work settled an ask "is the only party that knows". In both lingering cases the ticket did not name the ask, so the closer could not know. Showing the closer the asks that name its ticket is the reviewer's proposal and is now the decision (§4.1, §4.2). It also defeats the draft's reason for keeping ask out of the join: a reverse lookup matches an id and never has to resolve one.
- *The sweep's corrections were not counted.* §3.1 now says the 14 are closures only and gives the reviewer's count for the corrections.
- *Lean and shared-key were adopted unmeasured,* and shown to the person on a lower bar than the signal the draft withheld. Both are removed from the specified walk and reported as measured (§3.5).
- *Tickets waiting on a settled ask were missing.* Added as a row of §5 with the carrier that already exists.
- *"Read-time only" had no owner,* so in practice it meant doing nothing. The decision now names what ask builds and what a reader builds.
- *The worklist rule could not be implemented by two people the same way.* §4.3 now gives resolution order, the settle timestamp, the treatment of a reopened target, the output, and who remembers what was judged.
- Wording and numbers: "no ticket the ask named"; verifiers and the status-change-only rule in §2; the unrecorded sweep; the one event behind 8 of 28; the wider count of 22; "a full scan is a directory read" corrected; a terms section for an outside reader.

**Declined.**

- *A second review.* See right-sizing above.
- *Specifying lean detection, or a structured lean field, here.* It is the largest cause measured and it is not a reference edge. It is listed as open in §8 with its evidence.
- *Running an open item's verifier during a sweep* as part of this design. A verifier answers a different question (§2), and a sweep is free to run one today.
- *The duplicate warning at `ask new`.* Kept as a rejected option with its flip condition (§7): one catch in the sample is not enough to add a filing-time behavior.
- *Counting the 67 corrections independently.* The reviewer's count of at least 9 is reported as one reader's; a third pass over the same text would not change the decision.
