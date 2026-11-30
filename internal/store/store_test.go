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
