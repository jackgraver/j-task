package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// suggest is what Tab offers for the last word of line, which is split at spaces.
func suggest(t *testing.T, line string) []string {
	t.Helper()
	app, err := newApp(nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.Complete(strings.Split(line, " "))
	if err != nil {
		t.Errorf("%q: %v", line, err)
	}
	return s.Values
}

// newTickets makes projects api (the cwd's) and web with these tickets:
//
//	api-1  open, depends on web-1, subtasks 1 (done), 2 (in progress) and 3, two PRs
//	api-2  open
//	api-3  done, with a subtask
//	web-1  open
func newTickets(t *testing.T) {
	t.Helper()
	newHome(t)
	web := t.TempDir()
	t.Chdir(web)
	for _, line := range []string{
		"project add web .",
		"project area add gym diet -p api",
		"project area add pages -p web",
		"new one -p api", "new two -p api", "new three -p api", "new four -p web",
		"sub add api-1 a", "sub add api-1 b", "sub add api-1 c", "sub add api-3 a",
		"sub done api-1.1", "sub start api-1.2",
		"status api-3 done",
		"dep add api-1 web-1",
		"pr add api-1 https://x.test/pull/1", "pr add api-1 https://x.test/pull/2",
	} {
		if strings.HasPrefix(line, "sub done") || strings.HasPrefix(line, "sub start") {
			line += " --force"
		}
		runOK(t, strings.Fields(line)...)
	}
}

func TestCompletion(t *testing.T) {
	newTickets(t)
	const (
		open     = "api-1 api-2 web-1"
		statuses = "triage ready in-progress review someday done cancelled"
		types    = "feature bug improvement chore refactor research docs test agent-issue"
		prs      = "https://x.test/pull/1 https://x.test/pull/2"
	)
	for line, want := range map[string]string{
		"show ":       "api-1 api-2 api-3 web-1",
		"rm api-3":    "api-3",
		"edit ":       open,
		"edit api":    "api-1 api-2",
		"edit api-1 ": "",

		"status ":                 open,
		"status api-1 ":           statuses,
		"status api-1 re":         "ready review",
		"sub add ":                open,
		"sub add api-1 ":          "",
		"sub ready ":              open,
		"sub start ":              "api-1.3",
		"sub done ":               "api-1.2 api-1.3",
		"sub todo ":               "api-1.1 api-1.2",
		"sub rm ":                 "api-1.1 api-1.2 api-1.3",
		"sub step api-1.":         "api-1.1 api-1.2 api-1.3",
		"sub step api-1.1 ":       "",
		"sub note ":               "api-1.1 api-1.2 api-1.3",
		"sub note api-1.1 ":       "",
		"dep add ":                open,
		"dep add api-1 ":          "api-2",
		"dep add web-1 api-1 ":    "api-2",
		"dep rm api-1 ":           "web-1",
		"dep add 1 ":              "api-1 api-2",
		"edit 1 --area ":          "general pages",
		"pr add ":                 open,
		"pr add api-1 ":           "",
		"pr add api-1 u --sub ":   "1 2 3",
		"pr add api-1 u --base ":  prs,
		"pr state ":               open,
		"pr state api-1 ":         prs,
		"pr state api-1 u ":       "open merged closed",
		"pr rm api-1 ":            prs,
		"project rm ":             "api web",
		"project area rm ":        "pages",
		"project area rm -p api ": "diet gym",
		"project area add ":       "",
		"new -p ":                 "api web",
		"new --area ":             "general pages",
		"new -p api --area ":      "general diet gym",
		"new x --type ":           types,
		"new x --harm ":           "critical major minor none",
		"new x --source ":         "user agent",
		"hold ":                   open,
		"unhold ":                 "",
		"edit api-1 --area ":      "general diet gym",
		"edit api-1 --type=b":     "--type=bug",
		"edit api-1 --status ":    statuses,
		"ls ":                     "",
		"ls -p api,":              "api,web",
		"ls -p api,web --area ":   "general diet gym pages",
		"ls -p !web --area ":      "general diet gym",
		"ls --status ready,!tr":   "ready,!triage",
		"ls --type bug,":          "bug,feature bug,improvement bug,chore bug,refactor bug,research bug,docs bug,test bug,agent-issue",
		"ls --harm c":             "critical",
		"ls --pr ":                "none open merged closed",
		"ls --sort ":              "next updated created status id",
		"ls --group ":             "status harm type area project",
		"completion ":             "bash install",
	} {
		if got := suggest(t, line); !slices.Equal(got, strings.Fields(want)) {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

func TestCompletionOutsideAProjectOffersEveryArea(t *testing.T) {
	newTickets(t)
	t.Chdir(t.TempDir())
	if got := suggest(t, "ls --area "); !slices.Equal(got, []string{"general", "diet", "gym", "pages"}) {
		t.Errorf("got %q", got)
	}
}

// snapshot is every file under dir with its content and modification time.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		all.WriteString(path + " " + info.ModTime().String() + "\n")
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			all.Write(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

var lookups = []string{"show ", "edit ", "status api-1 ", "sub done ", "dep add api-1 ", "pr state api-1 ",
	"project rm ", "new -p ", "new --area ", "ls -p api --area "}

func TestCompletionWritesNothing(t *testing.T) {
	newTickets(t)
	t.Setenv("J_TASK_NO_GIT", "")
	home := os.Getenv("J_TASK_HOME")
	before := snapshot(t, home)
	for _, line := range lookups {
		suggest(t, line)
	}
	if after := snapshot(t, home); after != before {
		t.Errorf("the data directory changed:\n%s\nwas:\n%s", after, before)
	}
}

func TestCompletionWithoutAStore(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("J_TASK_HOME", home)
	t.Setenv("J_TASK_NO_GIT", "")
	for _, line := range lookups {
		expectSilence(t, line)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("the data directory was created: %v", err)
	}
}

func TestCompletionWithABrokenStore(t *testing.T) {
	newTickets(t)
	home := os.Getenv("J_TASK_HOME")
	for _, file := range []string{"projects.yaml", "tickets/api/api-1.md"} {
		if err := os.WriteFile(filepath.Join(home, file), []byte("{broken"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range lookups {
		expectSilence(t, line)
	}
}

// expectSilence asks as the installed script does. Values that need no store
// may still be offered.
func expectSilence(t *testing.T, line string) {
	t.Helper()
	app, err := newApp(nil)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := app.Complete(strings.Split(line, " "))
	for _, v := range s.Values {
		if line != "status api-1 " && v != "general" {
			t.Errorf("%q suggested %q", line, v)
		}
	}
}
