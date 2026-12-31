// Package store persists projects and tickets as plain files under a single
// root directory (default ~/.j-task):
//
//	projects.yaml                    registered projects
//	tickets/<project>/<id>.md        one markdown file (YAML frontmatter) per ticket
//
// The root is a git repo (best effort) so every mutation is a commit.
package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"gopkg.in/yaml.v3"

	"j-task/internal/model"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	Root string
	// Git controls whether mutations are committed to a git repo at Root.
	Git bool
}

// DefaultRoot returns $J_TASK_HOME or ~/.j-task.
func DefaultRoot() (string, error) {
	if v := os.Getenv("J_TASK_HOME"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".j-task"), nil
}

// Open prepares the store directory (creating it and its git repo if needed).
func Open(root string, git bool) (*Store, error) {
	s := &Store{Root: root, Git: git}
	if err := os.MkdirAll(filepath.Join(root, "tickets"), 0o755); err != nil {
		return nil, err
	}
	if git {
		if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
			_ = s.git("init", "-q")
		}
	}
	return s, nil
}

// WithLock runs fn while holding an exclusive lock on the store, then commits
// any changes with msg. Use it around every read-modify-write.
func (s *Store) WithLock(msg string, fn func() error) error {
	f, err := os.OpenFile(filepath.Join(s.Root, ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if err := fn(); err != nil {
		return err
	}
	s.commit(msg)
	return nil
}

func (s *Store) commit(msg string) {
	if !s.Git {
		return
	}
	_ = s.git("add", "-A")
	_ = s.git("-c", "user.name=j-task", "-c", "user.email=j-task@localhost", "commit", "-q", "-m", msg)
}

func (s *Store) git(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = s.Root
	return cmd.Run()
}

// ---- projects ----

func (s *Store) projectsFile() string { return filepath.Join(s.Root, "projects.yaml") }

func (s *Store) Projects() ([]model.Project, error) {
	b, err := os.ReadFile(s.projectsFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ps []model.Project
	if err := yaml.Unmarshal(b, &ps); err != nil {
		return nil, fmt.Errorf("parse projects.yaml: %w", err)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps, nil
}

// SaveProjects overwrites the registry. Call within WithLock.
func (s *Store) SaveProjects(ps []model.Project) error {
	b, err := yaml.Marshal(ps)
	if err != nil {
		return err
	}
	return writeAtomic(s.projectsFile(), b)
}

// ---- tickets ----

func (s *Store) ticketPath(project, id string) string {
	return filepath.Join(s.Root, "tickets", project, id+".md")
}

func (s *Store) GetTicket(id string) (*model.Ticket, error) {
	project, _, err := model.ParseID(id)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(s.ticketPath(project, id))
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("ticket %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	t, err := decode(b)
	if err != nil {
		return nil, fmt.Errorf("ticket %s: %w", id, err)
	}
	t.Project = project
	return t, nil
}

// ListTickets returns tickets for one project, or all projects when project
// is empty. Order is by project then number.
func (s *Store) ListTickets(project string) ([]*model.Ticket, error) {
	var dirs []string
	if project != "" {
		dirs = []string{project}
	} else {
		entries, err := os.ReadDir(filepath.Join(s.Root, "tickets"))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				dirs = append(dirs, e.Name())
			}
		}
	}
	var out []*model.Ticket
	for _, d := range dirs {
		files, err := os.ReadDir(filepath.Join(s.Root, "tickets", d))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var ts []*model.Ticket
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") {
				continue
			}
			t, err := s.GetTicket(strings.TrimSuffix(f.Name(), ".md"))
			if err != nil {
				return nil, err
			}
			ts = append(ts, t)
		}
		sort.Slice(ts, func(i, j int) bool { return numOf(ts[i].ID) < numOf(ts[j].ID) })
		out = append(out, ts...)
	}
	return out, nil
}

// NextNumber reserves and returns the next ticket number for a project. It
// is the larger of the project's counter file (tickets/<project>/.next) and
// one past the highest existing ticket, and advances the counter, so numbers
// of deleted tickets are never reused. Call within WithLock.
func (s *Store) NextNumber(project string) (int, error) {
	dir := filepath.Join(s.Root, "tickets", project)
	n := 1
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".md") {
			continue
		}
		if m := numOf(strings.TrimSuffix(f.Name(), ".md")) + 1; m > n {
			n = m
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".next")); err == nil {
		if c, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && c > n {
			n = c
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	if err := writeAtomic(filepath.Join(dir, ".next"), []byte(strconv.Itoa(n+1)+"\n")); err != nil {
		return 0, err
	}
	return n, nil
}

// SaveTicket writes a ticket. Call within WithLock.
func (s *Store) SaveTicket(t *model.Ticket) error {
	b, err := encode(t)
	if err != nil {
		return err
	}
	p := s.ticketPath(t.Project, t.ID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return writeAtomic(p, b)
}

// DeleteTicket removes a ticket file. Call within WithLock.
func (s *Store) DeleteTicket(id string) error {
	project, _, err := model.ParseID(id)
	if err != nil {
		return err
	}
	err = os.Remove(s.ticketPath(project, id))
	if os.IsNotExist(err) {
		return fmt.Errorf("ticket %s: %w", id, ErrNotFound)
	}
	return err
}

func numOf(id string) int {
	i := strings.LastIndex(id, "-")
	n, _ := strconv.Atoi(id[i+1:])
	return n
}

// ---- file format ----

const fence = "---\n"

func encode(t *model.Ticket) ([]byte, error) {
	fm, err := yaml.Marshal(t)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(fence)
	buf.Write(fm)
	buf.WriteString(fence)
	if body := strings.TrimSpace(t.Body); body != "" {
		buf.WriteString("\n" + body + "\n")
	}
	return buf.Bytes(), nil
}

func decode(b []byte) (*model.Ticket, error) {
	s := string(b)
	if !strings.HasPrefix(s, fence) {
		return nil, errors.New("missing frontmatter")
	}
	rest := s[len(fence):]
	end := strings.Index(rest, "\n"+fence)
	var fm, body string
	switch {
	case end >= 0:
		fm, body = rest[:end+1], rest[end+len(fence)+1:]
	case strings.HasSuffix(rest, "\n---"): // no body, no trailing newline
		fm = strings.TrimSuffix(rest, "---")
	default:
		return nil, errors.New("unterminated frontmatter")
	}
	var t model.Ticket
	if err := yaml.Unmarshal([]byte(fm), &t); err != nil {
		return nil, err
	}
	if t.Type == "other" { // legacy type, renamed to improvement
		t.Type = model.TypeImprovement
	}
	if t.Harm == "" {
		var legacy struct{ Priority string }
		if err := yaml.Unmarshal([]byte(fm), &legacy); err != nil {
			return nil, err
		}
		t.Harm = harmOfPriority(legacy.Priority)
	}
	t.Body = strings.TrimSpace(body)
	t.NormalizeSteps() // files from before steps existed: one step per subtask
	return &t, nil
}

// harmOfPriority reads tickets from before harm replaced priority.
func harmOfPriority(priority string) model.Harm {
	switch priority {
	case "urgent":
		return model.HarmCritical
	case "high":
		return model.HarmMajor
	case "medium":
		return model.HarmMinor
	default:
		return model.HarmNone
	}
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
