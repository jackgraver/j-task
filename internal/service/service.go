// Package service is the single place ticket operations live. Front ends (the
// CLI today, a web UI later) call these methods and do no data work of their
// own: they parse input, call the service, and render the result.
package service

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"j-task/internal/model"
	"j-task/internal/store"
)

type Service struct {
	Store *store.Store
	Now   func() time.Time
}

func New(s *store.Store) *Service { return &Service{Store: s, Now: time.Now} }

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ---- projects ----

func (s *Service) Projects() ([]model.Project, error) { return s.Store.Projects() }

func (s *Service) AddProject(name, path string) (model.Project, error) {
	if !projectName.MatchString(name) {
		return model.Project{}, fmt.Errorf("invalid project name %q (lowercase letters, digits, hyphens)", name)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return model.Project{}, err
	}
	p := model.Project{Name: name, Path: abs}
	err = s.Store.WithLock("add project "+name, func() error {
		ps, err := s.Store.Projects()
		if err != nil {
			return err
		}
		for _, e := range ps {
			if e.Name == name {
				return fmt.Errorf("project %q already exists", name)
			}
		}
		return s.Store.SaveProjects(append(ps, p))
	})
	return p, err
}

// RemoveProject unregisters a project. Its tickets are left on disk.
func (s *Service) RemoveProject(name string) error {
	return s.Store.WithLock("remove project "+name, func() error {
		ps, err := s.Store.Projects()
		if err != nil {
			return err
		}
		var keep []model.Project
		for _, p := range ps {
			if p.Name != name {
				keep = append(keep, p)
			}
		}
		if len(keep) == len(ps) {
			return fmt.Errorf("project %q: %w", name, store.ErrNotFound)
		}
		return s.Store.SaveProjects(keep)
	})
}

// ProjectForDir finds the registered project containing dir. It also follows a
// git worktree back to its main checkout, so agents working in worktrees
// resolve to the right project. Returns "" when nothing matches.
func (s *Service) ProjectForDir(dir string) (string, error) {
	ps, err := s.Store.Projects()
	if err != nil {
		return "", err
	}
	cands := []string{dir}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output(); err == nil {
		common := strings.TrimSpace(string(out))
		if filepath.Base(common) == ".git" {
			cands = append(cands, filepath.Dir(common))
		}
	}
	for _, c := range cands {
		c, _ = filepath.Abs(c)
		bestName, bestLen := "", 0
		for _, p := range ps {
			if (c == p.Path || strings.HasPrefix(c, p.Path+string(filepath.Separator))) && len(p.Path) > bestLen {
				bestName, bestLen = p.Name, len(p.Path)
			}
		}
		if bestName != "" {
			return bestName, nil
		}
	}
	return "", nil
}

func (s *Service) project(name string) (model.Project, error) {
	ps, err := s.Store.Projects()
	if err != nil {
		return model.Project{}, err
	}
	for _, p := range ps {
		if p.Name == name {
			return p, nil
		}
	}
	return model.Project{}, fmt.Errorf("unknown project %q (register it with: j-task project add %s <path>)", name, name)
}

// ---- areas ----

// checkArea validates area for a ticket in project and returns the value to
// store: "" for AreaGeneral.
func (s *Service) checkArea(project, area string) (string, error) {
	if area == "" || area == model.AreaGeneral {
		return "", nil
	}
	p, err := s.project(project)
	if err != nil {
		return "", err
	}
	if !p.HasArea(area) {
		known := strings.Join(append([]string{model.AreaGeneral}, p.Areas...), ", ")
		return "", fmt.Errorf("project %s has no area %q (known: %s; add one with: j-task project area add %s -p %s)",
			project, area, known, area, project)
	}
	return area, nil
}

// updateProject applies fn to one project's entry and rewrites projects.yaml
// under the store lock.
func (s *Service) updateProject(name, msg string, fn func(*model.Project) error) error {
	return s.Store.WithLock(msg, func() error {
		ps, err := s.Store.Projects()
		if err != nil {
			return err
		}
		for i := range ps {
			if ps[i].Name == name {
				if err := fn(&ps[i]); err != nil {
					return err
				}
				return s.Store.SaveProjects(ps)
			}
		}
		return fmt.Errorf("unknown project %q", name)
	})
}

