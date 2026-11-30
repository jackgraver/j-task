package main

const guideText = `j-task guide (for agents and humans)

j-task tracks tickets (features, bugs, improvements) across all of the user's
projects in one place (~/.j-task). Run it from inside a repo and the project
is inferred (git worktrees included); otherwise pass -p <project>.

Ticket ids look like api-12; subtasks like api-12.2.

Statuses:  triage -> ready -> in-progress -> review -> done   (or cancelled)
Priority:  urgent | high | medium | low
Type:      feature | bug | improvement

WORKFLOW

1. Triage. The user creates a ticket from a rough request:
     j-task new "add x functionality.." -p api --type feature
   It starts in "triage" with the user's words saved as the original request.

2. When asked to pick up a triage ticket (e.g. "take api-12"):
     j-task show api-12 --json
   Research the codebase (and elsewhere if needed), then write the ticket up:
     j-task edit api-12 --title "Clear title" --body-file -    # description on stdin
     j-task sub add api-12 "First independently-doable step"
     j-task sub add api-12 "Second step"
     j-task status api-12 ready
   Write the description so a fresh agent with no other context can act on it:
   what and why, relevant files, approach, open questions. Make subtasks small
   and independently workable. Don't start implementing unless asked.

3. When told "check ticket api-12, you are working on subtask 2":
     j-task show api-12            # read the whole ticket for context first
     j-task sub start api-12.2
     ... do the work, open a PR ...
     j-task pr add api-12 <url> --sub 2
     j-task sub done api-12.2
   Record decisions or blockers with: j-task sub note api-12.2 "text".
   Stacked PRs: link each in order, with --base <url of the PR below it>.
   Don't edit subtasks other than your own.

4. Creating tickets on your own: if you find a bug or follow-up while working,
   file it with "j-task new" instead of silently fixing unrelated things.

COMMANDS

  j-task ls [-p project] [--here] [--status s] [--type t] [--all] [--json]
  j-task show <id> [--json]
  j-task new "<request>" [-p project] [--title t] [--type t] [--priority p]
  j-task edit <id> [--title|--type|--priority|--status|--body|--body-file ..|-]
  j-task status <id> <status>
  j-task sub add <id> <title> | start|done|todo <id.n> | note <id.n> <text>
  j-task pr add <id> <url> [--sub n] [--base url] | state <id> <url> <s> | rm <id> <url>
  j-task project add <name> [path] | ls | rm <name>

Use --json when parsing output. ls hides done/cancelled unless --all.
`
