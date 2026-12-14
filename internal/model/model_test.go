package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseID(t *testing.T) {
	p, n, err := ParseID("my-proj-12")
	if err != nil || p != "my-proj" || n != 12 {
		t.Fatalf("got %q %d %v", p, n, err)
	}
	for _, bad := range []string{"api", "api-", "-1", "api-x", "api-0"} {
		if _, _, err := ParseID(bad); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
	id, n, err := ParseSubtaskID("api-3.2")
	if err != nil || id != "api-3" || n != 2 {
		t.Fatalf("got %q %d %v", id, n, err)
	}
}

func TestTicketJSONReportsGeneralArea(t *testing.T) {
	b, err := json.Marshal(&Ticket{ID: "a-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"area":"general"`) {
		t.Fatalf("want area general in %s", b)
	}
}