// AddArea registers an area that the project's tickets may use.
func (s *Service) AddArea(project, area string) error {
	if !projectName.MatchString(area) {
		return fmt.Errorf("invalid area name %q (lowercase letters, digits, hyphens)", area)
	}
	if area == model.AreaGeneral {
		return fmt.Errorf("%q is built in", model.AreaGeneral)
	}
	return s.updateProject(project, "add area "+area+" to "+project, func(p *model.Project) error {
		if p.HasArea(area) {
			return fmt.Errorf("project %s already has area %q", project, area)
		}
		p.Areas = append(p.Areas, area)
		sort.Strings(p.Areas)
		return nil
	})
}

// RemoveArea unregisters an area. It is refused while tickets use it, unless
// force is set, which moves those tickets to AreaGeneral.
func (s *Service) RemoveArea(project, area string, force bool) error {
	if area == model.AreaGeneral {
		return fmt.Errorf("%q is built in", model.AreaGeneral)
	}
	return s.updateProject(project, "remove area "+area+" from "+project, func(p *model.Project) error {
		keep := without(p.Areas, area)
		if len(keep) == len(p.Areas) {
			return fmt.Errorf("project %s has no area %q", project, area)
		}
		ts, err := s.Store.ListTickets(project)
		if err != nil {
			return err
		}
		var using []*model.Ticket
		for _, t := range ts {
			if t.Area == area {
				using = append(using, t)
			}
		}
		if len(using) > 0 && !force {
			ids := make([]string, len(using))
			for i, t := range using {
				ids[i] = t.ID
			}
			return fmt.Errorf("area %q is used by %s; move them first, or use --force to make them %s",
				area, strings.Join(ids, ", "), model.AreaGeneral)
		}
		for _, t := range using {
			t.Area = ""
			t.Updated = s.Now().UTC()
			if err := s.Store.SaveTicket(t); err != nil {
				return err
			}
		}
		p.Areas = keep
		return nil
	})
}

// AreaCount is an area with how many open tickets use it.
type AreaCount struct {
	Area string `json:"area"`
	Open int    `json:"open"`
}

// Areas lists the project's areas, AreaGeneral first, with open-ticket counts.
// An area a ticket still names but the project no longer registers is listed
// too, so nothing goes missing from the totals.
func (s *Service) Areas(project string) ([]AreaCount, error) {
	p, err := s.project(project)
	if err != nil {
		return nil, err
	}
	ts, err := s.Store.ListTickets(project)
	if err != nil {
		return nil, err
	}
	open := map[string]int{}
	for _, t := range ts {
		if t.Status.Open() {
			open[t.AreaOf()]++
		}
	}
	names := append([]string{model.AreaGeneral}, p.Areas...)
	var stale []string
	for a := range open {
		if !p.HasArea(a) {
			stale = append(stale, a)
		}
	}
	sort.Strings(stale)
	out := make([]AreaCount, 0, len(names)+len(stale))
	for _, a := range append(names, stale...) {
		out = append(out, AreaCount{Area: a, Open: open[a]})
	}
	return out, nil
}

// ---- tickets ----

type CreateInput struct {
	Project  string
	Request  string // the user's original words
	Title    string // defaults to a trimmed first line of Request
	Type     model.Type
	Priority model.Priority
	Area     string // empty or "general": no area
	Body     string
}

