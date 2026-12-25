package service

import (
	"strings"
	"testing"

	"j-task/internal/model"
)

func TestAreaValidationAndGeneral(t *testing.T) {
	s := newSvc(t)
	if _, err := s.CreateTicket(CreateInput{Project: "api", Title: "x", Area: "gym"}); err == nil ||
		!strings.Contains(err.Error(), "known: general") {
		t.Fatalf("unknown area should be refused with the known list, got %v", err)
	}
	if err := s.AddArea("api", "gym"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Gym", "general", "a b", ""} {
		if err := s.AddArea("api", bad); err == nil {
			t.Errorf("AddArea(%q) should fail", bad)
		}
	}
	if err := s.AddArea("api", "gym"); err == nil {
		t.Error("duplicate area should fail")
	}
	tk, err := s.CreateTicket(CreateInput{Project: "api", Title: "x", Area: "gym"})
	if err != nil || tk.Area != "gym" {
		t.Fatalf("got %+v %v", tk, err)
	}
	g, _ := s.CreateTicket(CreateInput{Project: "api", Title: "y", Area: model.AreaGeneral})
	if g.Area != "" || g.AreaOf() != model.AreaGeneral {
		t.Fatalf("general should be stored empty, got %q", g.Area)
	}
	clear := model.AreaGeneral
	if tk, err = s.Patch("api-1", Patch{Area: &clear}); err != nil || tk.Area != "" {
		t.Fatalf("clearing area: %+v %v", tk, err)
	}
	bad := "diet"
	if _, err := s.Patch("api-1", Patch{Area: &bad}); err == nil {
		t.Fatal("patching to an unknown area should fail")
	}
}

func TestListAndFindByArea(t *testing.T) {
	s := newSvc(t)
	s.AddArea("api", "diet")
	s.CreateTicket(CreateInput{Project: "api", Title: "meal planner", Area: "diet"})
	s.CreateTicket(CreateInput{Project: "api", Title: "login page"})
	got, _ := s.ListTickets(Filter{Area: Only("diet")})
	if len(got) != 1 || got[0].ID != "api-1" {
		t.Fatalf("diet filter: %v", ids(got))
	}
	got, _ = s.ListTickets(Filter{Area: Only(model.AreaGeneral)})
	if len(got) != 1 || got[0].ID != "api-2" {
		t.Fatalf("general filter: %v", ids(got))
	}
	got, _ = s.Find("diet planner", Filter{})
	if len(got) != 1 || got[0].ID != "api-1" {
		t.Fatalf("find by area word: %v", ids(got))
	}
}

func TestRemoveAreaAndCounts(t *testing.T) {
	s := newSvc(t)
	s.AddArea("api", "gym")
	s.AddArea("api", "diet")
	s.CreateTicket(CreateInput{Project: "api", Title: "a", Area: "gym"})
	s.CreateTicket(CreateInput{Project: "api", Title: "b", Area: "gym"})
	s.CreateTicket(CreateInput{Project: "api", Title: "c"})
	done := model.StatusDone
	s.Patch("api-2", Patch{Status: &done})

	counts, err := s.Areas("api")
	if err != nil {
		t.Fatal(err)
	}
	want := []AreaCount{{"general", 1}, {"diet", 0}, {"gym", 1}}
	if len(counts) != len(want) {
		t.Fatalf("got %v", counts)
	}
	for i := range want {
		if counts[i] != want[i] {
			t.Fatalf("got %v, want %v", counts, want)
		}
	}

	if err := s.RemoveArea("api", "gym", false); err == nil || !strings.Contains(err.Error(), "api-1, api-2") {
		t.Fatalf("removing a used area should list its tickets, got %v", err)
	}
	if err := s.RemoveArea("api", "gym", true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"api-1", "api-2"} {
		if tk, _ := s.GetTicket(id); tk.Area != "" {
			t.Errorf("%s should be general after forced remove, got %q", id, tk.Area)
		}
	}
	if err := s.RemoveArea("api", "diet", false); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveArea("api", "general", true); err == nil {
		t.Error("general can't be removed")
	}
}

func ids(ts []*model.Ticket) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
