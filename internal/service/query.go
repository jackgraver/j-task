package service

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"j-task/internal/model"
)

// Match selects values: any of Any (empty: every value) except those in Not.
type Match[T ~string] struct{ Any, Not []T }

func Only[T ~string](values ...T) Match[T] { return Match[T]{Any: values} }

func (m Match[T]) Has(v T) bool {
	return (len(m.Any) == 0 || slices.Contains(m.Any, v)) && !slices.Contains(m.Not, v)
}

// UnmarshalText reads a comma-separated list in which "!" excludes a value:
// "review,ready", "!triage".
func (m *Match[T]) UnmarshalText(text []byte) error {
	var parsed Match[T]
	for item := range strings.SplitSeq(string(text), ",") {
		name, exclude := strings.CutPrefix(strings.TrimSpace(item), "!")
		if name == "" {
			return errors.New(`want a comma-separated list, with "!" to exclude a value`)
		}
		v := T(name)
		if err := checkChoice(v); err != nil {
			return err
		}
		if exclude {
			parsed.Not = append(parsed.Not, v)
		} else {
			parsed.Any = append(parsed.Any, v)
		}
	}
	*m = parsed
	return nil
}

func (Match[T]) Choices() []string { return Choices[T]() }

// Choices are the values of a type with a fixed set. Plain strings (projects,
// areas) have none; ListTickets checks those against the store.
func Choices[T ~string]() []string {
	switch any(T("")).(type) {
	case model.Status:
		return Strings(model.Statuses)
	case model.Type:
		return Strings(model.Types)
	case model.Harm:
		return Strings(model.Harms)
	case model.Source:
		return Strings(model.Sources)
	case model.PRState:
		return Strings(model.PRStates)
	case SortKey:
		return Strings(SortKeys)
	case GroupKey:
		return Strings(GroupKeys)
	}
	return nil
}

func checkChoice[T ~string](v T) error {
	choices := Choices[T]()
	if choices != nil && !slices.Contains(choices, string(v)) {
		return fmt.Errorf("unknown value %q (one of %s)", v, strings.Join(choices, ", "))
	}
	return nil
}

func Strings[T ~string](xs []T) []string {
	ss := make([]string, len(xs))
	for i, x := range xs {
		ss[i] = string(x)
	}
	return ss
}

// Age is a duration written in hours, days or weeks: "12h", "7d", "2w".
type Age time.Duration

func (a *Age) UnmarshalText(text []byte) error {
	errWant := errors.New("want an age like 12h, 7d or 2w")
	s := string(text)
	if s == "" {
		return errWant
	}
	units := map[byte]time.Duration{'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}
	unit, known := units[s[len(s)-1]]
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 64)
	if !known || err != nil || n <= 0 || n > math.MaxInt64/int64(unit) {
		return errWant
	}
	*a = Age(time.Duration(n) * unit)
	return nil
}

// SortKey is an order for tickets. Ties go in the
// order of `next`.
type SortKey string

const (
	SortNext    SortKey = "next"    // what to do first, see nextRule
	SortUpdated SortKey = "updated" // newest first
	SortCreated SortKey = "created" // newest first
	SortStatus  SortKey = "status"  // closest to finished first, closed last
	SortID      SortKey = "id"      // by project, then number
)

var SortKeys = []SortKey{SortNext, SortUpdated, SortCreated, SortStatus, SortID}

func (k *SortKey) UnmarshalText(text []byte) error {
	*k = SortKey(text)
	return checkChoice(*k)
}

func (SortKey) Choices() []string { return Choices[SortKey]() }

var statusOrder = []model.Status{model.StatusReview, model.StatusInProgress, model.StatusReady,
	model.StatusTriage, model.StatusSomeday, model.StatusDone, model.StatusCancelled}

func compareIn[T comparable](order []T, a, b T) int {
	return cmp.Compare(slices.Index(order, a), slices.Index(order, b))
}

func (k SortKey) compare(a, b *model.Ticket, now time.Time) int {
	switch k {
	case SortUpdated:
		return b.Updated.Compare(a.Updated)
	case SortCreated:
		return b.Created.Compare(a.Created)
	case SortStatus:
		return compareIn(statusOrder, a.Status, b.Status)
	case SortID:
		_, m, _ := model.ParseID(a.ID)
		_, n, _ := model.ParseID(b.ID)
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(m, n))
	default:
		return compareNext(a, b, now)
	}
}

func sortTickets(ts []*model.Ticket, by SortKey, reverse bool, now time.Time) {
	slices.SortStableFunc(ts, func(a, b *model.Ticket) int {
		order := by.compare(a, b, now)
		if reverse {
			order = -order
		}
		return cmp.Or(order, compareNext(a, b, now))
	})
}

type GroupKey string

const (
	GroupStatus  GroupKey = "status"
	GroupHarm    GroupKey = "harm"
	GroupType    GroupKey = "type"
	GroupArea    GroupKey = "area"
	GroupProject GroupKey = "project"
)

var GroupKeys = []GroupKey{GroupStatus, GroupHarm, GroupType, GroupArea, GroupProject}

func (k *GroupKey) UnmarshalText(text []byte) error {
	*k = GroupKey(text)
	return checkChoice(*k)
}

func (GroupKey) Choices() []string { return Choices[GroupKey]() }

func (k GroupKey) name(t *model.Ticket) string {
	switch k {
	case GroupStatus:
		return string(t.Status)
	case GroupHarm:
		return string(t.Harm)
	case GroupType:
		return string(t.Type)
	case GroupArea:
		return t.Project + "/" + t.AreaOf()
	default:
		return t.Project
	}
}

