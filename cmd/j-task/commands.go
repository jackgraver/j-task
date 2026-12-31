package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	cli "github.com/jackgraver/j-cli"

	"j-task/internal/model"
	"j-task/internal/service"
)

type projectFlag struct {
	Project string `flag:"p" value:"project" help:"project (default: inferred from cwd)"`
}

type jsonFlag struct {
	JSON bool `flag:"json" help:"JSON output"`
}

type forceFlag struct {
	Force bool `flag:"force" help:"go ahead even if the ticket is blocked or earlier steps aren't done"`
}

// projectScope narrows a listing to some projects.
type projectScope struct {
	Project service.Match[string] `flag:"p" value:"project,..." help:"only these projects"`
	Here    bool                  `flag:"here" help:"only the project for the current directory"`
}

// scopeFlags narrow which tickets ls and find look at.
type scopeFlags struct {
	projectScope
	All bool `flag:"all" help:"include someday, done and cancelled"`
}

func (o scopeFlags) filter(inv *invocation) (service.Filter, error) {
	f, err := o.projectScope.filter(inv)
	f.AllStates = o.All
	return f, err
}

func (o projectScope) filter(inv *invocation) (service.Filter, error) {
	f := service.Filter{Project: o.Project}
	if !o.Here || len(o.Project.Any) > 0 {
		return f, nil
	}
	here, err := inv.resolveProject("")
	f.Project.Any = []string{here}
	return f, err
}

// choice is a flag with a fixed set of values, which help and completion show.
// It takes any text: the service rejects a bad value.
type choice[T ~string] struct{ value T }

func (c *choice[T]) UnmarshalText(text []byte) error {
	c.value = T(text)
	return nil
}

func (*choice[T]) Choices() []string { return service.Choices[T]() }

func (inv *invocation) printJSON(v any) error {
	enc := json.NewEncoder(inv.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (inv *invocation) readBody(body, file string) (*string, error) {
	var b []byte
	var err error
	switch file {
	case "":
		if body == "" {
			return nil, nil
		}
		return &body, nil
	case "-":
		b, err = io.ReadAll(inv.stdin)
	default:
		b, err = os.ReadFile(file)
	}
	if err != nil {
		return nil, err
	}
	s := string(b)
	return &s, nil
}

func cmdVersion(_ context.Context, inv *invocation, _ *noOpts) error {
	_, err := fmt.Fprintln(inv.Stdout, cli.Version(version))
	return err
}

// ---- project ----

func cmdProjectAdd(inv *invocation, _ *noOpts) error {
	path := "."
	if len(inv.Args) == 2 {
		path = inv.Args[1]
	}
	p, err := inv.svc.AddProject(inv.Args[0], path)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "added project %s (%s)\n", p.Name, p.Path)
	fmt.Fprintln(inv.Stdout, "tip: to point agents in that repo at j-task, add to its CLAUDE.md/AGENTS.md:")
	fmt.Fprintln(inv.Stdout, "  Tickets live in j-task. Before working on or creating tickets, read `j-task guide`.")
	return nil
}

func cmdProjectLs(inv *invocation, _ *noOpts) error {
	ps, err := inv.svc.Projects()
	if err != nil {
		return err
	}
	for _, p := range ps {
		line := p.Name + "\t" + p.Path
		if len(p.Areas) > 0 {
			line += "\tareas: " + strings.Join(p.Areas, ", ")
		}
		fmt.Fprintln(inv.Stdout, line)
	}
	return nil
}

func cmdProjectRm(inv *invocation, _ *noOpts) error {
	if err := inv.svc.RemoveProject(inv.Args[0]); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "removed project %s (its tickets are kept on disk)\n", inv.Args[0])
	return nil
}

func cmdAreaAdd(inv *invocation, o *projectFlag) error {
	project, err := inv.resolveProject(o.Project)
	if err != nil {
		return err
	}
	for _, area := range inv.Args {
		if err := inv.svc.AddArea(project, area); err != nil {
			return err
		}
		fmt.Fprintf(inv.Stdout, "added area %s to %s\n", area, project)
	}
	return nil
}

type areaLsOpts struct {
	projectFlag
	jsonFlag
}

