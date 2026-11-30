# j-task guide for AI agents

j-task tracks tickets across all of the user's projects in one place
(`~/.j-task`). A ticket has a type, status, priority, a description, subtasks
and linked PRs. This guide is compiled into the binary you are running, so it
matches this version. Prefer asking the tool over trusting remembered details:
`j-task <command> -h`, `j-task ls`, `j-task show <id>`.

## Short version

`j-task guide --short` prints just this section; the rest is by topic.

- Ids: tickets are `api-12`, subtasks `api-12.2`. Run `j-task` inside a repo
  and the project is inferred (git worktrees included); otherwise pass `-p <project>`.
- See work: `j-task ls` (all projects; `--here`, `-p`, `--status`, `--type`,
  `--all`), `j-task show <id>` (add `--json` to parse).
- Told about a ticket by description ("the j-task item for fixing x") instead of
  an id: `j-task find <words>` (all words must match title, request or
  description; open tickets only, `--all` for closed). One compact line per
  match. Take a single clear match and `show` it; if several are plausible,
  list them and ask which. Never guess, and never `ls` everything for this.
- Told "take api-12" (a `triage` ticket): research, then write it up. See
  "Writing up a ticket".
- Told "check api-12, you are working on subtask 2": read the whole ticket,
  `j-task sub start api-12.2`, do only that subtask, link the PR, `j-task sub done api-12.2`.
  See "Working a subtask".
- Found a bug or follow-up while working: file it with `j-task new`, don't
  silently fix unrelated things.
- Delete only when the user asks: `j-task rm <id>` (permanent) or `j-task sub rm <id.n>`.
  To drop work that is no longer wanted, prefer `j-task status <id> cancelled`.
- Never edit files under `~/.j-task` by hand; use the CLI.

## Model

- Types (strict, pick the closest): `feature` new capability; `bug` something
  broken; `improvement` make an existing thing better (perf, UX); `chore`
  maintenance with no user-visible change (deps, CI, tooling); `refactor`
  restructure with no behaviour change; `research` an investigation whose
  output is a written answer, not code; `docs` documentation only; `test`
  add or fix tests only.
- Statuses: `triage` (raw request) -> `ready` (described, has subtasks) ->
  `in-progress` -> `review` (PR open) -> `done`, or `cancelled`.
- Priority: `urgent`, `high`, `medium`, `low`.
- Subtask statuses: `todo`, `in-progress`, `done`. Starting a subtask moves a
  `triage`/`ready` ticket to `in-progress`.
- A ticket keeps the user's original words (`request`) separately from the
  description (`body`) you write. Never overwrite the request.

## Writing up a ticket

For a `triage` ticket you were asked to pick up:

1. `j-task show api-12 --json` and read the request.
2. Research the codebase (and elsewhere if needed). Don't implement.
3. Write it up so a fresh agent with no other context can act on it:

       j-task edit api-12 --title "Clear title" --type bug --priority high --body-file - <<'EOF'
       What and why. Relevant files. Approach. Open questions.
       EOF
       j-task sub add api-12 "First independently-doable step"
       j-task sub add api-12 "Second step"
       j-task status api-12 ready

4. Subtasks should be small, independently workable, and ordered. Fix the
   type if the request was mislabelled.
5. For a `research` ticket the deliverable is the description itself: put the
   findings and a recommendation in the body, then set it `done`. It normally
   has no PR.

## Working a subtask

    j-task show api-12                      # whole ticket first, for context
    j-task sub start api-12.2
    ... do the work, open a PR ...
    j-task pr add api-12 <url> --sub 2
    j-task sub done api-12.2

- Only touch your own subtask. Record decisions or blockers with
  `j-task sub note api-12.2 "text"`.
- Stacked PRs: link them in order, each with `--base <url of the PR below it>`
  (the base must already be linked). `j-task pr state api-12 <url> merged`
  updates a PR's state; `j-task pr rm api-12 <url>` unlinks one.
- When the last subtask is done and the PRs are open, `j-task status api-12 review`;
  when merged, `j-task status api-12 done`.

## Creating tickets

    j-task new "rough description of the thing" -p api --type bug --priority high

The ticket starts as `triage`. The title defaults to the first line of the
request. Use `--title` for a better one.

## Projects

    j-task project add api ~/Projects/api   # register a repo so cwd inference works
    j-task project ls
    j-task project rm api                   # unregisters; tickets stay on disk

## Commands

- `find`: locate a ticket by words (`-p`, `--here`, `--all`, `-n`).
- `ls`, `show`, `new`, `edit`, `status`, `rm`: tickets (see above; `--json` on `ls`/`show`).
- `sub add|start|done|todo|note|rm`: subtasks.
- `pr add|state|rm`: pull requests and stacks.
- `project add|ls|rm`: registered repos.
- `version`: the commit this binary was built from.
- `guide`: this guide (`--short` for the summary).
