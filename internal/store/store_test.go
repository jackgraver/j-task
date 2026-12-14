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
