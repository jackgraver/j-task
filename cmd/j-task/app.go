package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	cli "github.com/jackgraver/j-cli"
	"github.com/jackgraver/j-cli/completion"
	"github.com/jackgraver/j-cli/guide"

	agentguide "j-task/internal/guide"
	"j-task/internal/model"
	"j-task/internal/service"
	"j-task/internal/store"
)

// The sections of the help, in order.
const (
	groupTickets  = "Tickets"
	groupWork     = "Subtasks, dependencies and PRs"
	groupProjects = "Projects"
	groupHelp     = "Help"
)

const intro = `j-task - tickets across all your projects (CLI + agent focused)`

const outro = `Ids look like api-12, and subtask ids like api-12.2.
Data lives in $J_TASK_HOME (default ~/.j-task).`

// invocation is what every command gets besides its own options.
type invocation struct {
	*cli.Call
	stdin io.Reader
	svc   *service.Service
}

type command = cli.Command[*invocation]

type noOpts struct{}

// ticketCommand is a command that works on the tickets. The store is only
// opened once the arguments are known to be good, so help and usage errors
// need no data directory.
func ticketCommand[O any](c command, defaults O, run func(*invocation, *O) error) *command {
	c.Complete = completeWith(c.Complete)
	return cli.NewCommand(c, defaults, func(_ context.Context, inv *invocation, o *O) error {
		root, err := store.DefaultRoot()
		if err != nil {
			return err
		}
		st, err := store.Open(root, os.Getenv("J_TASK_NO_GIT") == "")
		if err != nil {
			return err
		}
		inv.svc = service.New(st)
		return run(inv, o)
	})
}

func newApp(stdin io.Reader) (*cli.App[*invocation], error) {
	table, err := cli.NewTable("j-task", []string{groupTickets, groupWork, groupProjects, groupHelp}, commands()...)
	if err != nil {
		return nil, err
	}
	return &cli.App[*invocation]{
		Table: table, Intro: intro, Outro: outro,
		Shared: func(_ *command, call *cli.Call) (*invocation, []any) {
			return &invocation{Call: call, stdin: stdin}, nil
		},
	}, nil
}

func choices[T ~string](values []T) string { return strings.Join(service.Strings(values), "|") }

func examples(lines ...string) string {
	return "Examples:\n  " + strings.Join(lines, "\n  ")
}