func cmdAreaLs(inv *invocation, o *areaLsOpts) error {
	project, err := inv.resolveProject(o.Project)
	if err != nil {
		return err
	}
	cs, err := inv.svc.Areas(project)
	if err != nil {
		return err
	}
	if o.JSON {
		return inv.printJSON(cs)
	}
	w := tabwriter.NewWriter(inv.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "AREA\tOPEN")
	for _, c := range cs {
		fmt.Fprintf(w, "%s\t%d\n", c.Area, c.Open)
	}
	return w.Flush()
}

type areaRmOpts struct {
	projectFlag
	Force bool `flag:"force" help:"move tickets using the area to general"`
}

func cmdAreaRm(inv *invocation, o *areaRmOpts) error {
	project, err := inv.resolveProject(o.Project)
	if err != nil {
		return err
	}
	if err := inv.svc.RemoveArea(project, inv.Args[0], o.Force); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "removed area %s from %s\n", inv.Args[0], project)
	return nil
}

// ---- new ----

type newOpts struct {
	projectFlag
	Title    string               `flag:"title" help:"title (default: first line of the request)"`
	Type     choice[model.Type]   `flag:"type" value:"type" help:"kind of work, feature if not given"`
	Harm     choice[model.Harm]   `flag:"harm" value:"harm" help:"what happens if this is never done, none if not given"`
	Source   choice[model.Source] `flag:"source" value:"source" help:"who wanted it (default: user when typed in a terminal, else agent)"`
	Area     string               `flag:"area" help:"the project's area this belongs to (default general; see j-task project area ls)"`
	Body     string               `flag:"body" help:"description"`
	BodyFile string               `flag:"body-file" value:"path" help:"read description from file, or - for stdin"`
}

func cmdNew(inv *invocation, o *newOpts) error {
	project, err := inv.resolveProject(o.Project)
	if err != nil {
		return err
	}
	b, err := inv.readBody(o.Body, o.BodyFile)
	if err != nil {
		return err
	}
	in := service.CreateInput{
		Project: project, Request: strings.Join(inv.Args, " "), Title: o.Title,
		Type: o.Type.value, Harm: o.Harm.value, Source: o.Source.value, Area: o.Area,
	}
	if in.Source == "" && isTerminal(inv.Stdout) {
		in.Source = model.SourceUser
	}
	if b != nil {
		in.Body = *b
	}
	t, err := inv.svc.CreateTicket(in)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "created %s: %s (%s, harm: %s, source: %s)\n", t.ID, t.Title, t.Status, t.Harm, t.Source)
	return nil
}

// isTerminal tells the user's shell from an agent's, whose output is captured.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// ---- ls ----

type lsOpts struct {
	scopeFlags
	jsonFlag
	Status  service.Match[model.Status]  `flag:"status" value:"status,..." help:"only these statuses ('!triage' excludes, here and in the other lists)"`
	Type    service.Match[model.Type]    `flag:"type" value:"type,..." help:"only these types"`
	Harm    service.Match[model.Harm]    `flag:"harm" value:"harm,..." help:"only these harms"`
	Source  service.Match[model.Source]  `flag:"source" value:"source,..." help:"only tickets wanted by these"`
	Area    service.Match[string]        `flag:"area" value:"area,..." help:"only these areas (general: tickets with none)"`
	PR      service.Match[model.PRState] `flag:"pr" value:"state,..." help:"by linked PRs: open if any is, merged if none is left open"`
	Ready   bool                         `flag:"ready" help:"hide tickets blocked by open dependencies"`
	Blocked bool                         `flag:"blocked" help:"only tickets blocked by open dependencies"`
	Since   service.Age                  `flag:"since" value:"age" help:"updated within this long (12h, 7d, 2w)"`
	Stale   service.Age                  `flag:"stale" value:"age" help:"not updated for this long (12h, 7d, 2w)"`
	Sort    service.SortKey              `flag:"sort" value:"key" help:"order, as in next if not given"`
	Reverse bool                         `flag:"reverse,r" help:"reverse the sort"`
	Group   service.GroupKey             `flag:"group" value:"key" help:"print a section per value of this"`
	Limit   int                          `flag:"n" help:"max tickets, per section with --group (0: no limit)"`
}

func (o *lsOpts) check() error {
	switch {
	case o.Ready && o.Blocked:
		return errors.New("--ready and --blocked exclude each other")
	case o.JSON && o.Group != "":
		return errors.New("--group is for text output; leave it out with --json")
	case o.Limit < 0:
		return errors.New("-n can't be negative")
	}
	return nil
}

