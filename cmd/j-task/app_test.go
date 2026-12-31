package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
		{"new -h", 0, "Examples:\n  j-task new \""},
		{"rm -h", 0, "Usage: j-task rm <id>"},
		{"project area add -h", 0, "Usage: j-task project area add <area>... [flags]"},
		{"--version", 0, "\n"},
		{"project ls bogus extra", 2, `unexpected argument "bogus"`},
		{"ls --status reviw", 2, "one of triage, ready, in-progress"},
		{"ls --type bug,", 2, "comma-separated list"},
		{"ls --sort size", 2, "one of next, updated"},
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
	runOK(t, "new", "old title", "-p", "api", "--type", "bug", "--harm", "major", "--body", "old body")
	runOK(t, "edit", "api-1", "--title", "new title")
	got := show(t, "api-1")
	if got.Title != "new title" || got.Type != "bug" || got.Harm != "major" || got.Body != "old body" {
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
	runOK(t, "new", "fix the picker", "-p", "api", "--type", "bug", "--harm", "major")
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

func TestNextOutput(t *testing.T) {
	newHome(t)
	if out := runOK(t, "next"); out != "nothing to do next\n" {
		t.Errorf("empty: %q", out)
	}
	runOK(t, "new", "dark mode", "-p", "api", "--source", "user")
	runOK(t, "new", "save loses data", "-p", "api", "--harm", "major")
	runOK(t, "new", "typo", "-p", "api")
	runOK(t, "new", "later", "-p", "api")
	runOK(t, "hold", "api-4", "5d")
	want := "api-2  major harm, triage        save loses data\n" +
		"api-1  you asked for it, triage  dark mode\n" +
		"+ 1 more (raise -n), 1 held\n"
	if out := runOK(t, "next", "-n", "2"); out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
	if out := runOK(t, "ls", "later"); !strings.Contains(out, "triage (held 5d)") {
		t.Errorf("ls doesn't mark the hold:\n%s", out)
	}
	var list struct {
		Tickets []struct {
			Reason string
			Ticket model.Ticket
		}
		Held int
	}
	if err := json.Unmarshal([]byte(runOK(t, "next", "--json", "-n", "1")), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tickets) != 1 || list.Tickets[0].Ticket.ID != "api-2" || list.Tickets[0].Reason == "" || list.Held != 1 {
		t.Errorf("--json: %+v", list)
	}
	if _, stderr, code := run(t, "hold", "api-1", "soon"); code != 2 || !strings.Contains(stderr, "want an age like") {
		t.Errorf("bad age: exit %d, %q", code, stderr)
	}
}