func commands() []*command {
	return []*command{
		ticketCommand(command{Name: "new", Group: groupTickets, Args: "<request>...", MinArgs: 1, MaxArgs: cli.Unlimited,
			Summary: "create a ticket (status: triage) from a rough request",
			Details: examples(
				`j-task new "login redirect loops on expired session"   # inside a registered repo`,
				`j-task new "login redirect loops on expired session" -p api --type bug`,
				`j-task new "export invoices as CSV" -p api --source user --body "Finance needs it monthly."`,
			)}, newOpts{}, cmdNew),
		ticketCommand(command{Name: "next", Group: groupTickets, Args: "[words]...", MaxArgs: cli.Unlimited,
			Summary: "what to work on next, and why",
			Details: examples(
				`j-task next -p api`,
				`j-task next login -n 10`,
			)}, nextOpts{Limit: 5}, cmdNext),
		ticketCommand(command{Name: "hold", Group: groupTickets, Args: "<id> [age]", MinArgs: 1, MaxArgs: 2, Complete: inOrder(openTicket, freeText),
			Summary: "keep a ticket out of next for a while (12h, 5d, 3w; 2w if not given)"}, noOpts{}, cmdHold),
		ticketCommand(command{Name: "unhold", Group: groupTickets, Args: "<id>", MinArgs: 1, MaxArgs: 1, Complete: heldTicket,
			Summary: "end a hold early"}, noOpts{}, cmdUnhold),
		ticketCommand(command{Name: "ls", Aliases: []string{"list"}, Group: groupTickets, Args: "[words]...", MaxArgs: cli.Unlimited,
			Summary: "list tickets across projects, filtered, sorted and grouped",
			Details: examples(
				`j-task ls --here --status ready,in-progress`,
				`j-task ls login -p api --type bug --all   # open and closed bugs mentioning login`,
				`j-task ls --status '!triage' --group project -n 5`,
				`j-task ls --status someday   # parked tickets, hidden otherwise`,
			)}, lsOpts{}, cmdLs),
		ticketCommand(command{Name: "find", Group: groupTickets, Args: "<words>...", MinArgs: 1, MaxArgs: cli.Unlimited,
			Summary: "find a ticket by description (compact output)"}, findOpts{Limit: 5}, cmdFind),
		ticketCommand(command{Name: "show", Group: groupTickets, Args: "<id>", MinArgs: 1, MaxArgs: 1, Complete: anyTicket,
			Summary: "show a ticket, its subtasks and PRs"}, jsonFlag{}, cmdShow),
		ticketCommand(command{Name: "edit", Group: groupTickets, Args: "<id>", MinArgs: 1, MaxArgs: 1, Complete: openTicket,
			Summary: "change only the fields whose flags are given",
			Details: examples(
				`j-task edit api-12 --title "Fix login redirect loop" --harm major`,
				`j-task edit api-12 --body-file notes.md`,
			)}, editOpts{}, cmdEdit),
		ticketCommand(command{Name: "status", Group: groupTickets, Args: "<id> <status>", MinArgs: 2, MaxArgs: 2, Complete: inOrder(openTicket, oneOf(model.Statuses)),
			Summary: "set a ticket's status: " + choices(model.Statuses)}, noOpts{}, cmdStatus),
		ticketCommand(command{Name: "rm", Aliases: []string{"delete"}, Group: groupTickets, Args: "<id>", MinArgs: 1, MaxArgs: 1, Complete: anyTicket,
			Summary: "permanently delete a ticket (consider: status <id> cancelled)"}, noOpts{}, cmdRm),

		cli.NewGroup(command{Name: "sub", Group: groupWork, Summary: "manage subtasks"},
			ticketCommand(command{Name: "add", Args: "<id> <title>...", MinArgs: 2, MaxArgs: cli.Unlimited, Complete: inOrder(openTicket, freeText),
				Summary: "add a subtask",
				Details: examples(
					`j-task sub add api-12 "Reproduce the loop in a test"`,
					`j-task sub add api-12 "Update the docs" --step 2   # alongside whatever else is in step 2`,
				)}, subAddOpts{}, cmdSubAdd),
			ticketCommand(command{Name: "start", Args: "<id.n>", MinArgs: 1, MaxArgs: 1, Complete: subtask(model.SubtaskTodo),
				Summary: "mark a subtask in progress"}, forceFlag{}, cmdSubStart),
			ticketCommand(command{Name: "done", Args: "<id.n>", MinArgs: 1, MaxArgs: 1, Complete: subtask(model.SubtaskTodo, model.SubtaskInProgress),
				Summary: "mark a subtask done"}, forceFlag{}, cmdSubDone),
			ticketCommand(command{Name: "todo", Args: "<id.n>", MinArgs: 1, MaxArgs: 1, Complete: subtask(model.SubtaskInProgress, model.SubtaskDone),
				Summary: "put a subtask back to todo"}, noOpts{}, cmdSubTodo),
			ticketCommand(command{Name: "step", Args: "<id.n> <step>", MinArgs: 2, MaxArgs: 2, Complete: inOrder(subtask(model.SubtaskStatuses...), freeText),
				Summary: "move a subtask to another step"}, noOpts{}, cmdSubStep),
			ticketCommand(command{Name: "note", Args: "<id.n> <text>...", MinArgs: 2, MaxArgs: cli.Unlimited, TextAfter: 1, Complete: subtask(model.SubtaskStatuses...),
				Summary: "set a subtask's note; everything after the id is text"}, noOpts{}, cmdSubNote),
			ticketCommand(command{Name: "rm", Args: "<id.n>", MinArgs: 1, MaxArgs: 1, Complete: subtask(model.SubtaskStatuses...),
				Summary: "delete a subtask"}, noOpts{}, cmdSubRm),
			ticketCommand(command{Name: "ready", Args: "<id>", MinArgs: 1, MaxArgs: 1, Complete: openTicket,
				Summary: "list the subtasks that can start now"}, noOpts{}, cmdSubReady),
		),
		cli.NewGroup(command{Name: "dep", Group: groupWork, Summary: "tickets this one waits for"},
			ticketCommand(command{Name: "add", Args: "<id> <dep-id>...", MinArgs: 2, MaxArgs: cli.Unlimited, Complete: inOrder(openTicket, newDependency),
				Summary: "make a ticket wait until others close",
				Details: examples(
					`j-task dep add api-12 api-9 web-3   # api-12 waits for both`,
				)}, noOpts{}, cmdDepAdd),
			ticketCommand(command{Name: "rm", Args: "<id> <dep-id>", MinArgs: 2, MaxArgs: 2, Complete: inOrder(openTicket, dependency),
				Summary: "stop waiting for a ticket"}, noOpts{}, cmdDepRm),
		),
		cli.NewGroup(command{Name: "pr", Group: groupWork, Summary: "link PRs (and stacks) to a ticket"},
			ticketCommand(command{Name: "add", Args: "<id> <url>", MinArgs: 2, MaxArgs: 2, Complete: inOrder(openTicket, freeText),
				Summary: "link a PR",
				Details: examples(
					`j-task pr add api-12 https://github.com/acme/api/pull/41 --sub 2`,
					`j-task pr add api-12 https://github.com/acme/api/pull/42 --base https://github.com/acme/api/pull/41`,
				)}, prAddOpts{}, cmdPRAdd),
			ticketCommand(command{Name: "state", Args: "<id> <url> <state>", MinArgs: 3, MaxArgs: 3, Complete: inOrder(openTicket, linkedPRs, oneOf(model.LinkedPRStates)),
				Summary: "set a linked PR's state: " + choices(model.LinkedPRStates)}, noOpts{}, cmdPRState),
			ticketCommand(command{Name: "rm", Args: "<id> <url>", MinArgs: 2, MaxArgs: 2, Complete: inOrder(openTicket, linkedPRs),
				Summary: "unlink a PR"}, noOpts{}, cmdPRRm),
		),

		cli.NewGroup(command{Name: "project", Group: groupProjects, Summary: "register repos and their areas"},
			ticketCommand(command{Name: "add", Args: "<name> [path]", MinArgs: 1, MaxArgs: 2,
				Summary: "register a repo (path defaults to the current directory)"}, noOpts{}, cmdProjectAdd),
			ticketCommand(command{Name: "ls", Aliases: []string{"list"},
				Summary: "list projects"}, noOpts{}, cmdProjectLs),
			ticketCommand(command{Name: "rm", Args: "<name>", MinArgs: 1, MaxArgs: 1, Complete: projectNames,
				Summary: "unregister a project (its tickets stay on disk)"}, noOpts{}, cmdProjectRm),
			cli.NewGroup(command{Name: "area", Aliases: []string{"areas"}, Summary: "the areas (features) a project's tickets group into"},
				ticketCommand(command{Name: "add", Args: "<area>...", MinArgs: 1, MaxArgs: cli.Unlimited,
					Summary: "register areas"}, projectFlag{}, cmdAreaAdd),
				ticketCommand(command{Name: "ls", Aliases: []string{"list"},
					Summary: "list areas with their open-ticket counts"}, areaLsOpts{}, cmdAreaLs),
				ticketCommand(command{Name: "rm", Args: "<area>", MinArgs: 1, MaxArgs: 1, Complete: registeredAreas,
					Summary: "remove an area"}, areaRmOpts{}, cmdAreaRm),
			),
		),

		guide.Command(command{Group: groupHelp, Summary: "how agents should use j-task (read this first)"},
			guide.Doc{Text: agentguide.Text(), Version: version}),
		completion.Command(command{Group: groupHelp}, "j-task", "jt"),
		cli.NewCommand(command{Name: "version", Group: groupHelp, Summary: "print the commit this binary was built from"},
			noOpts{}, cmdVersion),
	}
}

// resolveProject picks the project from an explicit flag or the cwd.
func (inv *invocation) resolveProject(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	p, err := inv.svc.ProjectForDir(cwd)
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", errors.New("can't tell which project this is: pass -p <project> or run inside a registered repo (j-task project add)")
	}
	return p, nil
}