func cmdLs(inv *invocation, o *lsOpts) error {
	if err := o.check(); err != nil {
		return cli.UsageError(err)
	}
	f, err := o.filter(inv)
	if err != nil {
		return err
	}
	f.Status, f.Type, f.Harm, f.Source, f.Area, f.PR = o.Status, o.Type, o.Harm, o.Source, o.Area, o.PR
	f.Ready, f.Blocked, f.Since, f.Stale = o.Ready, o.Blocked, o.Since, o.Stale
	f.Sort, f.Reverse = o.Sort, o.Reverse
	f.Words = strings.Join(inv.Args, " ")
	ts, err := inv.svc.ListTickets(f)
	if err != nil {
		return err
	}
	if o.JSON {
		shown := ts[:o.applyLimit(len(ts))]
		if shown == nil {
			shown = []*model.Ticket{}
		}
		return inv.printJSON(shown)
	}
	if len(ts) == 0 {
		fmt.Fprintln(inv.Stdout, "no tickets")
		return nil
	}
	groups := []service.TicketGroup{{Tickets: ts}}
	if o.Group != "" {
		groups = service.GroupTickets(ts, o.Group)
	}
	return inv.printTickets(groups, o)
}

func (o *lsOpts) applyLimit(total int) int {
	if o.Limit == 0 {
		return total
	}
	return min(o.Limit, total)
}

