package model

import "testing"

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
