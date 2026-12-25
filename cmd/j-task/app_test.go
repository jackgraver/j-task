package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"j-task/internal/model"
)

// run runs j-task with args against the J_TASK_HOME newHome set.
func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	app, err := newApp(strings.NewReader("from stdin"))
	if err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	app.Stdout, app.Stderr = &out, &errs
	code = app.Run(args)
	return out.String(), errs.String(), code
}

func runOK(t *testing.T, args ...string) string {
	t.Helper()
	stdout, stderr, code := run(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("%q: exit %d, stderr %q", args, code, stderr)
	}
	return stdout
}

// newHome points j-task at an empty data directory with one project, api.
func newHome(t *testing.T) {
	t.Helper()
	t.Setenv("J_TASK_HOME", filepath.Join(t.TempDir(), "home"))
	t.Setenv("J_TASK_NO_GIT", "1")
	t.Setenv("OPENCODE_SESSION_ID", "")
	runOK(t, "project", "add", "api", t.TempDir())
}

func show(t *testing.T, id string) model.Ticket {
	t.Helper()
	var ticket model.Ticket
	if err := json.Unmarshal([]byte(runOK(t, "show", id, "--json")), &ticket); err != nil {
		t.Fatal(err)
	}
	return ticket
}

func TestCommandTableIsValid(t *testing.T) {
	app, err := newApp(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Check(); err != nil {
		t.Error(err)
	}
}

func TestHelpAndUsageErrorsDoNotTouchTheData(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("J_TASK_HOME", home)
	t.Setenv("J_TASK_NO_GIT", "1")
	for _, tc := range []struct {
		args string
		code int
		want string // in stdout for exit 0, else in stderr
	}{
		{"new -h", 0, "Usage: j-task new <request>... [flags]"},
		{"rm -h", 0, "Usage: j-task rm <id>"},
		{"project area add -h", 0, "Usage: j-task project area add <area>... [flags]"},
		{"--version", 0, "\n"},
		{"project ls bogus extra", 2, `unexpected argument "bogus"`},
		{"ls --status reviw", 2, "one of triage, ready, in-progress"},
		{"ls --type bug,", 2, "comma-separated list"},
		{"ls --sort size", 2, "one of priority, updated"},
		{"ls --since 7x", 2, "want an age like"},
		{"ls --stale 0d", 2, "want an age like"},
		{"new", 2, "usage: j-task new <request>..."},
		{"show api-1 --jsn", 2, "did you mean --json?"},
		{"area ls", 2, `did you mean "project area ls"?`},
	} {
		stdout, stderr, code := run(t, strings.Fields(tc.args)...)
		got, other := stdout, stderr
		if tc.code != 0 {
			got, other = stderr, stdout
		}
		if code != tc.code || !strings.Contains(got, tc.want) || other != "" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want exit %d with %q", tc.args, code, stdout, stderr, tc.code, tc.want)
		}
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("the data directory was created: %v", err)
	}
}

func TestTextThatLooksLikeFlags(t *testing.T) {
	newHome(t)
	runOK(t, "new", "-p", "api", "--", "fix", "the", "--force", "flag")
	runOK(t, "sub", "add", "api-1", "a step")
	runOK(t, "sub", "note", "api-1.1", "try", "--force", "-h")
	ticket := show(t, "api-1")
	if ticket.Request != "fix the --force flag" || ticket.Subtasks[0].Notes != "try --force -h" {
		t.Errorf("request %q, note %q", ticket.Request, ticket.Subtasks[0].Notes)
	}
}

func TestEditChangesOnlyTheFlagsGiven(t *testing.T) {
	newHome(t)
	runOK(t, "new", "old title", "-p", "api", "--type", "bug", "--priority", "high", "--body", "old body")
	runOK(t, "edit", "api-1", "--title", "new title")
	got := show(t, "api-1")
	if got.Title != "new title" || got.Type != "bug" || got.Priority != "high" || got.Body != "old body" {
		t.Errorf("got %+v", got)
	}
	runOK(t, "edit", "api-1", "--body-file", "-")
	if got := show(t, "api-1"); got.Body != "from stdin" || got.Title != "new title" {
		t.Errorf("got %+v", got)
	}
	if _, stderr, code := run(t, "edit", "api-1"); code != 2 || !strings.Contains(stderr, "nothing to change") {
		t.Errorf("no flags: exit %d, %q", code, stderr)
	}
	if _, stderr, code := run(t, "edit", "api-1", "--title", ""); code != 1 || !strings.Contains(stderr, "title cannot be empty") {
		t.Errorf("an empty title was given, so it should be refused: exit %d, %q", code, stderr)
	}
}

