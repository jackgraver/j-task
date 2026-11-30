package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"j-task/internal/model"
	"j-task/internal/service"
)

func (a *app) printJSON(v any) error {
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// ---- project ----

func (a *app) project(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: j-task project add <name> [path] | ls | rm <name>")
	}
	switch args[0] {
	case "add":
		if len(args) < 2 || len(args) > 3 {
			return errors.New("usage: j-task project add <name> [path]  (path defaults to cwd)")
		}
		path := "."
		if len(args) == 3 {
			path = args[2]
		}
		p, err := a.svc.AddProject(args[1], path)
		if err != nil {
			return err
		}
		fmt.Fprintf(a.out, "added project %s (%s)\n", p.Name, p.Path)
		fmt.Fprintln(a.out, "tip: to point agents in that repo at j-task, add to its CLAUDE.md/AGENTS.md:")
		fmt.Fprintln(a.out, "  Tickets live in j-task. Before working on or creating tickets, read `j-task guide`.")
		return nil
	case "ls", "list":
		ps, err := a.svc.Projects()
		if err != nil {
			return err
		}
		for _, p := range ps {
			fmt.Fprintf(a.out, "%s\t%s\n", p.Name, p.Path)
		}
		return nil
	case "rm":
		if len(args) != 2 {
			return errors.New("usage: j-task project rm <name>")
		}
		if err := a.svc.RemoveProject(args[1]); err != nil {
			return err
		}
		fmt.Fprintf(a.out, "removed project %s (its tickets are kept on disk)\n", args[1])
		return nil
	}
	return fmt.Errorf("unknown project command %q", args[0])
}

// ---- new ----

func (a *app) new(args []string) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	proj := fs.String("p", "", "project (default: inferred from cwd)")
	title := fs.String("title", "", "title (default: first line of the request)")
	typ := fs.String("type", "", "one of: feature bug improvement chore refactor research docs test (default feature)")
	prio := fs.String("priority", "", "urgent|high|medium|low (default medium)")
	body := fs.String("body", "", "description")
	bodyFile := fs.String("body-file", "", "read description from file, or - for stdin")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return errors.New(`usage: j-task new "<rough request>" [-p project] [--type bug] [--priority high]`)
	}
	project, err := a.resolveProject(*proj)
	if err != nil {
		return err
	}
	b, err := a.readBody(*body, *bodyFile)
	if err != nil {
		return err
	}
	in := service.CreateInput{
		Project: project, Request: strings.Join(pos, " "), Title: *title,
		Type: model.Type(*typ), Priority: model.Priority(*prio),
	}
	if b != nil {
		in.Body = *b
	}
	t, err := a.svc.CreateTicket(in)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "created %s: %s (triage)\n", t.ID, t.Title)
	return nil
}

// ---- ls ----

