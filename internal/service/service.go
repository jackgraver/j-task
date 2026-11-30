// Package service is the single place ticket operations live. Front ends (the
// CLI today, a web UI later) call these methods and do no data work of their
// own: they parse input, call the service, and render the result.
package service

import (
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

func (s *Service) requireProject(name string) error {
	ps, err := s.Store.Projects()
	if err != nil {
		return err
	}
	for _, p := range ps {
		if p.Name == name {
			return nil
		}
	}
	return fmt.Errorf("unknown project %q (register it with: j-task project add %s <path>)", name, name)
}

// ---- tickets ----

type CreateInput struct {
	Project  string
	Request  string // the user's original words
	Title    string // defaults to a trimmed first line of Request
	Type     model.Type
	Priority model.Priority
	Body     string
}

func (s *Service) CreateTicket(in CreateInput) (*model.Ticket, error) {
	if err := s.requireProject(in.Project); err != nil {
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
	err := s.Store.WithLock("new ticket in "+in.Project, func() error {
		n, err := s.Store.NextNumber(in.Project)
		if err != nil {
			return err
		}
		now := s.Now().UTC()
		t = &model.Ticket{
			ID: model.FormatID(in.Project, n), Project: in.Project,
			Title: in.Title, Type: in.Type, Status: model.StatusTriage, Priority: in.Priority,
			Created: now, Updated: now, Request: in.Request, Body: in.Body,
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
func (s *Service) DeleteTicket(id string) error {
	return s.Store.WithLock("delete "+id, func() error { return s.Store.DeleteTicket(id) })
}

func (s *Service) GetTicket(id string) (*model.Ticket, error) { return s.Store.GetTicket(id) }

type Filter struct {
	Project   string
	Status    model.Status // empty: any
	Type      model.Type   // empty: any
	AllStates bool         // include done/cancelled when Status is empty
}

// ListTickets returns matching tickets sorted by priority, then most recently
// updated.
func (s *Service) ListTickets(f Filter) ([]*model.Ticket, error) {
	ts, err := s.Store.ListTickets(f.Project)
	if err != nil {
		return nil, err
	}
	var out []*model.Ticket
	for _, t := range ts {
		if f.Status != "" && t.Status != f.Status {
			continue
		}
		if f.Status == "" && !f.AllStates && !t.Status.Open() {
			continue
		}
		if f.Type != "" && t.Type != f.Type {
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
// title, original request or description, best matches first: words found in
// the title rank above words found only elsewhere.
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
		rest := strings.ToLower(t.Request + "\n" + t.Body)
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
		return s.Store.SaveTicket(t)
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
		if p.Body != nil {
			t.Body = *p.Body
		}
		return nil
	})
}

// ---- subtasks ----

// AddSubtask appends a subtask and returns its number.
func (s *Service) AddSubtask(id, title string) (*model.Ticket, int, error) {
	if strings.TrimSpace(title) == "" {
		return nil, 0, fmt.Errorf("subtask title cannot be empty")
	}
	n := 0
	t, err := s.Update(id, "add subtask to", func(t *model.Ticket) error {
		for _, st := range t.Subtasks {
			if st.N > n {
				n = st.N
			}
		}
		n++
		t.Subtasks = append(t.Subtasks, model.Subtask{N: n, Title: title, Status: model.SubtaskTodo})
		return nil
	})
	return t, n, err
}

// SetSubtaskStatus updates one subtask. Starting a subtask on a ticket that
// is still triage/ready moves the ticket to in-progress.
func (s *Service) SetSubtaskStatus(id string, n int, status model.SubtaskStatus) (*model.Ticket, error) {
	if !status.Valid() {
		return nil, fmt.Errorf("invalid subtask status %q (one of %v)", status, model.SubtaskStatuses)
	}
	return s.Update(id, "update subtask of", func(t *model.Ticket) error {
		st := t.Subtask(n)
		if st == nil {
			return fmt.Errorf("%s has no subtask %d", id, n)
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
