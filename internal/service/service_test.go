package service

import (
	"fmt"
	"strings"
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
	_, n1, _ := s.AddSubtask("api-1", "a", 0)
	_, n2, _ := s.AddSubtask("api-1", "b", 0)
	if n1 != 1 || n2 != 2 {
		t.Fatalf("subtask numbers %d %d", n1, n2)
	}
	tk, err := s.SetSubtaskStatus("api-1", 1, model.SubtaskInProgress, false)
	if err != nil || tk.Status != model.StatusInProgress {
		t.Fatalf("expected ticket promoted, err=%v status=%v", err, tk.Status)
	}
	if _, err := s.SetSubtaskStatus("api-1", 9, model.SubtaskDone, false); err == nil {
		t.Fatal("expected error for missing subtask")
	}
	s.SetSubtaskStatus("api-1", 1, model.SubtaskDone, false)
	got, _ := s.GetTicket("api-1")
	if d, total := got.SubtaskProgress(); d != 1 || total != 2 {
		t.Fatalf("progress %d/%d", d, total)
	}
}

func TestPRStacking(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "x"})
	s.AddSubtask("api-1", "a", 0)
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
	s.AddSubtask("api-1", "a", 0)
	s.AddSubtask("api-1", "b", 0)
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

func TestStepsOrderAndParallel(t *testing.T) {
	s := newSvc(t)
	s.CreateTicket(CreateInput{Project: "api", Title: "x"})
	s.AddSubtask("api-1", "schema", 0)        // .1 step 1
	s.AddSubtask("api-1", "endpoint", 0)      // .2 step 2
	s.AddSubtask("api-1", "cli", 2)           // .3 step 2, parallel with .2
	s.AddSubtask("api-1", "docs", 0)          // .4 step 3
	tk, _, _ := s.AddSubtask("api-1", "x", 9) // past the end: new last step
	if got := tk.Subtask(5).Step; got != 4 {
		t.Fatalf("step past the end should be 4, got %d", got)
	}
	if !tk.Subtask(1).Ready || tk.Subtask(2).Ready {
		t.Fatalf("only step 1 should be ready: %+v", tk.Subtasks)
	}
	if _, err := s.SetSubtaskStatus("api-1", 2, model.SubtaskInProgress, false); err == nil {
		t.Fatal("starting step 2 before step 1 is done should fail")
	}
	if _, err := s.SetSubtaskStatus("api-1", 4, model.SubtaskDone, false); err == nil {
		t.Fatal("finishing step 3 early should fail")
	}
	if _, err := s.SetSubtaskStatus("api-1", 2, model.SubtaskInProgress, true); err != nil {
		t.Fatalf("--force should override: %v", err)
	}
	s.SetSubtaskStatus("api-1", 2, model.SubtaskTodo, false)
	s.SetSubtaskStatus("api-1", 1, model.SubtaskDone, false)
	tk, err := s.GetTicket("api-1")
	if err != nil || !tk.Subtask(2).Ready || !tk.Subtask(3).Ready || tk.Subtask(4).Ready {
		t.Fatalf("step 2 (.2 and .3) should be ready in parallel: %v %+v", err, tk.Subtasks)
	}
	// moving .1 (done) into step 3 empties step 1; steps renumber to 1..k
	tk, _ = s.SetSubtaskStep("api-1", 1, 3)
	var order []int
	for _, st := range tk.Subtasks {
		order = append(order, st.N*10+st.Step)
	}
	if fmt.Sprint(order) != "[21 31 12 42 53]" {
		t.Fatalf("order (n*10+step) = %v", order)
	}
	// removing the only subtask of a step closes the gap
	tk, _ = s.RemoveSubtask("api-1", 5)
	tk, _ = s.SetSubtaskStep("api-1", 4, 1)
	if tk.Subtask(4).Step != 1 || tk.Subtask(1).Step != 2 {
		t.Fatalf("after moves: %+v", tk.Subtasks)
	}
}

func TestLegacySubtasksAreSequential(t *testing.T) {
	tk := &model.Ticket{Subtasks: []model.Subtask{{N: 1}, {N: 2}, {N: 3}}}
	tk.NormalizeSteps()
	for i, st := range tk.Subtasks {
		if st.Step != i+1 {
			t.Fatalf("legacy subtask %d got step %d", st.N, st.Step)
		}
	}
}

func TestDependencies(t *testing.T) {
	s := newSvc(t)
	s.AddProject("web", t.TempDir())
	s.CreateTicket(CreateInput{Project: "api", Title: "a"})
	s.CreateTicket(CreateInput{Project: "web", Title: "w"})
	s.CreateTicket(CreateInput{Project: "api", Title: "b"})
	s.AddSubtask("api-1", "step", 0)
	if _, err := s.AddDependency("api-1", "web-1"); err != nil {
		t.Fatal(err)
	}
	s.AddDependency("web-1", "api-2")
	if _, err := s.AddDependency("api-2", "api-1"); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
	for _, bad := range []string{"api-1", "api-9"} {
		if _, err := s.AddDependency("api-1", bad); err == nil {
			t.Fatalf("expected error depending on %s", bad)
		}
	}
	tk, _ := s.GetTicket("api-1")
	if fmt.Sprint(tk.BlockedBy) != "[web-1]" || tk.Subtask(1).Ready {
		t.Fatalf("api-1 should be blocked by web-1: %+v", tk)
	}
	if _, err := s.SetSubtaskStatus("api-1", 1, model.SubtaskInProgress, false); err == nil {
		t.Fatal("starting a subtask of a blocked ticket should fail")
	}
	ts, _ := s.ListTickets(Filter{Ready: true})
	if len(ts) != 1 || ts[0].ID != "api-2" {
		t.Fatalf("--ready should leave only api-2: %v", ts)
	}
	done := model.StatusCancelled
	s.Patch("web-1", Patch{Status: &done})
	if tk, _ = s.GetTicket("api-1"); len(tk.BlockedBy) != 0 || !tk.Subtask(1).Ready {
		t.Fatalf("closing web-1 should unblock api-1: %+v", tk)
	}
	if err := s.DeleteTicket("web-1"); err != nil {
		t.Fatal(err)
	}
	if tk, _ = s.GetTicket("api-1"); len(tk.DependsOn) != 0 {
		t.Fatalf("deleting web-1 should drop the dependency: %v", tk.DependsOn)
	}
	if _, err := s.RemoveDependency("api-1", "web-1"); err == nil {
		t.Fatal("expected error removing a missing dependency")
	}
}