func TestAliases(t *testing.T) {
	newHome(t)
	runOK(t, "project", "areas", "add", "gym", "-p", "api")
	if out := runOK(t, "project", "area", "list", "-p", "api"); !strings.Contains(out, "gym") {
		t.Errorf("area list: %q", out)
	}
	if out := runOK(t, "project", "list"); !strings.Contains(out, "areas: gym") {
		t.Errorf("project list: %q", out)
	}
	runOK(t, "new", "something", "-p", "api")
	if out := runOK(t, "list"); !strings.Contains(out, "api-1") {
		t.Errorf("list: %q", out)
	}
	runOK(t, "delete", "api-1")
	if out := runOK(t, "ls"); out != "no tickets\n" {
		t.Errorf("after delete: %q", out)
	}
}

func TestLsOutput(t *testing.T) {
	newHome(t)
	runOK(t, "new", "fix the picker", "-p", "api", "--type", "bug", "--priority", "high")
	runOK(t, "new", "add a page", "-p", "api", "--type", "feature")
	runOK(t, "new", "add another page", "-p", "api", "--type", "feature")

	out := runOK(t, "ls", "--group", "type", "-n", "1")
	for _, want := range []string{"\nfeature (2)\n", "\n+1 more (raise -n)\n", "\nbug (1)\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("grouped output lacks %q:\n%s", want, out)
		}
	}
	if out := runOK(t, "ls", "PICKER"); !strings.Contains(out, "api-1") || strings.Contains(out, "api-2") {
		t.Errorf("ls <words>:\n%s", out)
	}

	var got []model.Ticket
	if err := json.Unmarshal([]byte(runOK(t, "ls", "--json", "--sort", "id", "-r", "-n", "2")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "api-3" || got[1].ID != "api-2" {
		t.Errorf("ls --json --sort id -r -n 2: %+v", got)
	}
	if out := runOK(t, "ls", "--json", "nothing"); out != "[]\n" {
		t.Errorf("empty JSON: %q", out)
	}

	for _, args := range []string{"--ready --blocked", "--json --group type", "-n -1"} {
		if _, _, code := run(t, append([]string{"ls"}, strings.Fields(args)...)...); code != 2 {
			t.Errorf("ls %s: exit %d, want 2", args, code)
		}
	}
	for _, args := range []string{"-p apu", "--area gmy"} {
		_, stderr, code := run(t, append([]string{"ls"}, strings.Fields(args)...)...)
		if code != 1 || !strings.Contains(stderr, "known: ") {
			t.Errorf("ls %s: exit %d, %q", args, code, stderr)
		}
	}
}

func TestSessions(t *testing.T) {
	newHome(t)
	runOK(t, "new", "x", "-p", "api")
	runOK(t, "sub", "add", "api-1", "a")
	runOK(t, "sub", "add", "api-1", "b", "--step", "1")

	if _, _, code := run(t, "session", "add", "api-1"); code != 2 {
		t.Errorf("outside a session: exit %d, want 2", code)
	}
	runOK(t, "sub", "start", "api-1.1")
	if got := show(t, "api-1").Sessions; len(got) != 0 {
		t.Errorf("a person starting a subtask linked %+v", got)
	}

	t.Setenv("OPENCODE_SESSION_ID", "ses_a")
	runOK(t, "session", "add", "api-1")
	runOK(t, "sub", "start", "api-1.2")
	runOK(t, "session", "add", "api-1.1")
	runOK(t, "session", "add", "api-1.1")
	runOK(t, "session", "add", "api-1", "ses_b")
	want := []model.Session{{ID: "ses_a", Subtasks: []int{1, 2}}, {ID: "ses_b"}}
	if got := show(t, "api-1").Sessions; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if out := runOK(t, "show", "api-1"); !strings.Contains(out, "ses_a for api-1.1, api-1.2\n  ses_b\n") {
		t.Errorf("show doesn't list the sessions:\n%s", out)
	}

	runOK(t, "sub", "rm", "api-1.2")
	runOK(t, "session", "rm", "api-1.1")
	runOK(t, "session", "rm", "api-1", "ses_b")
	if got := show(t, "api-1").Sessions; !reflect.DeepEqual(got, []model.Session{{ID: "ses_a"}}) {
		t.Errorf("after unlinking: %+v", got)
	}
	for _, args := range [][]string{
		{"session", "add", "api-1", "nope"}, {"session", "add", "api-1.9"},
		{"session", "rm", "api-1", "ses_b"}, {"session", "rm", "api-1.1"},
	} {
		if _, _, code := run(t, args...); code != 1 {
			t.Errorf("%q: exit %d, want 1", args, code)
		}
	}
}
