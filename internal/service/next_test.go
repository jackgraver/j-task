package service

import (
	"slices"
	"testing"
	"time"

	"j-task/internal/model"
)

// nextSvc has one ticket per rule, filed in reverse order, all in api.
func nextSvc(t *testing.T) *Service {
	t.Helper()
	s := newSvc(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tk := range []struct {
		daysAgo int
		harm    model.Harm
		source  model.Source
		status  model.Status
	}{
		{1, model.HarmNone, model.SourceAgent, model.StatusTriage},
		{8, model.HarmMinor, model.SourceAgent, model.StatusInProgress}, // stalled
		{1, model.HarmNone, model.SourceUser, model.StatusTriage},
		{3, model.HarmNone, model.SourceUser, model.StatusReady},
		{1, model.HarmMajor, model.SourceAgent, model.StatusTriage},
		{7, model.HarmNone, model.SourceAgent, model.StatusInProgress},
		{9, model.HarmCritical, model.SourceAgent, model.StatusTriage},
	} {
		s.Now = func() time.Time { return now.AddDate(0, 0, -tk.daysAgo) }
		created, err := s.CreateTicket(CreateInput{Project: "api", Title: "x", Harm: tk.harm, Source: tk.source})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Patch(created.ID, Patch{Status: &tk.status}); err != nil {
			t.Fatal(err)
		}
	}
	s.Now = func() time.Time { return now }
	return s
}

func next(t *testing.T, s *Service) (*NextList, []string) {
	t.Helper()
	list, err := s.Next(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range list.Tickets {
		got = append(got, n.Ticket.ID)
	}
	return list, got
}

func TestNextOrder(t *testing.T) {
	list, got := next(t, nextSvc(t))
	if want := []string{"api-7", "api-5", "api-6", "api-4", "api-3", "api-2", "api-1"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	var reasons []string
	for _, n := range list.Tickets {
		reasons = append(reasons, n.Reason)
	}
	want := []string{"critical harm, triage", "major harm, triage", "started, in-progress", "you asked for it, ready",
		"you asked for it, triage", "minor harm, in-progress", "no harm, triage"}
	if !slices.Equal(reasons, want) {
		t.Errorf("got %q, want %q", reasons, want)
	}
}

func TestNextRaisesUnblockersAndHidesBlocked(t *testing.T) {
	s := nextSvc(t)
	if _, err := s.AddDependency("api-7", "api-3"); err != nil {
		t.Fatal(err)
	}
	list, got := next(t, s)
	if want := []string{"api-5", "api-6", "api-3", "api-4", "api-2", "api-1"}; !slices.Equal(got, want) || list.Blocked != 1 {
		t.Errorf("got %v with %d blocked, want %v with 1", got, list.Blocked, want)
	}
}

func TestHoldExpires(t *testing.T) {
	s := nextSvc(t)
	if _, err := s.Hold("api-7", Age(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if list, got := next(t, s); got[0] != "api-5" || list.Held != 1 {
		t.Errorf("held: got %v, %d held", got, list.Held)
	}
	now := s.Now()
	s.Now = func() time.Time { return now.Add(48 * time.Hour) }
	if list, got := next(t, s); got[0] != "api-7" || list.Held != 0 {
		t.Errorf("expired: got %v, %d held", got, list.Held)
	}
}

func TestHoldEnds(t *testing.T) {
	s := nextSvc(t)
	for status, held := range map[model.Status]bool{
		model.StatusReady: true, model.StatusInProgress: false, model.StatusSomeday: false,
	} {
		if _, err := s.Hold("api-1", DefaultHold); err != nil {
			t.Fatal(err)
		}
		tk, err := s.Patch("api-1", Patch{Status: &status})
		if err != nil || tk.Held(s.Now()) != held {
			t.Errorf("after %s: %+v, %v; want held %v", status, tk, err, held)
		}
	}
	if _, err := s.Hold("api-1", DefaultHold); err != nil {
		t.Fatal(err)
	}
	if tk, err := s.Unhold("api-1"); err != nil || tk.HeldUntil != nil {
		t.Errorf("unhold: %+v, %v", tk, err)
	}
	done := model.StatusDone
	if _, err := s.Patch("api-1", Patch{Status: &done}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Hold("api-1", DefaultHold); err == nil {
		t.Error("held a done ticket")
	}
}

func TestClassifyingIsNotProgress(t *testing.T) {
	s := nextSvc(t)
	before, err := s.GetTicket("api-2")
	if err != nil {
		t.Fatal(err)
	}
	harm, source, title := model.HarmMajor, model.SourceUser, "new"
	tk, err := s.Patch("api-2", Patch{Harm: &harm, Source: &source})
	if err != nil || !tk.Updated.Equal(before.Updated) || tk.Harm != harm || tk.Source != source {
		t.Errorf("harm and source: %+v, %v", tk, err)
	}
	if tk, err = s.Hold("api-2", DefaultHold); err != nil || !tk.Updated.Equal(before.Updated) {
		t.Errorf("hold: %+v, %v", tk, err)
	}
	if tk, err = s.Patch("api-2", Patch{Harm: &harm, Title: &title}); err != nil || !tk.Updated.Equal(s.Now()) {
		t.Errorf("with a title: %+v, %v", tk, err)
	}
}
