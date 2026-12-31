// Package model holds the plain data types shared by every front end (CLI,
// future web UI). It has no behaviour beyond validation and ID parsing.
package model

import (
	"encoding/json"
	"fmt"
	"sort"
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
	StatusSomeday    Status = "someday"     // open, but parked: ls hides it unless asked
	StatusDone       Status = "done"
	StatusCancelled  Status = "cancelled"
)

var Statuses = []Status{StatusTriage, StatusReady, StatusInProgress, StatusReview, StatusSomeday, StatusDone, StatusCancelled}

func (s Status) Valid() bool { return contains(Statuses, s) }

// Active reports whether the ticket is open and not parked.
func (s Status) Active() bool { return s.Open() && s != StatusSomeday }

// Open reports whether work on the ticket is still outstanding.
func (s Status) Open() bool { return s != StatusDone && s != StatusCancelled }

// Harm is what happens if the ticket is never done.
type Harm string

const (
	HarmCritical Harm = "critical" // production is broken or losing data now
	HarmMajor    Harm = "major"    // data loss, a security hole, or blocked work with no workaround
	HarmMinor    Harm = "minor"    // something is wrong and shows in normal use
	HarmNone     Harm = "none"     // nothing gets worse
)

var Harms = []Harm{HarmCritical, HarmMajor, HarmMinor, HarmNone}

func (h Harm) Valid() bool { return contains(Harms, h) }

// Source is who wanted the ticket, not who typed it in. It is empty on
// tickets from before it was recorded.
type Source string

const (
	SourceUser  Source = "user"  // the user asked for it
	SourceAgent Source = "agent" // an agent came across it
)

var Sources = []Source{SourceUser, SourceAgent}

func (s Source) Valid() bool { return contains(Sources, s) }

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
	TypeAgentIssue  Type = "agent-issue" // slowed an agent down or needed a workaround: flaky test, stale doc, awkward API
)

var Types = []Type{TypeFeature, TypeBug, TypeImprovement, TypeChore, TypeRefactor, TypeResearch, TypeDocs, TypeTest, TypeAgentIssue}

func (t Type) Valid() bool { return contains(Types, t) }

type SubtaskStatus string

const (
	SubtaskTodo       SubtaskStatus = "todo"
	SubtaskInProgress SubtaskStatus = "in-progress"
	SubtaskDone       SubtaskStatus = "done"
)

var SubtaskStatuses = []SubtaskStatus{SubtaskTodo, SubtaskInProgress, SubtaskDone}

func (s SubtaskStatus) Valid() bool { return contains(SubtaskStatuses, s) }

// Subtask is one piece of a ticket. Subtasks complete in step order: a step
// opens once every subtask in earlier steps is done, and subtasks sharing a
// step can be worked in parallel.
type Subtask struct {
	N      int           `yaml:"num" json:"n"`     // 1-based, stable once assigned
	Step   int           `yaml:"step" json:"step"` // 1-based completion order; shared = parallel
	Title  string        `yaml:"title" json:"title"`
	Status SubtaskStatus `yaml:"status" json:"status"`
	Notes  string        `yaml:"notes,omitempty" json:"notes,omitempty"`
	// Ready is derived, never stored: the subtask is todo, its step is open
	// and the ticket is not blocked.
	Ready bool `yaml:"-" json:"ready"`
}

// PR links a pull request to a ticket, optionally to one subtask. Base is the
// URL of the PR this one is stacked on (empty when it targets the main branch).
type PR struct {
	URL     string `yaml:"url" json:"url"`
	Subtask int    `yaml:"subtask,omitempty" json:"subtask,omitempty"`
	Base    string `yaml:"base,omitempty" json:"base,omitempty"`
	State   string `yaml:"state,omitempty" json:"state,omitempty"` // one of LinkedPRStates, though not enforced
}

// PRState sums up a ticket's linked PRs.
type PRState string

const (
	PRNone   PRState = "none"   // nothing linked
	PROpen   PRState = "open"   // at least one still open
	PRMerged PRState = "merged" // none open, at least one merged
	PRClosed PRState = "closed" // all closed without merging
)

// LinkedPRStates are the states one PR can have.
var LinkedPRStates = []PRState{PROpen, PRMerged, PRClosed}

var PRStates = append([]PRState{PRNone}, LinkedPRStates...)

// PRState counts a PR in any state other than merged or closed as open.
func (t *Ticket) PRState() PRState {
	if len(t.PRs) == 0 {
		return PRNone
	}
	sum := PRClosed
	for _, pr := range t.PRs {
		switch strings.ToLower(pr.State) {
		case "merged":
			sum = PRMerged
		case "closed":
		default:
			return PROpen
		}
	}
	return sum
}

