# j-task guide for AI agents

j-task tracks tickets across all of the user's projects in one place
(`~/.j-task`). A ticket has a type, status, harm, a description, subtasks
and linked PRs. This guide is compiled into the binary you are running, so it
matches this version. Prefer asking the tool over trusting remembered details:
`j-task <command> -h`, `j-task ls`, `j-task show <id>`.

## Short version

`j-task guide --short` prints just this section; the rest is by topic.

- Ids: tickets are `api-12`, subtasks `api-12.2`. Run `j-task` inside a repo
  and the project is inferred (git worktrees included); otherwise pass `-p <project>`.
  There, a bare number is that project's ticket: `j-task show 12`, `j-task sub start 12.2`.
  Check the full id in the output. `rm` and `sub rm` need the full id, and so
  does everything run outside a registered repo.
- See work: `j-task ls` (open tickets in all projects, minus parked `someday` ones; `--here`, `-p`,
  `--status`, `--type`, `--all`), `j-task show <id>` (add `--json` to parse).
  `ls` filters, sorts, groups and limits by itself, so don't pipe it through
  `grep`, `sort` or `head`. See "Listing tickets".
- Asked what to do next: `j-task next` (`-p`, `--here`, `-n`) lists what can
  start now, first things first, and why. See "What to do next".
- Told about a ticket by description ("the j-task item for fixing x") instead of
  an id: `j-task find <words>` (all words must match title, request or
  description; open tickets, `someday` included, `--all` for closed). One compact line per
  match. Take a single clear match and `show` it; if several are plausible,
  list them and ask which. Never guess, and never `ls` everything for this.
- Told "take api-12" (a `triage` ticket): research, then write it up. See
  "Writing up a ticket".
- Told "check api-12, you are working on subtask 2": read the whole ticket,
  `j-task sub start api-12.2`, do only that subtask, link the PR, `j-task sub done api-12.2`.
  See "Working a subtask".
- Order: subtasks complete in numbered steps (a shared step = parallel), and
  a ticket can depend on other tickets (`j-task dep add`). `j-task sub ready <id>`
  lists what can start now. See "Order and dependencies".
- Areas: a ticket belongs to one area (feature/module) of its project, or
  `general`. `j-task project area ls` lists them; set `--area` on `new`/`edit`.
  See "Areas".
- Found a bug or follow-up while working: file it with `j-task new --harm <h>
  --source agent`, don't silently fix unrelated things. When the user asked for
  the ticket, it is `--source user`. See "Creating tickets".
- Delete only when the user asks: `j-task rm <id>` (permanent) or `j-task sub rm <id.n>`.
  To drop work that is no longer wanted, prefer `j-task status <id> cancelled`.
- Never edit files under `~/.j-task` by hand; use the CLI.

## Model

- Types (strict, pick the closest): `feature` new capability; `bug` something
  broken; `improvement` make an existing thing better (perf, UX); `chore`
  maintenance with no user-visible change (deps, CI, tooling); `refactor`
  restructure with no behaviour change; `research` an investigation whose
  output is a written answer, not code; `docs` documentation only; `test`
  add or fix tests only; `agent-issue` something that slowed an agent down or
  had to be worked around during a task (flaky test, broken script, stale doc,
  awkward or missing API, poor developer experience). File it under the project
  that caused it, saying what happened, how to reproduce it, what it cost and
  any workaround used.
- Statuses: `triage` (raw request) -> `ready` (described, has subtasks) ->
  `in-progress` -> `review` (PR open) -> `done`, or `cancelled`.
- `someday` parks a ticket the user will probably never get to, so it stays
  out of `ls`. It is still open: it blocks tickets that depend on it. Park a
  ticket only when the user asks; a small or unimportant one is just `low`.
  Don't suggest parked tickets as next work. To bring one back, set it to
  `triage`, or `ready` if it is already written up.
- Harm: what happens if this is never done? Judge the effect, not how much you
  would like it fixed, and say in the description what goes wrong.
  `critical` production is broken or losing data now; `major` data loss, a
  security hole, or blocked work with no workaround; `minor` something is wrong
  and shows in normal use; `none` nothing gets worse, which is most features,
  refactors and clean-ups. When unsure between two, take the lower one.
- Source: who wanted it, not who typed it. `user` when they asked for it,
  `agent` when you came across it while doing something else. Tickets from
  before this was recorded have none.
