package service

import (
	"slices"
	"testing"
	"time"

	"j-task/internal/model"
)

func parseMatch[T ~string](t *testing.T, s string) Match[T] {
	t.Helper()
	var m Match[T]
	if err := m.UnmarshalText([]byte(s)); err != nil {
		t.Fatal(err)
	}
	return m
}

func querySvc(t *testing.T) *Service {
	t.Helper()
	s := newSvc(t)
	if _, err := s.AddProject("web", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tk := range []struct {
		daysAgo  int
		project  string
		typ      model.Type
		priority model.Priority
		status   model.Status
		prs      []string
	}{
		{40, "api", model.TypeBug, model.PriorityLow, model.StatusTriage, nil},
		{20, "api", model.TypeFeature, model.PriorityHigh, model.StatusReview, []string{"merged", "open"}},
		{10, "web", model.TypeBug, model.PriorityMedium, model.StatusReview, []string{"closed", "Merged"}},
		{1, "api", model.TypeChore, model.PriorityUrgent, model.StatusDone, []string{"closed"}},
	} {
		s.Now = func() time.Time { return now.AddDate(0, 0, -tk.daysAgo) }
		created, err := s.CreateTicket(CreateInput{Project: tk.project, Title: "x", Type: tk.typ, Priority: tk.priority})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Patch(created.ID, Patch{Status: &tk.status}); err != nil {
			t.Fatal(err)
		}
		for i, state := range tk.prs {
			if _, err := s.AddPR(created.ID, model.PR{URL: string(rune('a' + i)), State: state}); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.Now = func() time.Time { return now }
	return s
}

func TestListFiltersAndSorts(t *testing.T) {
	s := querySvc(t)
	const day = Age(24 * time.Hour)
	for name, tc := range map[string]struct {
		f    Filter
		want []string
	}{
		"default":            {Filter{}, []string{"api-2", "web-1", "api-1"}},
		"status list":        {Filter{Status: parseMatch[model.Status](t, "triage,done")}, []string{"api-3", "api-1"}},
		"exclusion is open":  {Filter{Status: parseMatch[model.Status](t, "!triage")}, []string{"api-2", "web-1"}},
		"exclusion with all": {Filter{Status: parseMatch[model.Status](t, "!triage"), AllStates: true}, []string{"api-3", "api-2", "web-1"}},
		"filters combine":    {Filter{Type: Only(model.TypeBug), Priority: parseMatch[model.Priority](t, "!low")}, []string{"web-1"}},
		"project exclusion":  {Filter{Project: parseMatch[string](t, "!web")}, []string{"api-2", "api-1"}},
		"pr none":            {Filter{PR: Only(model.PRNone)}, []string{"api-1"}},
		"pr open":            {Filter{PR: Only(model.PROpen)}, []string{"api-2"}},
		"pr merged":          {Filter{PR: Only(model.PRMerged)}, []string{"web-1"}},
		"pr closed":          {Filter{PR: Only(model.PRClosed), AllStates: true}, []string{"api-3"}},
		"since":              {Filter{Since: 20 * day}, []string{"api-2", "web-1"}},
		"stale":              {Filter{Stale: 20 * day}, []string{"api-2", "api-1"}},
		"by updated":         {Filter{Sort: SortUpdated}, []string{"web-1", "api-2", "api-1"}},
		"by created, oldest": {Filter{Sort: SortCreated, Reverse: true}, []string{"api-1", "api-2", "web-1"}},
		"by status":          {Filter{Sort: SortStatus, AllStates: true}, []string{"api-2", "web-1", "api-1", "api-3"}},
		"reverse keeps ties": {Filter{Sort: SortStatus, Reverse: true}, []string{"api-1", "api-2", "web-1"}},
		"by id":              {Filter{Sort: SortID}, []string{"api-1", "api-2", "web-1"}},
	} {
		got, err := s.ListTickets(tc.f)
		if err != nil || !slices.Equal(ids(got), tc.want) {
			t.Errorf("%s: got %v, %v; want %v", name, ids(got), err, tc.want)
		}
	}
}

func TestSomedayIsHiddenUnlessAskedFor(t *testing.T) {
	s := querySvc(t)
	someday := model.StatusSomeday
	if _, err := s.Patch("api-2", Patch{Status: &someday}); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		f    Filter
		want []string
	}{
		"default":         {Filter{}, []string{"web-1", "api-1"}},
		"exclusion":       {Filter{Status: parseMatch[model.Status](t, "!triage")}, []string{"web-1"}},
		"named":           {Filter{Status: Only(someday)}, []string{"api-2"}},
		"included":        {Filter{Someday: true}, []string{"api-2", "web-1", "api-1"}},
		"all":             {Filter{AllStates: true}, []string{"api-3", "api-2", "web-1", "api-1"}},
		"all but someday": {Filter{Status: parseMatch[model.Status](t, "!someday"), AllStates: true}, []string{"api-3", "web-1", "api-1"}},
	} {
		got, err := s.ListTickets(tc.f)
		if err != nil || !slices.Equal(ids(got), tc.want) {
			t.Errorf("%s: got %v, %v; want %v", name, ids(got), err, tc.want)
		}
	}
	if _, err := s.AddDependency("web-1", "api-2"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListTickets(Filter{Blocked: true}); err != nil || !slices.Equal(ids(got), []string{"web-1"}) {
		t.Errorf("a someday ticket doesn't block: got %v, %v", ids(got), err)
	}
}

func TestStartingASubtaskRevivesASomedayTicket(t *testing.T) {
	s := querySvc(t)
	if _, _, err := s.AddSubtask("api-1", "step", 0); err != nil {
		t.Fatal(err)
	}
	someday := model.StatusSomeday
	if _, err := s.Patch("api-1", Patch{Status: &someday}); err != nil {
		t.Fatal(err)
	}
	tk, err := s.SetSubtaskStatus("api-1", 1, model.SubtaskInProgress, false)
	if err != nil || tk.Status != model.StatusInProgress {
		t.Errorf("got %+v, %v", tk, err)
	}
}

func TestListBlocked(t *testing.T) {
	s := querySvc(t)
	if _, err := s.AddDependency("api-1", "web-1"); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListTickets(Filter{Blocked: true, Project: Only("api")})
	if err != nil || !slices.Equal(ids(got), []string{"api-1"}) {
		t.Errorf("got %v, %v", ids(got), err)
	}
}

func TestGroupTickets(t *testing.T) {
	s := querySvc(t)
	ts, err := s.ListTickets(Filter{AllStates: true})
	if err != nil {
		t.Fatal(err)
	}
	for by, want := range map[GroupKey][]string{
		GroupStatus:   {"review", "triage", "done"},
		GroupPriority: {"urgent", "high", "medium", "low"},
		GroupType:     {"feature", "bug", "chore"},
		GroupArea:     {"api/general", "web/general"},
		GroupProject:  {"api", "web"},
	} {
		var names []string
		for _, g := range GroupTickets(ts, by) {
			names = append(names, g.Name)
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s: got %v, want %v", by, names, want)
		}
	}
}

func TestAge(t *testing.T) {
	var a Age
	for in, want := range map[string]time.Duration{"12h": 12 * time.Hour, "7d": 168 * time.Hour, "2w": 336 * time.Hour} {
		if err := a.UnmarshalText([]byte(in)); err != nil || time.Duration(a) != want {
			t.Errorf("%s: %v, %v", in, time.Duration(a), err)
		}
	}
	for _, in := range []string{"", "d", "7", "-1d", "0d", "5m", "99999999999999d"} {
		if a.UnmarshalText([]byte(in)) == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}
