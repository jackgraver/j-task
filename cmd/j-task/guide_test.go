package main

import (
	"strings"
	"testing"

	"j-task/internal/guide"
	"j-task/internal/model"
)

// Every command and key flag, ticket type and status must be named in the guide, so adding one without documenting it fails.
var guideMustMention = []string{
	"project", "new", "find", "ls", "show", "edit", "status", "rm", "sub", "dep", "pr", "guide", "version", "ready", "step",
	"--json", "--here", "--all", "--status", "--type", "--priority", "--title", "--body-file", "--sub", "--base", "--short", "--step", "--force", "--ready", "--area", "-p", "area add", "general",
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
	for _, s := range model.Statuses {
		if !strings.Contains(g, "`"+string(s)+"`") {
			t.Errorf("guide doesn't mention status %q", s)
		}
	}
}

func TestGuideShort(t *testing.T) {
	short := guide.Short()
	if !strings.Contains(short, "Short version") || strings.Contains(short, "## Model") {
		t.Fatalf("short guide should be the summary only:\n%s", short)
	}
}