func (k GroupKey) compare(a, b *model.Ticket) int {
	switch k {
	case GroupStatus:
		return compareIn(statusOrder, a.Status, b.Status)
	case GroupHarm:
		return compareIn(model.Harms, a.Harm, b.Harm)
	case GroupType:
		return compareIn(model.Types, a.Type, b.Type)
	default:
		return cmp.Compare(k.name(a), k.name(b))
	}
}

type TicketGroup struct {
	Name    string
	Tickets []*model.Ticket
}

// GroupTickets splits ts into groups, keeping the order of ts within each.
func GroupTickets(ts []*model.Ticket, by GroupKey) []TicketGroup {
	sorted := slices.Clone(ts)
	slices.SortStableFunc(sorted, by.compare)
	var groups []TicketGroup
	for _, t := range sorted {
		name := by.name(t)
		if len(groups) == 0 || groups[len(groups)-1].Name != name {
			groups = append(groups, TicketGroup{Name: name})
		}
		g := &groups[len(groups)-1]
		g.Tickets = append(g.Tickets, t)
	}
	return groups
}

// Filter picks and orders tickets. The zero value is every open ticket that
// isn't parked as someday, in the order of `next`.
type Filter struct {
	Project   Match[string]
	Status    Match[model.Status]
	Type      Match[model.Type]
	Harm      Match[model.Harm]
	Source    Match[model.Source]
	Area      Match[string] // "general" matches tickets with no area
	PR        Match[model.PRState]
	Words     string // every word must appear, as in Find
	AllStates bool   // include someday/done/cancelled when Status names no value to include
	Someday   bool   // include someday, likewise
	Ready     bool   // hide tickets blocked by open dependencies
	Blocked   bool
	Since     Age // updated within this long; 0: any
	Stale     Age // not updated for this long; 0: any
	Sort      SortKey
	Reverse   bool
}

func (f Filter) hasStatus(s model.Status) bool {
	if !f.Status.Has(s) {
		return false
	}
	if f.AllStates || len(f.Status.Any) > 0 {
		return true
	}
	return s.Active() || f.Someday && s == model.StatusSomeday
}

func (f Filter) has(t *model.Ticket, now time.Time) bool {
	blocked := len(t.BlockedBy) > 0
	idle := Age(now.Sub(t.Updated))
	return f.Project.Has(t.Project) &&
		f.hasStatus(t.Status) &&
		f.Type.Has(t.Type) &&
		f.Harm.Has(t.Harm) &&
		f.Source.Has(t.Source) &&
		f.Area.Has(t.AreaOf()) &&
		f.PR.Has(t.PRState()) &&
		!(f.Ready && blocked) &&
		!(f.Blocked && !blocked) &&
		(f.Since == 0 || idle <= f.Since) &&
		(f.Stale == 0 || idle >= f.Stale) &&
		matchScore(t, searchWords(f.Words)) >= 0
}

// checkNames rejects projects and areas that nothing uses, so a typo isn't
// mistaken for an empty result.
func (s *Service) checkNames(f Filter, ts []*model.Ticket) error {
	registered, err := s.Store.Projects()
	if err != nil {
		return err
	}
	var projects []string
	areas := []string{model.AreaGeneral}
	for _, p := range registered {
		projects = append(projects, p.Name)
		if f.Project.Has(p.Name) {
			areas = append(areas, p.Areas...)
		}
	}
	// Tickets can outlive the registration of their project or area.
	for _, t := range ts {
		projects = append(projects, t.Project)
		if f.Project.Has(t.Project) {
			areas = append(areas, t.AreaOf())
		}
	}
	if err := checkKnown("project", f.Project, projects); err != nil {
		return err
	}
	return checkKnown("area", f.Area, areas)
}

func checkKnown(kind string, m Match[string], known []string) error {
	slices.Sort(known)
	known = slices.Compact(known)
	for _, v := range slices.Concat(m.Any, m.Not) {
		if !slices.Contains(known, v) {
			return fmt.Errorf("unknown %s %q (known: %s)", kind, v, strings.Join(known, ", "))
		}
	}
	return nil
}

func (s *Service) ListTickets(f Filter) ([]*model.Ticket, error) {
	ts, err := s.Store.ListTickets("")
	if err != nil {
		return nil, err
	}
	if err := s.checkNames(f, ts); err != nil {
		return nil, err
	}
	known := make(map[string]*model.Ticket, len(ts))
	for _, t := range ts {
		known[t.ID] = t
	}
	countUnblocks(ts, known)
	get := s.lookup(known)
	now := s.Now()
	var out []*model.Ticket
	for _, t := range ts {
		if err := s.annotate(t, get); err != nil {
			return nil, err
		}
		if f.has(t, now) {
			out = append(out, t)
		}
	}
	sortTickets(out, f.Sort, f.Reverse, now)
	return out, nil
}

// Find returns tickets matching every word of query (case-insensitive) in the
// title, area, original request or description, best matches first: words
// found in the title rank above words found only elsewhere.
func (s *Service) Find(query string, f Filter) ([]*model.Ticket, error) {
	words := searchWords(query)
	if len(words) == 0 {
		return nil, fmt.Errorf("find needs at least one word")
	}
	f.Words = query
	ts, err := s.ListTickets(f)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(ts, func(a, b *model.Ticket) int {
		return cmp.Compare(matchScore(b, words), matchScore(a, words))
	})
	return ts, nil
}

func searchWords(query string) []string { return strings.Fields(strings.ToLower(query)) }

// matchScore rates how well t matches the lowercase words, or is -1 when one
// of them is missing.
func matchScore(t *model.Ticket, words []string) int {
	if len(words) == 0 {
		return 0
	}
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
			return -1
		}
	}
	return score
}
