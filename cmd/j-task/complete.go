package main

import (
	"slices"
	"strconv"

	cli "github.com/jackgraver/j-cli"

	"j-task/internal/model"
	"j-task/internal/service"
	"j-task/internal/store"
)

type lookup = func(*invocation, cli.Word) ([]string, error)

// completeWith looks up the values of flags, which mean the same in every
// command, and leaves the arguments to the command's own lookup.
func completeWith(args lookup) lookup {
	return func(inv *invocation, w cli.Word) ([]string, error) {
		root, err := store.DefaultRoot()
		if err != nil {
			return nil, err
		}
		// Not store.Open, which creates the data directory: Tab only reads.
		inv.svc = service.New(&store.Store{Root: root})
		switch {
		case w.Flag != "":
			return completeFlag(inv, w)
		case args != nil:
			return args(inv, w)
		}
		return nil, nil
	}
}

func completeFlag(inv *invocation, w cli.Word) ([]string, error) {
	switch w.Flag {
	case "p":
		return projectNames(inv, w)
	case "area":
		areas, err := registeredAreas(inv, w)
		return append([]string{model.AreaGeneral}, areas...), err
	case "sub":
		return subtaskNumbers(inv)
	case "base":
		return linkedPRs(inv, w)
	}
	return nil, nil
}

// inOrder has a lookup for each argument; the last one is also for any after it.
func inOrder(args ...lookup) lookup {
	return func(inv *invocation, w cli.Word) ([]string, error) {
		return args[min(len(inv.Args), len(args)-1)](inv, w)
	}
}

func freeText(*invocation, cli.Word) ([]string, error) { return nil, nil }

func oneOf[T ~string](values []T) lookup {
	return func(*invocation, cli.Word) ([]string, error) { return service.Strings(values), nil }
}

var openByID = service.Filter{Someday: true, Sort: service.SortID}

func anyTicket(inv *invocation, _ cli.Word) ([]string, error) {
	return ticketIDs(inv, service.Filter{AllStates: true, Sort: service.SortID})
}

func openTicket(inv *invocation, _ cli.Word) ([]string, error) {
	return ticketIDs(inv, openByID)
}

func heldTicket(inv *invocation, _ cli.Word) ([]string, error) {
	ts, err := inv.svc.ListTickets(openByID)
	var ids []string
	for _, t := range ts {
		if t.Held(inv.svc.Now()) {
			ids = append(ids, t.ID)
		}
	}
	return ids, err
}

func ticketIDs(inv *invocation, f service.Filter) ([]string, error) {
	ts, err := inv.svc.ListTickets(f)
	var ids []string
	for _, t := range ts {
		ids = append(ids, t.ID)
	}
	return ids, err
}

// subtask looks up the subtasks of open tickets that have one of statuses.
func subtask(statuses ...model.SubtaskStatus) lookup {
	return func(inv *invocation, _ cli.Word) ([]string, error) {
		ts, err := inv.svc.ListTickets(openByID)
		var ids []string
		for _, t := range ts {
			for _, s := range t.Subtasks {
				if slices.Contains(statuses, s.Status) {
					ids = append(ids, t.ID+"."+strconv.Itoa(s.N))
				}
			}
		}
		return ids, err
	}
}

// typedTicket is the ticket named by the first argument, or an empty one.
func typedTicket(inv *invocation) (*model.Ticket, error) {
	if len(inv.Args) == 0 {
		return &model.Ticket{}, nil
	}
	id, err := inv.fullID(inv.Args[0])
	if err != nil {
		return nil, err
	}
	return inv.svc.GetTicket(id)
}

func subtaskNumbers(inv *invocation) ([]string, error) {
	t, err := typedTicket(inv)
	if err != nil {
		return nil, err
	}
	var numbers []string
	for _, s := range t.Subtasks {
		numbers = append(numbers, strconv.Itoa(s.N))
	}
	return numbers, nil
}

func linkedPRs(inv *invocation, _ cli.Word) ([]string, error) {
	t, err := typedTicket(inv)
	if err != nil {
		return nil, err
	}
	var urls []string
	for _, pr := range t.PRs {
		urls = append(urls, pr.URL)
	}
	return urls, nil
}

func dependency(inv *invocation, _ cli.Word) ([]string, error) {
	t, err := typedTicket(inv)
	if err != nil {
		return nil, err
	}
	return t.DependsOn, nil
}

func newDependency(inv *invocation, w cli.Word) ([]string, error) {
	taken, err := dependency(inv, w)
	if err != nil {
		return nil, err
	}
	typed := slices.Clone(inv.Args)
	if err := inv.expandIDs(typed); err != nil {
		return nil, err
	}
	taken = slices.Concat(taken, typed)
	ids, err := openTicket(inv, w)
	return slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(taken, id) }), err
}

func projectNames(inv *invocation, _ cli.Word) ([]string, error) {
	ps, err := inv.svc.Projects()
	var names []string
	for _, p := range ps {
		names = append(names, p.Name)
	}
	return names, err
}

// registeredAreas are those of the projects the command line is about, or of
// every project if it doesn't say and the cwd is in none.
func registeredAreas(inv *invocation, w cli.Word) ([]string, error) {
	project := w.Given("p")
	if inv.Command == "edit" && len(inv.Args) > 0 {
		id, err := inv.fullID(inv.Args[0])
		if err != nil {
			return nil, err
		}
		if project, _, err = model.ParseID(id); err != nil {
			return nil, err
		}
	}
	project, _ = inv.resolveProject(project)
	var picked service.Match[string]
	if project != "" {
		if err := picked.UnmarshalText([]byte(project)); err != nil {
			return nil, err
		}
	}
	ps, err := inv.svc.Projects()
	var areas []string
	for _, p := range ps {
		if picked.Has(p.Name) {
			areas = append(areas, p.Areas...)
		}
	}
	slices.Sort(areas)
	return slices.Compact(areas), err
}