func (a *app) ls(args []string) error {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	proj := fs.String("p", "", "only this project")
	here := fs.Bool("here", false, "only the project for the current directory")
	status := fs.String("status", "", "only this status")
	typ := fs.String("type", "", "only this type")
	all := fs.Bool("all", false, "include done and cancelled")
	asJSON := fs.Bool("json", false, "JSON output")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	f := service.Filter{Project: *proj, Status: model.Status(*status), Type: model.Type(*typ), AllStates: *all}
	if *here {
		p, err := a.resolveProject(*proj)
		if err != nil {
			return err
		}
		f.Project = p
	}
	ts, err := a.svc.ListTickets(f)
	if err != nil {
		return err
	}
	if *asJSON {
		if ts == nil {
			ts = []*model.Ticket{}
		}
		return a.printJSON(ts)
	}
	if len(ts) == 0 {
		fmt.Fprintln(a.out, "no tickets")
		return nil
	}
	w := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPRIO\tSTATUS\tTYPE\tSUB\tPRS\tTITLE")
	for _, t := range ts {
		done, total := t.SubtaskProgress()
		sub := "-"
		if total > 0 {
			sub = fmt.Sprintf("%d/%d", done, total)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", t.ID, t.Priority, t.Status, t.Type, sub, len(t.PRs), t.Title)
	}
	return w.Flush()
}

// ---- find ----

// find prints one compact line per match (id, status, title) so an agent can
// resolve a loose description to an id cheaply, then `show` just that ticket.
func (a *app) find(args []string) error {
	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	proj := fs.String("p", "", "only this project")
	here := fs.Bool("here", false, "only the project for the current directory")
	all := fs.Bool("all", false, "include done and cancelled")
	limit := fs.Int("n", 5, "max results")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return errors.New("usage: j-task find <words> [-p project] [--here] [--all] [-n 5]")
	}
	f := service.Filter{Project: *proj, AllStates: *all}
	if *here {
		if f.Project, err = a.resolveProject(*proj); err != nil {
			return err
		}
	}
	ts, err := a.svc.Find(strings.Join(pos, " "), f)
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		fmt.Fprintln(a.out, "no match")
		return nil
	}
	for i, t := range ts {
		if i == *limit {
			fmt.Fprintf(a.out, "+%d more (narrow the words, or raise -n)\n", len(ts)-i)
			break
		}
		fmt.Fprintf(a.out, "%s %s %s\n", t.ID, t.Status, t.Title)
	}
	return nil
}

// ---- show ----

func (a *app) show(args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: j-task show <id> [--json]")
	}
	t, err := a.svc.GetTicket(pos[0])
	if err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(t)
	}
	fmt.Fprintf(a.out, "%s  %s\n", t.ID, t.Title)
	fmt.Fprintf(a.out, "type: %s   status: %s   priority: %s\n", t.Type, t.Status, t.Priority)
	fmt.Fprintf(a.out, "created: %s   updated: %s\n", t.Created.Local().Format("2006-01-02 15:04"), t.Updated.Local().Format("2006-01-02 15:04"))
	if t.Request != "" {
		fmt.Fprintf(a.out, "\nOriginal request:\n  %s\n", strings.ReplaceAll(t.Request, "\n", "\n  "))
	}
	if t.Body != "" {
		fmt.Fprintf(a.out, "\nDescription:\n%s\n", t.Body)
	}
	if len(t.Subtasks) > 0 {
		fmt.Fprintln(a.out, "\nSubtasks:")
		for _, s := range t.Subtasks {
			fmt.Fprintf(a.out, "  %s.%d [%s] %s\n", t.ID, s.N, s.Status, s.Title)
			if s.Notes != "" {
				fmt.Fprintf(a.out, "      note: %s\n", s.Notes)
			}
		}
	}
	if len(t.PRs) > 0 {
		fmt.Fprintln(a.out, "\nPRs:")
		for _, p := range t.PRs {
			line := fmt.Sprintf("  %s (%s)", p.URL, p.State)
			if p.Subtask != 0 {
				line += fmt.Sprintf(" for %s.%d", t.ID, p.Subtask)
			}
			if p.Base != "" {
				line += " stacked on " + p.Base
			}
			fmt.Fprintln(a.out, line)
		}
	}
	return nil
}

// ---- edit / status ----

func (a *app) edit(args []string) error {
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	title := fs.String("title", "", "new title")
	typ := fs.String("type", "", "feature|bug|improvement|chore|refactor|research|docs|test")
	prio := fs.String("priority", "", "urgent|high|medium|low")
	status := fs.String("status", "", "triage|ready|in-progress|review|done|cancelled")
	body := fs.String("body", "", "replace description")
	bodyFile := fs.String("body-file", "", "replace description from file, or - for stdin")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: j-task edit <id> [--title ..] [--type ..] [--priority ..] [--status ..] [--body ..|--body-file ..|-]")
	}
	var p service.Patch
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "title":
			p.Title = title
		case "type":
			t := model.Type(*typ)
			p.Type = &t
		case "priority":
			v := model.Priority(*prio)
			p.Priority = &v
		case "status":
			v := model.Status(*status)
			p.Status = &v
		}
	})
	if p.Body, err = a.readBody(*body, *bodyFile); err != nil {
		return err
	}
	if p == (service.Patch{}) {
		return errors.New("nothing to change")
	}
	t, err := a.svc.Patch(pos[0], p)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "updated %s\n", t.ID)
	return nil
}

