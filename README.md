# j-task

A small CLI-first, agent-friendly ticket tracker that spans all your projects.
Tickets (features, bugs, improvements) have a description, the harm of not doing them, who asked, an area
(the feature or module of the project they belong to), ordered
subtasks (steps; a shared step runs in parallel), dependencies on other tickets and
linked PRs (including stacked PRs). The intended flow: you file a rough request,
an agent researches and writes it up with subtasks, then other agents are told
"check ticket api-12, you are working on subtask 2". `j-task guide` is the
agent-facing manual.

## Install

    make install     # ~/.local/bin/j-task (+ `jt` symlink), Tab completion
    j-task project add api ~/Projects/api

### Tab completion

For bash, with the bash-completion package. Run this once (`make install` does
it for you, a j-cicd deploy doesn't), then open a new shell:

    j-task completion install

It completes commands, flags and their values, and ids, projects, areas and
linked PRs, for both `j-task` and `jt`. The script asks the binary, so it
doesn't need reinstalling after an update.

## Architecture

Front ends are thin; every data operation goes through one service so a web UI
can be added without touching storage or CLI code.

    cmd/j-task          CLI: arg parsing + rendering only
    internal/service    all ticket/project operations and validation
    internal/store      files on disk (+ git commits), file locking
    internal/model      plain types with json/yaml tags

Storage is `~/.j-task` (override with `$J_TASK_HOME`): `projects.yaml` and
`tickets/<project>/<id>.md` (YAML frontmatter + markdown description). It is a
git repo; each change is committed (disable with `J_TASK_NO_GIT=1`).

A web UI would be a new `cmd/j-task-web` (or `j-task serve`) that calls
`service.Service` and serves JSON/HTML; the model types already have json tags.

## Not done yet

- web UI / `serve`
- syncing PR state from `gh`
- subtask title edit, comments
- `show` accepting a subtask id
