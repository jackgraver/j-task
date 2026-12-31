package main

import (
	"strings"
	"testing"

	jguide "github.com/jackgraver/j-cli/guide"

	"j-task/internal/guide"
	"j-task/internal/model"
)

// The commands and flags the guide's workflows rely on. The command reference
// lists every one anyway; this catches a workflow nobody wrote down.
var guideMustMention = []string{
	"project", "new", "next", "hold", "unhold", "find", "ls", "show", "edit", "status", "rm", "sub", "dep", "pr", "guide", "version", "ready", "step",
	"--json", "--here", "--all", "--status", "--type", "--harm", "--source", "--title", "--body-file", "--sub", "--base", "--short", "--step", "--force", "--ready", "--area", "-p", "--sort", "--group", "--since", "--stale", "--blocked", "--pr", "area add", "general",
}

func TestGuideIsValid(t *testing.T) {
	if err := (jguide.Doc{Text: guide.Text()}).Check(); err != nil {
		t.Error(err)
	}
}

func TestGuideMentionsCommandsAndFlags(t *testing.T) {
	g := guide.Text()
	for _, w := range guideMustMention {
		if !strings.Contains(g, w) {
			t.Errorf("guide doesn't mention %q", w)
		}
	}
}

func TestGuideCoversTypesAndStatuses(t *testing.T) {
	g := guide.Text()
	for _, ty := range model.Types {
		if !strings.Contains(g, "`"+string(ty)+"`") {
			t.Errorf("guide doesn't describe type %q", ty)
		}
	}
	for _, h := range model.Harms {
		if !strings.Contains(g, "`"+string(h)+"`") {
			t.Errorf("guide doesn't describe harm %q", h)
		}
	}
	for _, s := range model.Statuses {
		if !strings.Contains(g, "`"+string(s)+"`") {
			t.Errorf("guide doesn't mention status %q", s)
		}
	}
}

func TestGuideOutput(t *testing.T) {
	short := runOK(t, "guide", "--short")
	if !strings.Contains(short, "## Short version") || strings.Contains(short, "## Model") {
		t.Errorf("short guide should be the summary only:\n%s", short)
	}
	if full := runOK(t, "guide"); !strings.Contains(full, "`j-task project area add <area>... [flags]`") {
		t.Error("the full guide should end with the command reference")
	}
}
