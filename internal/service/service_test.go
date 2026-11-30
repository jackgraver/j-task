package service

import (
	"testing"

	"j-task/internal/model"
	"j-task/internal/store"
)

func newSvc(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	s := New(st)
	if _, err := s.AddProject("api", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCreateAndRoundTrip(t *testing.T) {
	s := newSvc(t)
	tk, err := s.CreateTicket(CreateInput{Project: "api", Request: "do x\nmore detail", Body: "## Body\ntext"})
	if err != nil {
		t.Fatal(err)
	}
	if tk.ID != "api-1" || tk.Title != "do x" || tk.Status != model.StatusTriage {
		t.Fatalf("unexpected ticket %+v", tk)
	}
	got, err := s.GetTicket("api-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Request != "do x\nmore detail" || got.Body != "## Body\ntext" {
		t.Fatalf("round trip lost data: %+v", got)
	}
	t2, _ := s.CreateTicket(CreateInput{Project: "api", Title: "second"})
	if t2.ID != "api-2" {
		t.Fatalf("want api-2, got %s", t2.ID)
	}
}

func TestUnknownProject(t *testing.T) {
	s := newSvc(t)
	if _, err := s.CreateTicket(CreateInput{Project: "nope", Title: "x"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestSubtasksAndStatusPromotion(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "x"})
	_, n1, _ := s.AddSubtask("api-1", "a")
	_, n2, _ := s.AddSubtask("api-1", "b")
	if n1 != 1 || n2 != 2 {
		t.Fatalf("subtask numbers %d %d", n1, n2)
	}
	tk, err := s.SetSubtaskStatus("api-1", 1, model.SubtaskInProgress)
	if err != nil || tk.Status != model.StatusInProgress {
		t.Fatalf("expected ticket promoted, err=%v status=%v", err, tk.Status)
	}
	if _, err := s.SetSubtaskStatus("api-1", 9, model.SubtaskDone); err == nil {
		t.Fatal("expected error for missing subtask")
	}
	s.SetSubtaskStatus("api-1", 1, model.SubtaskDone)
	got, _ := s.GetTicket("api-1")
	if d, total := got.SubtaskProgress(); d != 1 || total != 2 {
		t.Fatalf("progress %d/%d", d, total)
	}
}

func TestPRStacking(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "x"})
	s.AddSubtask("api-1", "a")
	if _, err := s.AddPR("api-1", model.PR{URL: "u1", Subtask: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPR("api-1", model.PR{URL: "u2", Base: "missing"}); err == nil {
		t.Fatal("expected error for unlinked base")
	}
	s.AddPR("api-1", model.PR{URL: "u2", Base: "u1"})
	s.AddPR("api-1", model.PR{URL: "u3", Base: "u2"})
	tk, _ := s.RemovePR("api-1", "u2")
	if tk.PRs[1].URL != "u3" || tk.PRs[1].Base != "u1" {
		t.Fatalf("expected u3 restacked onto u1, got %+v", tk.PRs)
	}
}

func TestListFilterAndSort(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "low", Priority: model.PriorityLow})
	s.CreateTicket(CreateInput{Project: "api", Title: "urgent", Priority: model.PriorityUrgent})
	s.CreateTicket(CreateInput{Project: "api", Title: "done"})
	done := model.StatusDone
	s.Patch("api-3", Patch{Status: &done})
	ts, _ := s.ListTickets(Filter{})
	if len(ts) != 2 || ts[0].Title != "urgent" {
		t.Fatalf("unexpected list %v", ts)
	}
	ts, _ = s.ListTickets(Filter{AllStates: true})
	if len(ts) != 3 {
		t.Fatalf("want 3 with AllStates, got %d", len(ts))
	}
}

func TestDeleteTicketAndSubtask(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "x"})
	s.AddSubtask("api-1", "a")
	s.AddSubtask("api-1", "b")
	s.AddPR("api-1", model.PR{URL: "u1", Subtask: 1})
	tk, err := s.RemoveSubtask("api-1", 1)
	if err != nil || len(tk.Subtasks) != 1 || tk.Subtasks[0].N != 2 || tk.PRs[0].Subtask != 0 {
		t.Fatalf("remove subtask: %v %+v", err, tk)
	}
	if _, err := s.RemoveSubtask("api-1", 1); err == nil {
		t.Fatal("expected error removing missing subtask")
	}
	if err := s.DeleteTicket("api-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTicket("api-1"); err == nil {
		t.Fatal("ticket should be gone")
	}
	if err := s.DeleteTicket("api-1"); err == nil {
		t.Fatal("expected error deleting missing ticket")
	}
	// numbers of deleted tickets are never reused
	n, _ := s.CreateTicket(CreateInput{Project: "api", Title: "y"})
	if n.ID != "api-2" {
		t.Fatalf("got %s", n.ID)
	}
}

func TestFind(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "Rate limiting", Body: "uses redis"})
	s.CreateTicket(CreateInput{Project: "api", Title: "Login bug", Request: "rate of failures is high"})
	s.CreateTicket(CreateInput{Project: "api", Title: "Unrelated"})
	ts, err := s.Find("RATE", Filter{})
	if err != nil || len(ts) != 2 || ts[0].ID != "api-1" {
		t.Fatalf("title match should rank first: %v %v", err, ts)
	}
	if ts, _ = s.Find("rate redis", Filter{}); len(ts) != 1 || ts[0].ID != "api-1" {
		t.Fatalf("all words must match: %v", ts)
	}
	if ts, _ = s.Find("nothing here", Filter{}); len(ts) != 0 {
		t.Fatalf("expected no match, got %v", ts)
	}
	if _, err := s.Find("  ", Filter{}); err == nil {
		t.Fatal("expected error for empty query")
	}
}