- Subtask statuses: `todo`, `in-progress`, `done`. Starting a subtask moves a
  `triage`/`ready`/`someday` ticket to `in-progress`.
- Subtasks have a `step` (completion order). A step opens once every subtask
  in earlier steps is `done`; subtasks sharing a step can run in parallel.
- A ticket's `depends_on` lists tickets (any project) that must be `done` or
  `cancelled` first. Until then the ticket is blocked: derived, not a status,
  and it lifts by itself.
- A ticket has one `area`: the feature or module of its project it belongs to
  (gym, diet, ...), from the project's registered areas. None means `general`.
- A ticket keeps the user's original words (`request`) separately from the
  description (`body`) you write. Never overwrite the request.

## Writing up a ticket

For a `triage` ticket you were asked to pick up:

1. `j-task show api-12 --json` and read the request.
2. Research the codebase (and elsewhere if needed). Don't implement.
3. Write it up so a fresh agent with no other context can act on it:

       j-task edit api-12 --title "Clear title" --type bug --harm major --area auth --body-file - <<'EOF'
       What and why. Relevant files. Approach. Open questions.
       EOF
       j-task sub add api-12 "First independently-doable step"
       j-task sub add api-12 "Second step"
       j-task status api-12 ready

4. Subtasks should be small and independently workable. They run one after
   another by default; give subtasks that can run in parallel the same step
   (`--step n`, see "Order and dependencies"). If another ticket must land
   first, `j-task dep add api-12 <that id>`. Fix the type if the request was
   mislabelled. Set the area from `j-task project area ls`; use `general`
   when none fits, and ask the user before adding a new area.
5. For a `research` ticket the deliverable is the description itself: put the
   findings and a recommendation in the body, then set it `done`. It normally
   has no PR.

## Working a subtask

    j-task show api-12                      # whole ticket first, for context
    j-task sub start api-12.2
    ... do the work, open a PR ...
    j-task pr add api-12 <url> --sub 2
    j-task sub done api-12.2

- `sub start` and `sub done` refuse while the ticket is blocked or an earlier
  step isn't done, and say what it waits for. Don't jump ahead: tell the user.
  Use `--force` only when the user says to.
- Only touch your own subtask. Record decisions or blockers with
  `j-task sub note api-12.2 "text"` (it replaces the previous note).
- Stacked PRs: link them in order, each with `--base <url of the PR below it>`
  (the base must already be linked). `j-task pr state api-12 <url> merged`
  updates a PR's state (`open`, `merged` or `closed`); `j-task pr rm api-12 <url>` unlinks one.
- When the last subtask is done and the PRs are open, `j-task status api-12 review`;
  when merged, `j-task status api-12 done`.

## Creating tickets

    j-task new "rough description of the thing" -p api --type bug --harm minor --source agent

The ticket starts as `triage`. The title defaults to the first line of the
request; use `--title` for a better one. Always give `--harm` and `--source`
(see "Model"): together they decide where the ticket lands in `next`. Left out,
harm is `none` and source is `agent` (`user` when typed in a terminal). Add
`--area <a>` when the area is obvious; otherwise it is `general` until the
write-up sets it.

## What to do next

    j-task next -p api                      # the top 5 (-n), with the reason for each
    j-task hold api-12                      # not now: out of next for 2 weeks
    j-task hold api-12 5d                   # ...or this long (h, d or w)
    j-task unhold api-12

- The order is computed; nobody sets it. First match wins: `critical` harm;
  `major` harm; `review` or `in-progress` and updated in the last 7 days; the
  user asked for it; `minor` harm; the rest. Ties go to tickets that unblock
  the most others, then the furthest along, then the last updated.
- Blocked, held and `someday` tickets are left out; the last line counts the
  first two. `--json` gives `tickets` (each a `reason` and a `ticket`), `held`
  and `blocked`.
- Never change harm or source to move a ticket. Hold a ticket only when the user
  asks, and don't suggest held ones. A hold ends by itself, or when the ticket
  is started, parked or closed. To wait for another ticket, use `j-task dep add`.
- Changing only harm, source or a hold doesn't count as an update.

## Projects

    j-task project add api ~/Projects/api   # register a repo so cwd inference works
    j-task project ls
    j-task project rm api                   # unregisters; tickets stay on disk