func (s *Service) CreateTicket(in CreateInput) (*model.Ticket, error) {
	if _, err := s.project(in.Project); err != nil {
		return nil, err
	}
	area, err := s.checkArea(in.Project, in.Area)
	if err != nil {
		return nil, err
	}
	if in.Title == "" {
		in.Title = titleFrom(in.Request)
	}
	if in.Title == "" {
		return nil, fmt.Errorf("a title or request is required")
	}
	if in.Type == "" {
		in.Type = model.TypeFeature
	}
	if in.Priority == "" {
		in.Priority = model.PriorityMedium
	}
	if !in.Type.Valid() {
		return nil, fmt.Errorf("invalid type %q (one of %v)", in.Type, model.Types)
	}
	if !in.Priority.Valid() {
		return nil, fmt.Errorf("invalid priority %q (one of %v)", in.Priority, model.Priorities)
	}
	var t *model.Ticket
	err = s.Store.WithLock("new ticket in "+in.Project, func() error {
		n, err := s.Store.NextNumber(in.Project)
		if err != nil {
			return err
		}
		now := s.Now().UTC()
		t = &model.Ticket{
			ID: model.FormatID(in.Project, n), Project: in.Project,
			Title: in.Title, Type: in.Type, Status: model.StatusTriage, Priority: in.Priority,
			Area: area, Created: now, Updated: now, Request: in.Request, Body: in.Body,
		}
		return s.Store.SaveTicket(t)
	})
	return t, err
}

func titleFrom(request string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(request), "\n", 2)[0])
	if r := []rune(line); len(r) > 80 {
		line = string(r[:79]) + "…"
	}
	return line
}

