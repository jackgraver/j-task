// Package model holds the plain data types shared by every front end (CLI,
// future web UI). It has no behaviour beyond validation and ID parsing.
package model

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Status string

const (
	StatusTriage     Status = "triage"      // raw request, not yet researched/written up
	StatusReady      Status = "ready"       // described and broken into subtasks
	StatusInProgress Status = "in-progress" // being worked on
	StatusReview     Status = "review"      // PR(s) open
	StatusDone       Status = "done"
	StatusCancelled  Status = "cancelled"
)

var Statuses = []Status{StatusTriage, StatusReady, StatusInProgress, StatusReview, StatusDone, StatusCancelled}

func (s Status) Valid() bool { return contains(Statuses, s) }

// Open reports whether work on the ticket is still outstanding.
func (s Status) Open() bool { return s != StatusDone && s != StatusCancelled }

type Priority string

const (
	PriorityUrgent Priority = "urgent"
	PriorityHigh   Priority = "high"
	PriorityMedium Priority = "medium"
	PriorityLow    Priority = "low"
)

var Priorities = []Priority{PriorityUrgent, PriorityHigh, PriorityMedium, PriorityLow}

func (p Priority) Valid() bool { return contains(Priorities, p) }

// Rank sorts urgent first.
func (p Priority) Rank() int {
	for i, v := range Priorities {
		if v == p {
			return i
		}
	}
	return len(Priorities)
}

type Type string

const (
	TypeFeature     Type = "feature"
	TypeBug         Type = "bug"
	TypeImprovement Type = "improvement" // make an existing thing better: perf, UX
	TypeChore       Type = "chore"       // maintenance, no user-visible change: deps, CI, tooling
	TypeRefactor    Type = "refactor"    // restructure, no behaviour change
	TypeResearch    Type = "research"    // investigation; output is a written answer
	TypeDocs        Type = "docs"        // documentation only
	TypeTest        Type = "test"        // add or fix tests only
)

var Types = []Type{TypeFeature, TypeBug, TypeImprovement, TypeChore, TypeRefactor, TypeResearch, TypeDocs, TypeTest}

func (t Type) Valid() bool { return contains(Types, t) }

type SubtaskStatus string

const (
	SubtaskTodo       SubtaskStatus = "todo"
	SubtaskInProgress SubtaskStatus = "in-progress"
	SubtaskDone       SubtaskStatus = "done"
)

var SubtaskStatuses = []SubtaskStatus{SubtaskTodo, SubtaskInProgress, SubtaskDone}

func (s SubtaskStatus) Valid() bool { return contains(SubtaskStatuses, s) }

type Subtask struct {
	N      int           `yaml:"num" json:"n"` // 1-based, stable once assigned
	Title  string        `yaml:"title" json:"title"`
	Status SubtaskStatus `yaml:"status" json:"status"`
	Notes  string        `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// PR links a pull request to a ticket, optionally to one subtask. Base is the
// URL of the PR this one is stacked on (empty when it targets the main branch).
type PR struct {
	URL     string `yaml:"url" json:"url"`
	Subtask int    `yaml:"subtask,omitempty" json:"subtask,omitempty"`
	Base    string `yaml:"base,omitempty" json:"base,omitempty"`
	State   string `yaml:"state,omitempty" json:"state,omitempty"` // free-form: open, merged, closed
}

type Ticket struct {
	ID       string    `yaml:"id" json:"id"` // <project>-<number>
	Project  string    `yaml:"-" json:"project"`
	Title    string    `yaml:"title" json:"title"`
	Type     Type      `yaml:"type" json:"type"`
	Status   Status    `yaml:"status" json:"status"`
	Priority Priority  `yaml:"priority" json:"priority"`
	Created  time.Time `yaml:"created" json:"created"`
	Updated  time.Time `yaml:"updated" json:"updated"`
	// Request is the user's original words, preserved verbatim. Body is the
	// description written up (usually by an agent) after research.
	Request  string    `yaml:"request,omitempty" json:"request,omitempty"`
	Subtasks []Subtask `yaml:"subtasks,omitempty" json:"subtasks,omitempty"`
	PRs      []PR      `yaml:"prs,omitempty" json:"prs,omitempty"`
	Body     string    `yaml:"-" json:"body"`
}

// SubtaskProgress returns (done, total).
func (t *Ticket) SubtaskProgress() (int, int) {
	done := 0
	for _, s := range t.Subtasks {
		if s.Status == SubtaskDone {
			done++
		}
	}
	return done, len(t.Subtasks)
}

func (t *Ticket) Subtask(n int) *Subtask {
	for i := range t.Subtasks {
		if t.Subtasks[i].N == n {
			return &t.Subtasks[i]
		}
	}
	return nil
}

// FormatID builds "<project>-<num>".
func FormatID(project string, num int) string { return fmt.Sprintf("%s-%d", project, num) }

// ParseID splits "api-12" into ("api", 12). Project names may contain hyphens.
func ParseID(id string) (string, int, error) {
	i := strings.LastIndex(id, "-")
	if i <= 0 || i == len(id)-1 {
		return "", 0, fmt.Errorf("invalid ticket id %q (want <project>-<number>)", id)
	}
	n, err := strconv.Atoi(id[i+1:])
	if err != nil || n <= 0 {
		return "", 0, fmt.Errorf("invalid ticket id %q (want <project>-<number>)", id)
	}
	return id[:i], n, nil
}

// ParseSubtaskID splits "api-12.2" into ("api-12", 2). A bare ticket id
// returns n == 0.
func ParseSubtaskID(id string) (string, int, error) {
	i := strings.LastIndex(id, ".")
	if i < 0 {
		return id, 0, nil
	}
	n, err := strconv.Atoi(id[i+1:])
	if err != nil || n <= 0 {
		return "", 0, fmt.Errorf("invalid subtask id %q (want <project>-<number>.<n>)", id)
	}
	return id[:i], n, nil
}

type Project struct {
	Name string `yaml:"name" json:"name"`
	Path string `yaml:"path" json:"path"` // repo root; used to infer the project from cwd
}

func contains[T comparable](xs []T, x T) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