## Listing tickets

    j-task ls --status review,in-progress --type bug    # any of these statuses, and a bug
    j-task ls --status '!triage'                        # everything open but triage
    j-task ls gym picker --harm critical,major          # words, as in find
    j-task ls --sort updated -n 10                      # the 10 last touched
    j-task ls --group status -n 5                       # a section per status, 5 in each
    j-task ls --status someday                          # parked tickets
    j-task ls --pr merged                               # PRs all landed: probably done
    j-task ls --stale 30d                               # untouched for 30 days

- `-p`, `--status`, `--type`, `--harm`, `--source`, `--area` and `--pr` take a
  comma-separated list; `!` excludes a value (quote it, the shell reads `!`).
  Different filters must all match. An unknown value is an error, so
  "no tickets" really means none.
- `someday`, `done` and `cancelled` tickets are hidden unless `--all` is given
  or `--status` names them. Excluding another status (`'!triage'`) doesn't
  bring them back.
- `--pr` sums up the linked PRs: `none`; `open`, at least one is; `merged`,
  none open and at least one merged; `closed`, all closed unmerged. It uses the
  states recorded with `j-task pr state`, not GitHub's.
- `--since 7d` keeps tickets updated within that long, `--stale 7d` the ones
  that weren't (`h`, `d` or `w`). The UPDATED column is the time since.
- `--ready` hides blocked tickets and `--blocked` shows only those.
- `--sort` is `next` (default: the order of `j-task next`, then blocked and
  held tickets, parked ones and closed ones), `updated` or `created`
  (newest first), `status` (closest to finished first) or `id`; `-r` reverses.
- `--group` is `status`, `harm`, `type`, `area` or `project`, for text
  output only. Each heading has the full count, and `-n` applies per section.

## Areas

An area groups a project's tickets by feature or module. Each project
registers its own areas; `general` is built in and is what a ticket without
one shows. Area commands take the project from the cwd, or `-p`.

    j-task project area ls                  # areas with open-ticket counts (--json)
    j-task project area add gym diet        # register areas (lowercase, hyphens)
    j-task project area rm gym              # refused while tickets use it
    j-task project area rm gym --force      # ...or move those tickets to general
    j-task edit api-12 --area gym           # --area general clears it
    j-task ls --area gym                    # --area general: tickets with none

- `new`/`edit` refuse an area the project hasn't registered and list the known
  ones. Reuse an existing area; don't register near-duplicates.
- `ls` has an AREA column, `show` prints the area, `find` matches area words,
  and `--json` reports `general` for tickets with none.

## Order and dependencies

    j-task sub add api-12 "Schema migration"            # step 1
    j-task sub add api-12 "API endpoint"                # step 2
    j-task sub add api-12 "CLI command" --step 2        # also step 2: parallel
    j-task sub add api-12 "Docs"                        # step 3
    j-task sub step api-12.4 2                          # move a subtask to another step
    j-task sub ready api-12                             # what can start now
    j-task dep add api-12 web-3                         # api-12 waits for web-3
    j-task dep rm api-12 web-3
    j-task ls --ready                                   # hide blocked tickets

- `sub add` without `--step` adds a new last step. A step past the last one
  becomes the new last step; steps renumber to stay 1..k when one empties.
- `sub ready` prints one line per subtask that can start now; several lines
  mean they can be handed to agents in parallel. A blocked ticket prints what
  blocks it instead.
- `show` groups subtasks by step and marks the ready ones; `ls` shows
  `(blocked)` after the status. In `--json`, `blocked_by` and each subtask's
  `ready` are derived.
- `dep add` refuses unknown tickets and cycles. Deleting a ticket drops it
  from others' `depends_on`.

## Running commands

- `j-task <command> -h` prints a command's usage and flags, at any level
  (`j-task project area -h`). `j-task guide --json` prints every command and
  flag as JSON, and the full `j-task guide` ends with the same list as text.
- Exit status: 0 success; 1 the command failed; 2 the command line was wrong,
  and nothing was changed. The error says what to run next.
- Extra arguments and unknown flags are errors, not ignored.
- Text that contains something like a flag goes after `--`, with j-task's own
  flags before it: `j-task new -p api -- fix the --force flag`. `sub note`
  doesn't need that: everything after the subtask id is the note.
- `j-task version` (or `--version`) prints the commit this binary was built from.