func (a *app) status(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: j-task status <id> <triage|ready|in-progress|review|done|cancelled>")
	}
	s := model.Status(args[1])
	t, err := a.svc.Patch(args[0], service.Patch{Status: &s})
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s is now %s\n", t.ID, t.Status)
	return nil
}

// ---- rm ----

func (a *app) rm(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: j-task rm <id>  (permanent; consider `j-task status <id> cancelled`)")
	}
	if err := a.svc.DeleteTicket(args[0]); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "deleted %s\n", args[0])
	return nil
}

// ---- sub ----

func (a *app) sub(args []string) error {
	const usage = "usage: j-task sub add <id> <title> | start|done|todo|rm <id.n> | note <id.n> <text>"
	if len(args) < 2 {
		return errors.New(usage)
	}
	cmd, rest := args[0], args[1:]
	if cmd == "add" {
		if len(rest) < 2 {
			return errors.New(usage)
		}
		t, n, err := a.svc.AddSubtask(rest[0], strings.Join(rest[1:], " "))
		if err != nil {
			return err
		}
		fmt.Fprintf(a.out, "added %s.%d\n", t.ID, n)
		return nil
	}
	id, n, err := model.ParseSubtaskID(rest[0])
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%q is a ticket id; subtasks look like %s.1", rest[0], rest[0])
	}
	var t *model.Ticket
	switch cmd {
	case "start":
		t, err = a.svc.SetSubtaskStatus(id, n, model.SubtaskInProgress)
	case "done":
		t, err = a.svc.SetSubtaskStatus(id, n, model.SubtaskDone)
	case "todo":
		t, err = a.svc.SetSubtaskStatus(id, n, model.SubtaskTodo)
	case "rm":
		t, err = a.svc.RemoveSubtask(id, n)
	case "note":
		if len(rest) < 2 {
			return errors.New(usage)
		}
		t, err = a.svc.SetSubtaskNotes(id, n, strings.Join(rest[1:], " "))
	default:
		return errors.New(usage)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "updated %s.%d\n", t.ID, n)
	return nil
}

// ---- pr ----

func (a *app) pr(args []string) error {
	const usage = "usage: j-task pr add <id> <url> [--sub n] [--base <url>] | state <id> <url> <state> | rm <id> <url>"
	if len(args) < 3 {
		return errors.New(usage)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "add":
		fs := flag.NewFlagSet("pr add", flag.ContinueOnError)
		sub := fs.String("sub", "", "subtask number this PR implements")
		base := fs.String("base", "", "URL of the (already linked) PR this one is stacked on")
		pos, err := parse(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) != 2 {
			return errors.New(usage)
		}
		pr := model.PR{URL: pos[1], Base: *base}
		if *sub != "" {
			if pr.Subtask, err = strconv.Atoi(strings.TrimPrefix(*sub, pos[0]+".")); err != nil {
				return fmt.Errorf("invalid --sub %q", *sub)
			}
		}
		if _, err := a.svc.AddPR(pos[0], pr); err != nil {
			return err
		}
		fmt.Fprintf(a.out, "linked PR to %s\n", pos[0])
	case "state":
		if len(rest) != 3 {
			return errors.New(usage)
		}
		if _, err := a.svc.SetPRState(rest[0], rest[1], rest[2]); err != nil {
			return err
		}
		fmt.Fprintf(a.out, "PR is now %s\n", rest[2])
	case "rm":
		if len(rest) != 2 {
			return errors.New(usage)
		}
		if _, err := a.svc.RemovePR(rest[0], rest[1]); err != nil {
			return err
		}
		fmt.Fprintf(a.out, "unlinked PR from %s\n", rest[0])
	default:
		return errors.New(usage)
	}
	return nil
}