// DeleteTicket permanently removes a ticket (recoverable only from the store's
// git history). Prefer setting status to cancelled unless deletion is wanted.
// Tickets that depended on it drop the dependency.
func (s *Service) DeleteTicket(id string) error {
	return s.Store.WithLock("delete "+id, func() error {
		if err := s.Store.DeleteTicket(id); err != nil {
			return err
		}
		ts, err := s.Store.ListTickets("")
		if err != nil {
			return err
		}
		for _, t := range ts {
			if keep := without(t.DependsOn, id); len(keep) != len(t.DependsOn) {
				t.DependsOn = keep
				t.Updated = s.Now().UTC()
				if err := s.Store.SaveTicket(t); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// GetTicket loads a ticket with its derived fields (BlockedBy, subtask Ready) set.
func (s *Service) GetTicket(id string) (*model.Ticket, error) {
	t, err := s.Store.GetTicket(id)
	if err != nil {
		return nil, err
	}
	if err := s.annotate(t, s.lookup(nil)); err != nil {
		return nil, err
	}
	return t, nil
}

// lookup returns a ticket getter that serves from known (when given) and
// falls back to the store. Missing tickets come back nil, without error.
func (s *Service) lookup(known map[string]*model.Ticket) func(string) (*model.Ticket, error) {
	return func(id string) (*model.Ticket, error) {
		if t, ok := known[id]; ok {
			return t, nil
		}
		t, err := s.Store.GetTicket(id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return t, err
	}
}

// annotate sets the derived fields: BlockedBy (dependencies still open; a
// dependency that no longer exists does not block) and each subtask's Ready.
func (s *Service) annotate(t *model.Ticket, get func(string) (*model.Ticket, error)) error {
	t.BlockedBy = nil
	for _, dep := range t.DependsOn {
		d, err := get(dep)
		if err != nil {
			return err
		}
		if d != nil && d.Status.Open() {
			t.BlockedBy = append(t.BlockedBy, dep)
		}
	}
	t.MarkReady()
	return nil
}

type Filter struct {
	Project   string
	Status    model.Status // empty: any
	Type      model.Type   // empty: any
	AllStates bool         // include done/cancelled when Status is empty
	Ready     bool         // hide tickets blocked by open dependencies
	Area      string       // empty: any; "general" matches tickets with no area
}

// ListTickets returns matching tickets sorted by priority, then most recently
// updated.
func (s *Service) ListTickets(f Filter) ([]*model.Ticket, error) {
	ts, err := s.Store.ListTickets(f.Project)
	if err != nil {
		return nil, err
	}
	known := make(map[string]*model.Ticket, len(ts))
	for _, t := range ts {
		known[t.ID] = t
	}
	get := s.lookup(known)
	var out []*model.Ticket
	for _, t := range ts {
		if err := s.annotate(t, get); err != nil {
			return nil, err
		}
		if f.Ready && len(t.BlockedBy) > 0 {
			continue
		}
		if f.Status != "" && t.Status != f.Status {
			continue
		}
		if f.Status == "" && !f.AllStates && !t.Status.Open() {
			continue
		}
		if f.Type != "" && t.Type != f.Type {
			continue
		}
		if f.Area != "" && t.AreaOf() != f.Area {
			continue
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].Priority.Rank(), out[j].Priority.Rank(); a != b {
			return a < b
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out, nil
}

// Find returns tickets matching every word of query (case-insensitive) in the
// title, area, original request or description, best matches first: words
// found in the title rank above words found only elsewhere.
func (s *Service) Find(query string, f Filter) ([]*model.Ticket, error) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, fmt.Errorf("find needs at least one word")
	}
	ts, err := s.ListTickets(f)
	if err != nil {
		return nil, err
	}
	type hit struct {
		t     *model.Ticket
		score int
	}
	var hits []hit
	for _, t := range ts {
		title := strings.ToLower(t.Title)
		rest := strings.ToLower(t.Area + "\n" + t.Request + "\n" + t.Body)
		score := 0
		for _, w := range words {
			switch {
			case strings.Contains(title, w):
				score += 2
			case strings.Contains(rest, w):
				score++
			default:
				score = -1
			}
			if score < 0 {
				break
			}
		}
		if score > 0 {
			hits = append(hits, hit{t, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := make([]*model.Ticket, len(hits))
	for i, h := range hits {
		out[i] = h.t
	}
	return out, nil
}

// Patch holds optional ticket field changes; nil means unchanged.
type Patch struct {
	Title    *string
	Type     *model.Type
	Status   *model.Status
	Priority *model.Priority
	Area     *string // "" or "general" clears it
	Body     *string
}

// Update applies fn to a ticket under the store lock and saves it.
func (s *Service) Update(id, msg string, fn func(*model.Ticket) error) (*model.Ticket, error) {
	var t *model.Ticket
	err := s.Store.WithLock(msg+" "+id, func() error {
		var err error
		if t, err = s.Store.GetTicket(id); err != nil {
			return err
		}
		if err := fn(t); err != nil {
			return err
		}
		t.Updated = s.Now().UTC()
		t.NormalizeSteps()
		if err := s.Store.SaveTicket(t); err != nil {
			return err
		}
		return s.annotate(t, s.lookup(nil))
	})
	return t, err
}

func (s *Service) Patch(id string, p Patch) (*model.Ticket, error) {
	return s.Update(id, "update", func(t *model.Ticket) error {
		if p.Title != nil {
			if strings.TrimSpace(*p.Title) == "" {
				return fmt.Errorf("title cannot be empty")
			}
			t.Title = *p.Title
		}
		if p.Type != nil {
			if !p.Type.Valid() {
				return fmt.Errorf("invalid type %q (one of %v)", *p.Type, model.Types)
			}
			t.Type = *p.Type
		}
		if p.Status != nil {
			if !p.Status.Valid() {
				return fmt.Errorf("invalid status %q (one of %v)", *p.Status, model.Statuses)
			}
			t.Status = *p.Status
		}
		if p.Priority != nil {
			if !p.Priority.Valid() {
				return fmt.Errorf("invalid priority %q (one of %v)", *p.Priority, model.Priorities)
			}
			t.Priority = *p.Priority
		}
		if p.Area != nil {
			a, err := s.checkArea(t.Project, *p.Area)
			if err != nil {
				return err
			}
			t.Area = a
		}
		if p.Body != nil {
			t.Body = *p.Body
		}
		return nil
	})
}

// ---- subtasks ----

// AddSubtask adds a subtask and returns its number. step 0 puts it in a new
// step after all others (so subtasks run one after another by default); an
// existing step number runs it in parallel with that step's subtasks.
func (s *Service) AddSubtask(id, title string, step int) (*model.Ticket, int, error) {
	if strings.TrimSpace(title) == "" {
		return nil, 0, fmt.Errorf("subtask title cannot be empty")
	}
	if step < 0 {
		return nil, 0, fmt.Errorf("step must be 1 or more")
	}
	n := 0
	t, err := s.Update(id, "add subtask to", func(t *model.Ticket) error {
		last := 0
		for _, st := range t.Subtasks {
			n = max(n, st.N)
			last = max(last, st.Step)
		}
		n++
		if step == 0 || step > last {
			step = last + 1
		}
		t.Subtasks = append(t.Subtasks, model.Subtask{N: n, Step: step, Title: title, Status: model.SubtaskTodo})
		return nil
	})
	return t, n, err
}

// SetSubtaskStep moves a subtask to another step. A step past the last one
// becomes a new last step; steps are renumbered to stay 1..k.
func (s *Service) SetSubtaskStep(id string, n, step int) (*model.Ticket, error) {
	if step < 1 {
		return nil, fmt.Errorf("step must be 1 or more")
	}
	return s.Update(id, "reorder subtask of", func(t *model.Ticket) error {
		st := t.Subtask(n)
		if st == nil {
			return fmt.Errorf("%s has no subtask %d", id, n)
		}
		last := 0
		for _, o := range t.Subtasks {
			if o.N != n {
				last = max(last, o.Step)
			}
		}
		st.Step = min(step, last+1)
		return nil
	})
}

// SetSubtaskStatus updates one subtask. Starting a subtask on a ticket that
// is still triage/ready moves the ticket to in-progress. Unless force is set,
// starting or finishing a subtask is refused while the ticket is blocked by
// open dependencies or an earlier step has unfinished subtasks.
func (s *Service) SetSubtaskStatus(id string, n int, status model.SubtaskStatus, force bool) (*model.Ticket, error) {
	if !status.Valid() {
		return nil, fmt.Errorf("invalid subtask status %q (one of %v)", status, model.SubtaskStatuses)
	}
	return s.Update(id, "update subtask of", func(t *model.Ticket) error {
		st := t.Subtask(n)
		if st == nil {
			return fmt.Errorf("%s has no subtask %d", id, n)
		}
		if !force && status != model.SubtaskTodo && st.Status != status {
			if err := s.annotate(t, s.lookup(nil)); err != nil {
				return err
			}
			if len(t.BlockedBy) > 0 {
				return fmt.Errorf("%s is blocked by %s (not done yet); use --force to override",
					id, strings.Join(t.BlockedBy, ", "))
			}
			if w := t.Waiting(n); len(w) > 0 {
				ids := make([]string, len(w))
				for i, o := range w {
					ids[i] = fmt.Sprintf("%s.%d", id, o.N)
				}
				return fmt.Errorf("%s.%d is step %d; earlier steps aren't done: %s; use --force to override",
					id, n, st.Step, strings.Join(ids, ", "))
			}
		}
		st.Status = status
		if status == model.SubtaskInProgress && (t.Status == model.StatusTriage || t.Status == model.StatusReady) {
			t.Status = model.StatusInProgress
		}
		return nil
	})
}

func (s *Service) SetSubtaskNotes(id string, n int, notes string) (*model.Ticket, error) {
	return s.Update(id, "note on subtask of", func(t *model.Ticket) error {
		st := t.Subtask(n)
		if st == nil {
			return fmt.Errorf("%s has no subtask %d", id, n)
		}
		st.Notes = notes
		return nil
	})
}

// RemoveSubtask deletes a subtask. Other subtasks keep their numbers; PRs that
// pointed at it stay linked to the ticket but lose their subtask.
func (s *Service) RemoveSubtask(id string, n int) (*model.Ticket, error) {
	return s.Update(id, "remove subtask from", func(t *model.Ticket) error {
		for i := range t.Subtasks {
			if t.Subtasks[i].N == n {
				t.Subtasks = append(t.Subtasks[:i], t.Subtasks[i+1:]...)
				for j := range t.PRs {
					if t.PRs[j].Subtask == n {
						t.PRs[j].Subtask = 0
					}
				}
				return nil
			}
		}
		return fmt.Errorf("%s has no subtask %d", id, n)
	})
}

// ---- dependencies ----

// AddDependency records that id can't start until dep is done or cancelled.
// dep may be in any project; cycles are refused.
func (s *Service) AddDependency(id, dep string) (*model.Ticket, error) {
	if id == dep {
		return nil, fmt.Errorf("a ticket can't depend on itself")
	}
	return s.Update(id, "add dependency to", func(t *model.Ticket) error {
		if _, err := s.Store.GetTicket(dep); err != nil {
			return err
		}
		for _, d := range t.DependsOn {
			if d == dep {
				return fmt.Errorf("%s already depends on %s", id, dep)
			}
		}
		if path, err := s.dependencyPath(dep, id); err != nil {
			return err
		} else if path != nil {
			return fmt.Errorf("that would make a cycle: %s depends on %s", strings.Join(path, " -> "), id)
		}
		t.DependsOn = append(t.DependsOn, dep)
		return nil
	})
}

// dependencyPath returns the chain from -> ... -> to if from (transitively)
// depends on to, else nil.
func (s *Service) dependencyPath(from, to string) ([]string, error) {
	seen := map[string]bool{}
	var walk func(cur string) ([]string, error)
	walk = func(cur string) ([]string, error) {
		if cur == to {
			return []string{}, nil
		}
		if seen[cur] {
			return nil, nil
		}
		seen[cur] = true
		t, err := s.lookup(nil)(cur)
		if err != nil || t == nil {
			return nil, err
		}
		for _, d := range t.DependsOn {
			p, err := walk(d)
			if err != nil {
				return nil, err
			}
			if p != nil {
				return append([]string{cur}, p...), nil
			}
		}
		return nil, nil
	}
	return walk(from)
}

func (s *Service) RemoveDependency(id, dep string) (*model.Ticket, error) {
	return s.Update(id, "remove dependency from", func(t *model.Ticket) error {
		keep := without(t.DependsOn, dep)
		if len(keep) == len(t.DependsOn) {
			return fmt.Errorf("%s doesn't depend on %s", id, dep)
		}
		t.DependsOn = keep
		return nil
	})
}

func without(xs []string, x string) []string {
	var out []string
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// ---- PRs ----

func (s *Service) AddPR(id string, pr model.PR) (*model.Ticket, error) {
	if pr.URL == "" {
		return nil, fmt.Errorf("PR url is required")
	}
	return s.Update(id, "link PR to", func(t *model.Ticket) error {
		if pr.Subtask != 0 && t.Subtask(pr.Subtask) == nil {
			return fmt.Errorf("%s has no subtask %d", id, pr.Subtask)
		}
		for _, p := range t.PRs {
			if p.URL == pr.URL {
				return fmt.Errorf("PR %s is already linked", pr.URL)
			}
		}
		if pr.Base != "" {
			found := false
			for _, p := range t.PRs {
				found = found || p.URL == pr.Base
			}
			if !found {
				return fmt.Errorf("base PR %s is not linked to %s (add it first)", pr.Base, id)
			}
		}
		if pr.State == "" {
			pr.State = "open"
		}
		t.PRs = append(t.PRs, pr)
		return nil
	})
}

func (s *Service) SetPRState(id, url, state string) (*model.Ticket, error) {
	return s.Update(id, "update PR of", func(t *model.Ticket) error {
		for i := range t.PRs {
			if t.PRs[i].URL == url {
				t.PRs[i].State = state
				return nil
			}
		}
		return fmt.Errorf("PR %s is not linked to %s", url, id)
	})
}

func (s *Service) RemovePR(id, url string) (*model.Ticket, error) {
	return s.Update(id, "unlink PR from", func(t *model.Ticket) error {
		for i := range t.PRs {
			if t.PRs[i].URL == url {
				removedBase := t.PRs[i].Base
				t.PRs = append(t.PRs[:i], t.PRs[i+1:]...)
				for j := range t.PRs { // restack children onto the removed PR's base
					if t.PRs[j].Base == url {
						t.PRs[j].Base = removedBase
					}
				}
				return nil
			}
		}
		return fmt.Errorf("PR %s is not linked to %s", url, id)
	})
}