func (inv *invocation) printTickets(groups []service.TicketGroup, o *lsOpts) error {
	// One table for every group, so the columns line up across sections.
	var table strings.Builder
	w := tabwriter.NewWriter(&table, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tHARM\tSTATUS\tTYPE\tAREA\tSUB\tPRS\tUPDATED\tTITLE")
	now := inv.svc.Now()
	for _, g := range groups {
		for _, t := range g.Tickets[:o.applyLimit(len(g.Tickets))] {
			printRow(w, t, now)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	lines := strings.SplitAfter(table.String(), "\n")
	fmt.Fprint(inv.Stdout, lines[0])
	rows := lines[1:]
	for _, g := range groups {
		if g.Name != "" {
			fmt.Fprintf(inv.Stdout, "\n%s (%d)\n", g.Name, len(g.Tickets))
		}
		shown := o.applyLimit(len(g.Tickets))
		fmt.Fprint(inv.Stdout, strings.Join(rows[:shown], ""))
		rows = rows[shown:]
		if hidden := len(g.Tickets) - shown; hidden > 0 {
			fmt.Fprintf(inv.Stdout, "+%d more (raise -n)\n", hidden)
		}
	}
	return nil
}

func printRow(w io.Writer, t *model.Ticket, now time.Time) {
	done, total := t.SubtaskProgress()
	sub := "-"
	if total > 0 {
		sub = fmt.Sprintf("%d/%d", done, total)
	}
	status := string(t.Status)
	if len(t.BlockedBy) > 0 {
		status += " (blocked)"
	}
	if t.Held(now) {
		status += fmt.Sprintf(" (held %s)", shortAge(t.HeldUntil.Sub(now).Round(time.Hour)))
	}
	fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", t.ID, t.Harm, status, t.Type, t.AreaOf(), sub, len(t.PRs),
		shortAge(now.Sub(t.Updated)), oneLine(t.Title))
}

func shortAge(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(0, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// ---- next / hold ----

type nextOpts struct {
	projectScope
	jsonFlag
	Limit int `flag:"n" help:"max tickets (0: no limit)"`
}

func cmdNext(inv *invocation, o *nextOpts) error {
	if o.Limit < 0 {
		return cli.UsageError(errors.New("-n can't be negative"))
	}
	f, err := o.filter(inv)
	if err != nil {
		return err
	}
	f.Words = strings.Join(inv.Args, " ")
	list, err := inv.svc.Next(f)
	if err != nil {
		return err
	}
	total := len(list.Tickets)
	if o.Limit > 0 {
		list.Tickets = list.Tickets[:min(o.Limit, total)]
	}
	if o.JSON {
		return inv.printJSON(list)
	}
	w := tabwriter.NewWriter(inv.Stdout, 0, 4, 2, ' ', 0)
	for _, n := range list.Tickets {
		fmt.Fprintf(w, "%s\t%s\t%s\n", n.Ticket.ID, n.Reason, oneLine(n.Ticket.Title))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	var rest []string
	for _, c := range []struct {
		n    int
		what string
	}{{total - len(list.Tickets), "more (raise -n)"}, {list.Held, "held"}, {list.Blocked, "blocked"}} {
		if c.n > 0 {
			rest = append(rest, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	if total == 0 {
		fmt.Fprintln(inv.Stdout, "nothing to do next")
	}
	if len(rest) > 0 {
		fmt.Fprintln(inv.Stdout, "+ "+strings.Join(rest, ", "))
	}
	return nil
}

func cmdHold(inv *invocation, _ *noOpts) error {
	length := service.DefaultHold
	if len(inv.Args) == 2 {
		if err := length.UnmarshalText([]byte(inv.Args[1])); err != nil {
			return cli.UsageError(err)
		}
	}
	t, err := inv.svc.Hold(inv.Args[0], length)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "%s is held until %s\n", t.ID, localTime(*t.HeldUntil))
	return nil
}

func cmdUnhold(inv *invocation, _ *noOpts) error {
	t, err := inv.svc.Unhold(inv.Args[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "%s is not held\n", t.ID)
	return nil
}

func localTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ---- find ----

type findOpts struct {
	scopeFlags
	Limit int `flag:"n" help:"max results"`
}

// cmdFind prints one compact line per match (id, status, title) so an agent
// can resolve a loose description to an id cheaply, then `show` just that
// ticket.
func cmdFind(inv *invocation, o *findOpts) error {
	f, err := o.filter(inv)
	if err != nil {
		return err
	}
	f.Someday = true
	ts, err := inv.svc.Find(strings.Join(inv.Args, " "), f)
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		fmt.Fprintln(inv.Stdout, "no match")
		return nil
	}
	for i, t := range ts {
		if i == o.Limit {
			fmt.Fprintf(inv.Stdout, "+%d more (narrow the words, or raise -n)\n", len(ts)-i)
			break
		}
		fmt.Fprintf(inv.Stdout, "%s %s %s\n", t.ID, t.Status, t.Title)
	}
	return nil
}

// ---- show ----

func cmdShow(inv *invocation, o *jsonFlag) error {
	t, err := inv.svc.GetTicket(inv.Args[0])
	if err != nil {
		return err
	}
	if o.JSON {
		return inv.printJSON(t)
	}
	fmt.Fprintf(inv.Stdout, "%s  %s\n", t.ID, t.Title)
	source := string(t.Source)
	if source == "" {
		source = "unknown"
	}
	fmt.Fprintf(inv.Stdout, "type: %s   status: %s   harm: %s   source: %s   area: %s\n", t.Type, t.Status, t.Harm, source, t.AreaOf())
	fmt.Fprintf(inv.Stdout, "created: %s   updated: %s\n", localTime(t.Created), localTime(t.Updated))
	if t.Held(inv.svc.Now()) {
		fmt.Fprintf(inv.Stdout, "held until: %s\n", localTime(*t.HeldUntil))
	}
	if len(t.DependsOn) > 0 {
		fmt.Fprintf(inv.Stdout, "depends on: %s\n", strings.Join(t.DependsOn, ", "))
	}
	if len(t.BlockedBy) > 0 {
		fmt.Fprintf(inv.Stdout, "BLOCKED by %s (subtasks can't start until they're done)\n", strings.Join(t.BlockedBy, ", "))
	}
	if t.Request != "" {
		fmt.Fprintf(inv.Stdout, "\nOriginal request:\n  %s\n", strings.ReplaceAll(t.Request, "\n", "\n  "))
	}
	if t.Body != "" {
		fmt.Fprintf(inv.Stdout, "\nDescription:\n%s\n", t.Body)
	}
	if len(t.Subtasks) > 0 {
		fmt.Fprintln(inv.Stdout, "\nSubtasks (in step order; one step's subtasks can run in parallel):")
		last := 0
		for _, s := range t.Subtasks {
			if s.Step != last {
				fmt.Fprintf(inv.Stdout, "  step %d\n", s.Step)
				last = s.Step
			}
			mark := ""
			if s.Ready {
				mark = "  <- ready"
			}
			fmt.Fprintf(inv.Stdout, "    %s.%d [%s] %s%s\n", t.ID, s.N, s.Status, s.Title, mark)
			if s.Notes != "" {
				fmt.Fprintf(inv.Stdout, "        note: %s\n", s.Notes)
			}
		}
	}
	if len(t.PRs) > 0 {
		fmt.Fprintln(inv.Stdout, "\nPRs:")
		for _, p := range t.PRs {
			line := fmt.Sprintf("  %s (%s)", p.URL, p.State)
			if p.Subtask != 0 {
				line += fmt.Sprintf(" for %s.%d", t.ID, p.Subtask)
			}
			if p.Base != "" {
				line += " stacked on " + p.Base
			}
			fmt.Fprintln(inv.Stdout, line)
		}
	}
	return nil
}

// ---- edit / status ----

type editOpts struct {
	Title    string               `flag:"title" help:"new title"`
	Type     choice[model.Type]   `flag:"type" value:"type" help:"new type"`
	Harm     choice[model.Harm]   `flag:"harm" value:"harm" help:"what happens if this is never done"`
	Source   choice[model.Source] `flag:"source" value:"source" help:"who wanted it"`
	Area     string               `flag:"area" help:"the project's area (general clears it)"`
	Status   choice[model.Status] `flag:"status" value:"status" help:"new status"`
	Body     string               `flag:"body" help:"replace description"`
	BodyFile string               `flag:"body-file" value:"path" help:"replace description from file, or - for stdin"`
}

func cmdEdit(inv *invocation, o *editOpts) error {
	var p service.Patch
	if inv.IsSet("title") {
		p.Title = &o.Title
	}
	if inv.IsSet("type") {
		p.Type = &o.Type.value
	}
	if inv.IsSet("harm") {
		p.Harm = &o.Harm.value
	}
	if inv.IsSet("source") {
		p.Source = &o.Source.value
	}
	if inv.IsSet("status") {
		p.Status = &o.Status.value
	}
	if inv.IsSet("area") {
		p.Area = &o.Area
	}
	var err error
	if p.Body, err = inv.readBody(o.Body, o.BodyFile); err != nil {
		return err
	}
	if p == (service.Patch{}) {
		return cli.WithHint(cli.UsageError(errors.New("nothing to change")), `run "j-task edit -h" for the fields`)
	}
	t, err := inv.svc.Patch(inv.Args[0], p)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "updated %s\n", t.ID)
	return nil
}

func cmdStatus(inv *invocation, _ *noOpts) error {
	s := model.Status(inv.Args[1])
	t, err := inv.svc.Patch(inv.Args[0], service.Patch{Status: &s})
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "%s is now %s\n", t.ID, t.Status)
	return nil
}

func cmdRm(inv *invocation, _ *noOpts) error {
	if err := inv.svc.DeleteTicket(inv.Args[0]); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "deleted %s\n", inv.Args[0])
	return nil
}

// ---- sub ----

type subAddOpts struct {
	Step int `flag:"step" help:"run in this step (shared step = parallel); default: a new last step"`
}

func cmdSubAdd(inv *invocation, o *subAddOpts) error {
	t, n, err := inv.svc.AddSubtask(inv.Args[0], strings.Join(inv.Args[1:], " "), o.Step)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "added %s.%d (step %d)\n", t.ID, n, t.Subtask(n).Step)
	return nil
}

func cmdSubStart(inv *invocation, o *forceFlag) error {
	return inv.updateSubtask(func(id string, n int) (*model.Ticket, error) {
		return inv.svc.SetSubtaskStatus(id, n, model.SubtaskInProgress, o.Force)
	})
}

func cmdSubDone(inv *invocation, o *forceFlag) error {
	return inv.updateSubtask(func(id string, n int) (*model.Ticket, error) {
		return inv.svc.SetSubtaskStatus(id, n, model.SubtaskDone, o.Force)
	})
}

func cmdSubTodo(inv *invocation, _ *noOpts) error {
	return inv.updateSubtask(func(id string, n int) (*model.Ticket, error) {
		return inv.svc.SetSubtaskStatus(id, n, model.SubtaskTodo, false)
	})
}

func cmdSubRm(inv *invocation, _ *noOpts) error { return inv.updateSubtask(inv.svc.RemoveSubtask) }

func cmdSubNote(inv *invocation, _ *noOpts) error {
	return inv.updateSubtask(func(id string, n int) (*model.Ticket, error) {
		return inv.svc.SetSubtaskNotes(id, n, strings.Join(inv.Args[1:], " "))
	})
}

func (inv *invocation) updateSubtask(update func(id string, n int) (*model.Ticket, error)) error {
	id, n, err := parseSubtaskID(inv.Args[0])
	if err != nil {
		return err
	}
	t, err := update(id, n)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "updated %s.%d\n", t.ID, n)
	return nil
}

func parseSubtaskID(s string) (id string, n int, err error) {
	if id, n, err = model.ParseSubtaskID(s); err != nil {
		return "", 0, cli.UsageError(err)
	}
	if n == 0 {
		return "", 0, cli.UsageError(fmt.Errorf("%q is a ticket id; subtasks look like %s.1", s, s))
	}
	return id, n, nil
}

func cmdSubStep(inv *invocation, _ *noOpts) error {
	id, n, err := parseSubtaskID(inv.Args[0])
	if err != nil {
		return err
	}
	step, err := strconv.Atoi(inv.Args[1])
	if err != nil {
		return cli.UsageError(fmt.Errorf("invalid step %q", inv.Args[1]))
	}
	t, err := inv.svc.SetSubtaskStep(id, n, step)
	if err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "%s.%d is now step %d\n", t.ID, n, t.Subtask(n).Step)
	return nil
}

// cmdSubReady lists the subtasks that can be started now: todo, in the open
// step, on an unblocked ticket. Several lines mean they can run in parallel.
func cmdSubReady(inv *invocation, _ *noOpts) error {
	t, err := inv.svc.GetTicket(inv.Args[0])
	if err != nil {
		return err
	}
	if len(t.BlockedBy) > 0 {
		fmt.Fprintf(inv.Stdout, "%s is blocked by %s\n", t.ID, strings.Join(t.BlockedBy, ", "))
		return nil
	}
	open := t.OpenStep()
	if open == 0 {
		fmt.Fprintln(inv.Stdout, "all subtasks are done")
		return nil
	}
	any := false
	for _, s := range t.Subtasks {
		if s.Ready {
			fmt.Fprintf(inv.Stdout, "%s.%d %s\n", t.ID, s.N, s.Title)
			any = true
		}
	}
	if !any {
		fmt.Fprintf(inv.Stdout, "nothing to start: step %d is all in progress\n", open)
	}
	return nil
}

// ---- dep ----

func cmdDepAdd(inv *invocation, _ *noOpts) error {
	id := inv.Args[0]
	for _, dep := range inv.Args[1:] {
		if _, err := inv.svc.AddDependency(id, dep); err != nil {
			return err
		}
		fmt.Fprintf(inv.Stdout, "%s now depends on %s\n", id, dep)
	}
	return nil
}

func cmdDepRm(inv *invocation, _ *noOpts) error {
	id, dep := inv.Args[0], inv.Args[1]
	if _, err := inv.svc.RemoveDependency(id, dep); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "%s no longer depends on %s\n", id, dep)
	return nil
}

