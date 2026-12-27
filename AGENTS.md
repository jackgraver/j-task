# j-task

CLI-first, agent-friendly ticket tracker across many projects. See README.md
for architecture. Don't copy how j-task works into other projects' CLAUDE.md
files; point them at `j-task guide`.

## Keeping the agent guide current

`internal/guide/agent.md` is the single source of truth for how an agent uses
j-task (embedded in the binary). A user-visible change to a command, flag,
ticket type or status updates it in the same commit; `cmd/j-task/guide_test.go`
fails if a command, key flag, type or status isn't named in it. That checks
names only, so review the behaviour descriptions by hand.

Commands are declared in the table in `cmd/j-task/app.go`; parsing, help and the
guide's command reference come from it through
[j-cli](https://github.com/jackgraver/j-cli). Test against a temporary
`J_TASK_HOME` with `J_TASK_NO_GIT=1`, never the real `~/.j-task`.

## Build and deploy

j-task installs itself through j-cicd (`.cicd.yaml`): `j-cicd deploy j-task --plan`,
then `j-cicd guide` for how to deploy it. Work on a branch, merge to `main`, then deploy.

Commit messages: Conventional Commits (`feat:`, `fix:`, `refactor:`, `docs:`, `test:`, `chore:`).
