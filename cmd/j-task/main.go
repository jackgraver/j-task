// j-task is a small CLI-first, agent-friendly task tracker spanning many
// projects. This package only parses arguments and renders output; all
// data operations live in internal/service.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"j-task/internal/guide"
	"j-task/internal/service"
	"j-task/internal/store"
)

// version is stamped at build time (-X main.version=<commit>).
var version = "dev"

const usage = `j-task - tickets across all your projects (CLI + agent focused)

Usage: j-task <command> [args]

  project add|ls|rm|area   register repos, and the areas (features) their tickets group into
  new <request>       create a ticket (status: triage) from a rough request
  ls                  list tickets across projects
  find <words>        find a ticket by description (compact output)
  show <id>           show a ticket, its subtasks and PRs
  edit <id>           change title/type/priority/status/description
  status <id> <s>     shorthand to set a ticket's status
  rm <id>             permanently delete a ticket
  sub add|start|done|todo|step|note|rm|ready   manage subtasks (ids look like api-12.2)
  dep add|rm          tickets this one waits for (it's blocked until they close)
  pr add|state|rm     link PRs (and stacks) to a ticket
  guide [--short]     how agents should use j-task (read this first)

Add --json to ls/show for machine-readable output.
Data lives in $J_TASK_HOME (default ~/.j-task).
`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "j-task:", err)
		os.Exit(1)
	}
}

type app struct {
	svc *service.Service
	in  io.Reader
	out io.Writer
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(out, usage)
		return nil
	}
	if args[0] == "version" {
		fmt.Fprintln(out, version)
		return nil
	}
	if args[0] == "guide" {
		text := guide.Text()
		switch {
		case len(args) == 2 && args[1] == "--short":
			text = guide.Short()
		case len(args) > 1:
			return fmt.Errorf("guide takes only --short, got %q", args[1])
		}
		fmt.Fprintf(out, "<!-- j-task %s -->\n%s", version, text)
		return nil
	}
	root, err := store.DefaultRoot()
	if err != nil {
		return err
	}
	st, err := store.Open(root, os.Getenv("J_TASK_NO_GIT") == "")
	if err != nil {
		return err
	}
	a := &app{svc: service.New(st), in: in, out: out}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "project":
		return a.project(rest)
	case "new":
		return a.new(rest)
	case "ls", "list":
		return a.ls(rest)
	case "find":
		return a.find(rest)
	case "show":
		return a.show(rest)
	case "edit":
		return a.edit(rest)
	case "status":
		return a.status(rest)
	case "rm", "delete":
		return a.rm(rest)
	case "sub":
		return a.sub(rest)
	case "dep":
		return a.dep(rest)
	case "pr":
		return a.pr(rest)
	}
	return fmt.Errorf("unknown command %q (try: j-task help)", cmd)
}

// parse parses flags allowing them to appear after positional arguments
// (e.g. `j-task new "fix it" -p api`). It returns the positionals.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, fmt.Errorf("usage of %s:\n%s", fs.Name(), defaults(fs))
			}
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func defaults(fs *flag.FlagSet) string {
	var b strings.Builder
	fs.SetOutput(&b)
	fs.PrintDefaults()
	return b.String()
}

func (a *app) readBody(body, file string) (*string, error) {
	switch {
	case file == "-":
		b, err := io.ReadAll(a.in)
		if err != nil {
			return nil, err
		}
		s := string(b)
		return &s, nil
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		s := string(b)
		return &s, nil
	case body != "":
		return &body, nil
	}
	return nil, nil
}

// resolveProject picks the project from an explicit flag or the cwd.
func (a *app) resolveProject(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	p, err := a.svc.ProjectForDir(cwd)
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", errors.New("can't tell which project this is: pass -p <project> or run inside a registered repo (j-task project add)")
	}
	return p, nil
}
