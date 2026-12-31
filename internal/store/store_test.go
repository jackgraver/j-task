package store

import (
	"testing"

	"j-task/internal/model"
)

func TestDecodeLegacyOtherType(t *testing.T) {
	tk, err := decode([]byte("---\nid: a-1\ntitle: t\ntype: other\nstatus: triage\npriority: low\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tk.Type != model.TypeImprovement {
		t.Fatalf("want improvement, got %q", tk.Type)
	}
}

func TestDecodeWithoutAreaIsGeneral(t *testing.T) {
	tk, err := decode([]byte("---\nid: a-1\ntitle: t\ntype: bug\nstatus: triage\npriority: low\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tk.Area != "" || tk.AreaOf() != model.AreaGeneral {
		t.Fatalf("want general, got %q", tk.AreaOf())
	}
}

func TestDecodeReadsPriorityAsHarm(t *testing.T) {
	for fields, want := range map[string]model.Harm{
		"priority: urgent":             model.HarmCritical,
		"priority: high":               model.HarmMajor,
		"priority: medium":             model.HarmMinor,
		"priority: low":                model.HarmNone,
		"harm: none\npriority: urgent": model.HarmNone,
	} {
		tk, err := decode([]byte("---\nid: a-1\ntitle: t\n" + fields + "\n---\n"))
		if err != nil || tk.Harm != want {
			t.Errorf("%q: got %+v, %v; want %s", fields, tk, err, want)
		}
	}
}
