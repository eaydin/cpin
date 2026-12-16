package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPinForSession(t *testing.T) {
	setup(t) // pins x1 (q3-report), x2 (api-logs), agent web-research
	p := os.Getenv("CPIN_DB")
	for sid, want := range map[string]string{
		"x1":           "q3-report",
		"x2":           "api-logs",
		"web-research": "", // agents are not sessions
		"nope":         "",
		"":             "",
	} {
		if got := pinForSession(p, sid); got != want {
			t.Errorf("pinForSession(%q) = %q, want %q", sid, got, want)
		}
	}
}

func TestPinForSessionNoDB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing", "pins.db")
	if got := pinForSession(p, "x1"); got != "" {
		t.Fatalf("got %q", got)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("status must not create the database")
	}
}

func TestSessionFromStdin(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "in")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString(`{"session_id":"abc-123","model":{"display_name":"Opus"}}`)
	f.Seek(0, 0)
	if got := sessionFromStdin(f); got != "abc-123" {
		t.Fatalf("got %q", got)
	}
}
