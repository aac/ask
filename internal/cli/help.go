package cli

import (
	"fmt"
	"os"
)

const topLevelHelp = `ask — agent-to-human request inbox

Usage: ask <command> [flags]

Commands:
  init           Initialize .ask/ in this project.
  new            File a new request.
  list           List items in this project.
  show           Show one item's full detail.
  update         Correct an item's title, body, or verifier (no state change).
  subscribe      Run a handler when an item is resolved, closed or reopened.
  unsubscribe    Remove one of an item's subscriptions.
  fires          Show what the handlers of an item's subscriptions did.
  resolve        Mark an item resolved (typically called by an agent).
  reopen         Reopen a resolved item (verifier failed).
  close          Close an item (final, or cancel/dismiss from open).
  harvest        Copy open items' text from a worktree's .ask/ into this
                 store (for orchestrators surfacing worktree-filed asks);
                 --full copies everything.
  mcp            Start MCP server on stdio.
  help [topic]   Show this help, or a topic: workflow, verifier, mcp, schema,
                 callbacks.
  version        Print binary version.

First time? See README.md for setup. The ask skill ships with the plugin
(/plugin install ask@ask); a source install copies it from the checkout.

For the agent-facing rules and discipline, see the ask skill at
~/.claude/skills/ask/SKILL.md.
`

func runHelp(args []string) int {
	if len(args) == 0 {
		fmt.Print(topLevelHelp)
		return 0
	}
	if len(args) > 1 {
		printUnexpectedArg("help", args[1], "")
		return 2
	}
	topic := args[0]
	body, ok := helpTopics[topic]
	if !ok {
		fmt.Fprintf(os.Stderr, "ask: unknown help topic %q. Known: workflow, verifier, mcp, schema, callbacks.\n", topic)
		return 2
	}
	fmt.Println(body)
	return 0
}