type Ticket struct {
	ID      string `yaml:"id" json:"id"` // <project>-<number>
	Project string `yaml:"-" json:"project"`
	Title   string `yaml:"title" json:"title"`
	Type    Type   `yaml:"type" json:"type"`
	Status  Status `yaml:"status" json:"status"`
	Harm    Harm   `yaml:"harm" json:"harm"`
	Source  Source `yaml:"source,omitempty" json:"source,omitempty"`
	// HeldUntil keeps the ticket out of `next` until then.
	HeldUntil *time.Time `yaml:"held_until,omitempty" json:"held_until,omitempty"`
	// Area is the project's feature or module; empty means AreaGeneral.
	Area    string    `yaml:"area,omitempty" json:"area"`
	Created time.Time `yaml:"created" json:"created"`
	Updated time.Time `yaml:"updated" json:"updated"`
	// Request is the user's original words, preserved verbatim. Body is the
	// description written up (usually by an agent) after research.
	Request string `yaml:"request,omitempty" json:"request,omitempty"`
	// DependsOn lists tickets (any project) that must be done or cancelled
	// before work on this one starts.
	DependsOn []string  `yaml:"depends_on,omitempty" json:"depends_on,omitempty"`
	Subtasks  []Subtask `yaml:"subtasks,omitempty" json:"subtasks,omitempty"`
	PRs       []PR      `yaml:"prs,omitempty" json:"prs,omitempty"`
	Body      string    `yaml:"-" json:"body"`
	// BlockedBy is derived, never stored: the DependsOn tickets still open.
	BlockedBy []string `yaml:"-" json:"blocked_by,omitempty"`
	// Unblocks is derived when listing: how many active tickets wait for this one.
	Unblocks int `yaml:"-" json:"unblocks,omitempty"`
}

func (t *Ticket) Held(now time.Time) bool { return t.HeldUntil != nil && now.Before(*t.HeldUntil) }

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

// OpenStep is the lowest step that still has unfinished subtasks, or 0 when
// every subtask is done.
func (t *Ticket) OpenStep() int {
	open := 0
	for _, s := range t.Subtasks {
		if s.Status != SubtaskDone && (open == 0 || s.Step < open) {
			open = s.Step
		}
	}
	return open
}

// Waiting returns the unfinished subtasks in steps before subtask n's step,
// i.e. what n waits for.
func (t *Ticket) Waiting(n int) []Subtask {
	st := t.Subtask(n)
	if st == nil {
		return nil
	}
	var out []Subtask
	for _, s := range t.Subtasks {
		if s.Step < st.Step && s.Status != SubtaskDone {
			out = append(out, s)
		}
	}
	return out
}

// NormalizeSteps gives subtasks without a step (files from before steps
// existed) one step each after the previous subtask, renumbers the steps in
// use to 1..k, and sorts subtasks by step then number.
func (t *Ticket) NormalizeSteps() {
	prev := 0
	for i := range t.Subtasks {
		if t.Subtasks[i].Step <= 0 {
			t.Subtasks[i].Step = prev + 1
		}
		prev = t.Subtasks[i].Step
	}
	sort.SliceStable(t.Subtasks, func(i, j int) bool {
		a, b := t.Subtasks[i], t.Subtasks[j]
		if a.Step != b.Step {
			return a.Step < b.Step
		}
		return a.N < b.N
	})
	k, last := 0, -1
	for i := range t.Subtasks {
		if t.Subtasks[i].Step != last {
			last = t.Subtasks[i].Step
			k++
		}
		t.Subtasks[i].Step = k
	}
}

// MarkReady sets each subtask's derived Ready flag. Call after BlockedBy is set.
func (t *Ticket) MarkReady() {
	open := t.OpenStep()
	for i := range t.Subtasks {
		s := &t.Subtasks[i]
		s.Ready = len(t.BlockedBy) == 0 && s.Status == SubtaskTodo && s.Step == open
	}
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
	// Areas are the names a ticket's Area may take, besides AreaGeneral.
	Areas []string `yaml:"areas,omitempty" json:"areas,omitempty"`
}

// AreaGeneral is the area of a ticket that has none. It is never stored.
const AreaGeneral = "general"

// AreaOf returns the ticket's area, AreaGeneral when unset.
func (t *Ticket) AreaOf() string {
	if t.Area == "" {
		return AreaGeneral
	}
	return t.Area
}

// MarshalJSON reports an unset area as AreaGeneral, as the CLI shows it.
func (t Ticket) MarshalJSON() ([]byte, error) {
	type plain Ticket
	p := plain(t)
	p.Area = t.AreaOf()
	return json.Marshal(p)
}

// HasArea reports whether area may be used on the project's tickets.
func (p Project) HasArea(area string) bool {
	return area == AreaGeneral || contains(p.Areas, area)
}

func contains[T comparable](xs []T, x T) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