// ---- pr ----

type prAddOpts struct {
	Sub  string `flag:"sub" value:"n" help:"subtask number this PR implements"`
	Base string `flag:"base" value:"url" help:"URL of the (already linked) PR this one is stacked on"`
}

func cmdPRAdd(inv *invocation, o *prAddOpts) error {
	id := inv.Args[0]
	pr := model.PR{URL: inv.Args[1], Base: o.Base}
	if o.Sub != "" {
		var err error
		sub := o.Sub
		if strings.Contains(sub, ".") {
			if sub, err = inv.fullID(sub); err != nil {
				return err
			}
		}
		if pr.Subtask, err = strconv.Atoi(strings.TrimPrefix(sub, id+".")); err != nil {
			return cli.UsageError(fmt.Errorf("invalid --sub %q", o.Sub))
		}
	}
	if _, err := inv.svc.AddPR(id, pr); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "linked PR to %s\n", id)
	return nil
}

func cmdPRState(inv *invocation, _ *noOpts) error {
	state := inv.Args[2]
	if _, err := inv.svc.SetPRState(inv.Args[0], inv.Args[1], state); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "PR of %s is now %s\n", inv.Args[0], state)
	return nil
}

func cmdPRRm(inv *invocation, _ *noOpts) error {
	if _, err := inv.svc.RemovePR(inv.Args[0], inv.Args[1]); err != nil {
		return err
	}
	fmt.Fprintf(inv.Stdout, "unlinked PR from %s\n", inv.Args[0])
	return nil
}
